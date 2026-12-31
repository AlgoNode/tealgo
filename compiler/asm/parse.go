// Package asm reads TEAL files for the program versions that compiler/avm
// knows, and turns them into the instructions of its encoder.
//
// It is written from the public documentation of TEAL and from what the
// assembler of the node does with test programs, without its code. See
// docs/ASSEMBLER.md for the evidence and the differences.
package asm

import (
	"bufio"
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/AlgoNode/tealgo/compiler/avm"
)

// maxTokens is the most words that macros can make of one line.
const maxTokens = 1 << 20

// Error is a problem at a place of the file. Lines and columns start at one,
// columns count bytes.
type Error struct {
	Line, Column int
	Message      string
}

// Errors are all problems that Parse found, in the order of the file.
type Errors []Error

func (list Errors) Error() string { return list.In("") }

// In prints the problems of the named file, each on a line of its own.
func (list Errors) In(name string) string {
	if name != "" {
		name += ":"
	}
	var lines []string
	for _, e := range list {
		lines = append(lines, fmt.Sprintf("%s%d:%d: %s", name, e.Line, e.Column, e.Message))
	}
	return strings.Join(lines, "\n")
}

// Program is a parsed file. The span of an instruction covers its statement in
// the file and is empty for constant blocks that the file does not write.
type Program struct {
	Target *avm.Target
	Code   []avm.Ins
	Salt   *bool // the wish of the file, if it has one
	starts []int
	loops  Errors // branches to themselves
}

// Place returns the line and the column of a byte of the file.
func (p *Program) Place(at int) (line, column int) {
	line, found := slices.BinarySearch(p.starts, at)
	if found {
		line++
	}
	return line, at - p.starts[line-1] + 1
}

// Refuse turns an error of the encoder into Errors if it has a place, together
// with the branches to themselves, which the encoder refuses too.
func (p *Program) Refuse(err error) error {
	list := slices.Clone(p.loops)
	if bad := (*avm.InsError)(nil); errors.As(err, &bad) {
		line, column := p.Place(p.Code[bad.Index].Span.Start)
		list = append(list, Error{line, column, bad.Error()})
	}
	if len(list) == 0 {
		return err
	}
	return list.sorted()
}

func (list Errors) sorted() Errors {
	slices.SortStableFunc(list, func(a, b Error) int {
		return cmp.Or(cmp.Compare(a.Line, b.Line), cmp.Compare(a.Column, b.Column))
	})
	return list
}

type definition struct {
	name token
	body []token
}

type reference struct {
	name token
	op   *avm.Op
	from int // number of the instruction
}

// pool collects the constants of one kind.
type pool struct {
	push, block string // instructions
	entry       string // prefix of the short forms
	at          []int  // instructions that push a constant
	uses        map[string]int
	order       []string // by first use, or the last block of the file
	explicit    bool     // the file writes its own blocks
}

type parser struct {
	Program
	src     []byte
	errs    Errors
	macros  map[string]definition
	labels  map[string]int // number of the next instruction
	count   int            // instructions so far
	refs    []reference
	types   *tracker
	begun   bool // a label or an instruction was seen
	ints    pool
	byteses pool
}

// Parse reads a file. The error is a list of Errors.
func Parse(src []byte) (*Program, error) {
	p := &parser{src: src, macros: map[string]definition{}, labels: map[string]int{}, types: newTracker()}
	p.ints = pool{push: "pushint", block: "intcblock", entry: "intc", uses: map[string]int{}}
	p.byteses = pool{push: "pushbytes", block: "bytecblock", entry: "bytec", uses: map[string]int{}}
	p.read()
	if p.Target == nil && len(p.errs) == 0 {
		p.versionless(token{})
	}
	for _, r := range p.refs {
		if at, ok := p.labels[r.name.text]; !ok {
			p.fail(r.name, "no label %s", r.name.text)
		} else if at == r.from && r.op.Branches() {
			line, column := p.Place(r.name.start)
			p.loops = append(p.loops, Error{line, column, fmt.Sprintf("%s %s jumps to itself", r.op.Name, r.name.text)})
		}
	}
	if len(p.errs) > 0 {
		return nil, append(p.errs, p.loops...).sorted()
	}
	p.Code = slices.Concat(p.ints.settle(p.Code), p.byteses.settle(p.Code), p.Code)
	return &p.Program, nil
}

func (p *parser) fail(at token, format string, args ...any) {
	line, column := p.Place(at.start)
	p.errs = append(p.errs, Error{line, column, fmt.Sprintf(format, args...)})
}

func (p *parser) versionless(at token) {
	if len(p.starts) == 0 {
		p.starts = []int{0}
	}
	p.fail(at, "no program version, start the file with #pragma version %d or %d", avm.Versions[0], avm.Versions[1])
}

// read goes through the lines. The scanner refuses a line of 64 KiB, as the
// reference assembler does.
func (p *parser) read() {
	lines := bufio.NewScanner(bytes.NewReader(p.src))
	next := 0
	lines.Split(func(data []byte, end bool) (int, []byte, error) {
		n, line, err := bufio.ScanLines(data, end)
		if line != nil {
			p.starts = append(p.starts, next)
		}
		next += n
		return n, line, err
	})
	for lines.Scan() {
		base := p.starts[len(p.starts)-1]
		words := lex(lines.Text(), base)
		if len(words) == 0 {
			continue
		}
		if words[0].text[0] == '#' {
			if !p.directive(words) {
				return
			}
			continue
		}
		words, ok := p.expand(words, nil)
		if !ok {
			p.fail(words[0], "macros make more than %d words of this line", maxTokens)
			return
		}
		for len(words) > 0 {
			end := slices.IndexFunc(words, func(t token) bool { return t.text == ";" })
			if end < 0 {
				end = len(words)
			}
			if end > 0 {
				if p.Target == nil {
					p.versionless(words[0])
					return
				}
				p.begun = true
				p.statement(words[:end])
			}
			words = words[min(end+1, len(words)):]
		}
	}
	if err := lines.Err(); err != nil {
		p.starts = append(p.starts, next)
		p.fail(token{start: next}, "the line has 64 KiB or more")
	}
}

// directive handles a line that starts with #. It reports false if the rest of
// the file has no meaning.
func (p *parser) directive(words []token) bool {
	if words[0].text == "#define" {
		p.define(words)
		return true
	}
	if words[0].text != "#pragma" {
		p.fail(words[0], "unknown directive %s", words[0].text)
		return true
	}
	if len(words) != 3 {
		p.fail(words[min(3, len(words)-1)], "#pragma takes a name and one value")
		return true
	}
	name, value := words[1].text, words[2]
	flag, err := strconv.ParseBool(value.text)
	switch name {
	case "version":
		return p.version(value)
	case "typetrack", "autosalt":
		if err != nil {
			p.fail(value, "#pragma %s takes true or false", name)
		} else if name == "autosalt" {
			p.Salt = &flag
		} else {
			p.types.set(flag)
		}
	default:
		p.fail(words[1], "unknown pragma %s", name)
	}
	return true
}

func (p *parser) version(value token) bool {
	n, err := word(value.text)
	target := avm.For(int(min(n, 1<<30)))
	switch {
	case err != nil:
		p.fail(value, "program version: %v", err)
	case target == nil:
		p.fail(value, "program version %d is not supported, only %d and %d are", n, avm.Versions[0], avm.Versions[1])
	case p.begun:
		p.fail(value, "the version must come before the first instruction")
		return true
	case p.Target != nil && p.Target != target:
		p.fail(value, "the version was %d before", p.Target.Version)
		return true
	default:
		if p.Target == nil {
			p.Target = target
			for _, m := range p.macros {
				p.reserved(m.name)
			}
		}
		return true
	}
	return false
}

func (p *parser) define(words []token) {
	if len(words) < 3 {
		p.fail(words[0], "#define takes a name and its text")
		return
	}
	name := words[1]
	unsigned := name.text
	if strings.ContainsAny(unsigned[:1], "+-") {
		unsigned = unsigned[1:]
	}
	if first, _ := utf8.DecodeRuneInString(unsigned); unicode.IsDigit(first) {
		p.fail(name, "a macro name cannot start like a number")
		return
	}
	for _, c := range name.text {
		if !unicode.IsLetter(c) && !unicode.IsDigit(c) && !strings.ContainsRune("+-*/^%&|~=<>!?_", c) {
			p.fail(name, "a macro name cannot have %q", c)
			return
		}
	}
	if _, ok := p.labels[name.text]; ok {
		p.fail(name, "%s is a label already", name.text)
		return
	}
	if p.Target != nil && p.reserved(name) {
		return
	}
	p.macros[name.text] = definition{name, words[2:]}
	if p.circular(name.text) {
		p.fail(name, "macro %s contains itself", name.text)
		delete(p.macros, name.text)
	}
}

// reserved refuses a macro with the name of something in the language.
func (p *parser) reserved(name token) bool {
	s := name.text
	_, constant := named[s]
	taken := constant || p.Target.Ops[s] != nil || aliases[s] != nil ||
		slices.Contains([]string{"int", "byte", "addr", "method", "base64", "b64", "base32", "b32"}, s)
	for _, op := range p.Target.Ops {
		_, field := op.Codes[s]
		taken = taken || field
	}
	if taken {
		p.fail(name, "%s has a meaning in TEAL and cannot name a macro", s)
	}
	return taken
}

// circular looks for a macro in its own text.
func (p *parser) circular(name string) bool {
	seen := map[string]bool{}
	todo := []string{name}
	for len(todo) > 0 {
		m := p.macros[todo[len(todo)-1]]
		todo = todo[:len(todo)-1]
		for _, t := range m.body {
			if t.text == name {
				return true
			}
			if !seen[t.text] {
				seen[t.text] = true
				todo = append(todo, t.text)
			}
		}
	}
	return false
}

// expand replaces macros. All words of their text get the place of the use.
func (p *parser) expand(words, out []token) ([]token, bool) {
	for _, t := range words {
		m, ok := p.macros[t.text]
		if !ok {
			if out = append(out, t); len(out) > maxTokens {
				return out, false
			}
			continue
		}
		body := slices.Clone(m.body)
		for i := range body {
			body[i].start, body[i].end = t.start, t.end
		}
		if out, ok = p.expand(body, out); !ok {
			return out, false
		}
	}
	return out, true
}

// statement reads a label, an instruction or both.
func (p *parser) statement(words []token) {
	if name, ok := strings.CutSuffix(words[0].text, ":"); ok {
		if _, dup := p.labels[name]; dup {
			p.fail(words[0], "label %s is there already", name)
		}
		if _, macro := p.macros[name]; macro {
			p.fail(words[0], "label %s has the name of a macro", name)
		}
		p.labels[name] = p.count
		if name != "" { // nothing can jump to the empty one
			p.Code = append(p.Code, avm.Ins{Label: name})
		}
		p.types.label()
		if words = words[1:]; len(words) == 0 {
			return
		}
	}
	op, imm, values, err := p.instruction(words[0], words[1:])
	p.count++
	if err == nil {
		if at := op.Implied(); at != "" {
			imm = []string{at}
		}
		p.Code = append(p.Code, avm.Ins{Op: op.Name, Imm: imm, Origin: p.count,
			Span: avm.Span{Start: words[0].start, End: words[len(words)-1].end}})
		if e := p.types.step(op, imm, values...); e != nil {
			err = &misplaced{words[0], e}
		}
	}
	if err != nil {
		var m *misplaced
		if !errors.As(err, &m) {
			m = &misplaced{words[0], err}
		}
		p.fail(m.at, "%v", m.error)
		p.types.forget() // one mistake, one message
	}
}

// misplaced is an error at another word than the instruction.
type misplaced struct {
	at token
	error
}

// aliases are the names that stand for several instructions, by the number of
// their immediates.
var aliases = map[string]map[int]string{
	"txn":     {1: "txn", 2: "txna"},
	"gtxn":    {2: "gtxn", 3: "gtxna"},
	"gtxns":   {1: "gtxns", 2: "gtxnsa"},
	"itxn":    {1: "itxn", 2: "itxna"},
	"gitxn":   {2: "gitxn", 3: "gitxna"},
	"extract": {0: "extract3", 2: "extract"},
	"replace": {0: "replace3", 1: "replace2"},
}

// instruction reads the words of an instruction. The values are the constants
// that a pseudo-instruction pushes.
func (p *parser) instruction(name token, args []token) (*avm.Op, []string, []kind, error) {
	at := name
	if len(args) > 0 {
		at = args[0]
	}
	fail := func(at token, err error) (*avm.Op, []string, []kind, error) {
		return nil, nil, nil, &misplaced{at, err}
	}
	count := func(want string) (*avm.Op, []string, []kind, error) {
		return fail(name, fmt.Errorf("%s takes %s, not %d words", name.text, want, len(args)))
	}
	ops := p.Target.Ops
	var b []byte
	var err error
	switch name.text {
	case "int":
		if len(args) != 1 {
			return count("one number")
		}
		n, ok := named[at.text]
		if ok && p.ints.explicit {
			return fail(at, errors.New("a name cannot be used after an intcblock of the file"))
		}
		if !ok {
			if n, err = word(at.text); err != nil {
				return fail(at, err)
			}
		}
		imm := p.ints.use(strconv.FormatUint(n, 10), len(p.Code))
		if strings.Trim(at.text, "0123456789") != "" { // only digits tell a value, as in the node
			return ops["pushint"], imm, nil, nil
		}
		return ops["pushint"], imm, []kind{{avm.Word, n, n}}, nil
	case "byte", "addr", "method":
		size := 1
		switch {
		case len(args) == 0:
			return count("one constant")
		case name.text == "byte":
			b, size, err = literal(args)
		case name.text == "addr":
			b, err = address(at.text)
		default:
			b, err = selector(at.text)
		}
		if err != nil {
			return fail(at, err)
		}
		if size != len(args) {
			return count("one constant")
		}
		value := fmt.Sprintf("0x%x", b)
		if p.byteses.explicit && name.text != "byte" {
			i := slices.Index(p.byteses.order, value)
			if i < 0 {
				return fail(at, errors.New("the last bytecblock of the file does not have this value"))
			}
			short := p.byteses.refer(i)
			return ops[short.Op], short.Imm, nil, nil
		}
		imm := p.byteses.use(value, len(p.Code))
		if name.text != "byte" {
			return ops["pushbytes"], imm, nil, nil
		}
		return ops["pushbytes"], imm, []kind{{avm.Bytes, uint64(len(b)), uint64(len(b))}}, nil
	}
	op := ops[name.text]
	if forms := aliases[name.text]; forms != nil {
		if op = ops[forms[len(args)]]; op == nil {
			return count("another number of immediates")
		}
	}
	if op == nil {
		return fail(name, fmt.Errorf("version %d has no instruction %.80s", p.Target.Version, name.text))
	}
	var imm []string
	for i := 0; i < len(args); i++ {
		shape := ""
		if len(op.Imm) > 0 {
			shape = op.Imm[min(i, len(op.Imm)-1)]
		}
		if i >= len(op.Imm) && !op.Many() {
			return count(strconv.Itoa(len(op.Imm)) + " immediates")
		}
		s := args[i].text
		switch {
		case shape == "field":
			if _, ok := op.Codes[s]; !ok {
				return fail(args[i], fmt.Errorf("%s has no field %.80s", op.Name, s))
			}
		case shape == "int8":
			n, err := strconv.ParseInt(s, 10, 8)
			if err != nil {
				return fail(args[i], fmt.Errorf("%.80s is not a number from -128 to 127", s))
			}
			s = strconv.FormatInt(n, 10)
		case op.Targets():
			p.refs = append(p.refs, reference{args[i], op, p.count})
			if len(args) > avm.MaxLabels {
				return count("up to 255 labels")
			}
		case strings.Contains(shape, "bytes"):
			b, size, err := literal(args[i:])
			if err != nil {
				return fail(args[i], err)
			}
			s = fmt.Sprintf("0x%x", b)
			i += size - 1
		default:
			n, err := word(s)
			if err != nil {
				return fail(args[i], err)
			}
			if shape == "uint8" && n > 255 {
				return fail(args[i], fmt.Errorf("%d is more than 255", n))
			}
			s = strconv.FormatUint(n, 10)
		}
		imm = append(imm, s)
	}
	if !op.Many() && len(imm) != len(op.Imm) {
		return count(strconv.Itoa(len(op.Imm)) + " immediates")
	}
	switch op.Name {
	case "intcblock", "bytecblock":
		pool := &p.ints
		if op.Name == "bytecblock" {
			pool = &p.byteses
		}
		if p.types.dead { // it does not count where nothing runs
			break
		}
		if len(pool.at) > 0 {
			return fail(name, fmt.Errorf("%s after a constant that needs a block of its own", op.Name))
		}
		pool.explicit, pool.order = true, imm
	case "intc", "bytec":
		pool := &p.ints
		if op.Name == "bytec" {
			pool = &p.byteses
		}
		if n, _ := strconv.Atoi(imm[0]); n >= len(pool.order) {
			return fail(at, fmt.Errorf("the block has no constant %d", n))
		}
	case "substring":
		from, _ := strconv.Atoi(imm[0])
		if to, _ := strconv.Atoi(imm[1]); to < from {
			return fail(at, fmt.Errorf("substring ends at %d before its start", to))
		}
	}
	if len(imm) == 1 && ops[op.Name+"_"+imm[0]] != nil { // arg 0, intc 0 and bytec 0
		return ops[op.Name+"_"+imm[0]], nil, nil, nil
	}
	return op, imm, nil, nil
}

// use counts a constant and returns the immediates that push it.
func (c *pool) use(value string, at int) []string {
	if !c.explicit {
		c.at = append(c.at, at)
		if c.uses[value]++; c.uses[value] == 1 {
			c.order = append(c.order, value)
		}
	}
	return []string{value}
}

// refer reads an entry of the block.
func (c *pool) refer(i int) avm.Ins {
	if i < 4 {
		return avm.Ins{Op: c.entry + "_" + strconv.Itoa(i)}
	}
	return avm.Ins{Op: c.entry, Imm: []string{strconv.Itoa(i)}}
}

// settle moves the constants that are used more than once to a block, the most
// frequent first, and lets the instructions refer to them. It returns the
// block. More constants than an instruction can name stay where they are.
func (c *pool) settle(code []avm.Ins) []avm.Ins {
	if c.explicit {
		return nil
	}
	slices.SortStableFunc(c.order, func(a, b string) int { return c.uses[b] - c.uses[a] })
	n := 0
	for n < len(c.order) && n < 256 && c.uses[c.order[n]] > 1 {
		n++
	}
	if n == 0 {
		return nil
	}
	place := map[string]int{}
	for i, value := range c.order[:n] {
		place[value] = i
	}
	for _, i := range c.at {
		at, ok := place[code[i].Imm[0]]
		if !ok {
			continue
		}
		short := c.refer(at)
		code[i].Op, code[i].Imm = short.Op, short.Imm
	}
	return []avm.Ins{{Op: c.block, Imm: c.order[:n], Origin: c.block, Note: "constants"}}
}
