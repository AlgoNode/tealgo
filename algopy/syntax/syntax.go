// Package syntax reads Python source. The parser is gopapy. This package adds
// what a compiler needs around it: trees that stay valid, the place where an
// expression starts, and the rules of the grammar that gopapy does not check.
package syntax

import (
	"errors"
	"math"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/tamnd/gopapy/parser"
)

// File is one parsed source.
type File struct {
	Name  string
	Text  []byte // with \n at the end of each line and without a byte order mark
	Body  []parser.Stmt
	Parts []Part // the sources of a program, the first is this one
	lines []int  // offset of each line
}

// Part is one source within the text of a program.
type Part struct {
	Name  string
	Text  []byte
	Start int
}

// Add reads one more source of a program behind the others, with one line
// break between two. All nodes and errors then have their place in the whole
// text. It returns the statements of the new source.
func (f *File) Add(name string, text []byte) ([]parser.Stmt, error) {
	g, err := Parse(name, text)
	start, by := len(f.Text)+1, len(f.lines)
	f.Text = append(append(f.Text[:len(f.Text):len(f.Text)], '\n'), g.Text...)
	for _, l := range g.lines {
		f.lines = append(f.lines, start+l)
	}
	f.Parts = append(f.Parts, Part{g.Name, g.Text, start})
	if err != nil {
		return nil, &Error{start + Offset(err), err.Error()}
	}
	move(reflect.ValueOf(g.Body), func(p parser.Pos) parser.Pos { p.Line += by; return p })
	return g.Body, nil
}

// Part finds the source that holds an offset.
func (f *File) Part(offset int) Part {
	i := len(f.Parts) - 1
	for i > 0 && offset < f.Parts[i].Start {
		i--
	}
	return f.Parts[i]
}

// Error is a place in a source and what is wrong there.
type Error struct {
	Offset int
	Reason string
}

func (e *Error) Error() string { return e.Reason }

var newlines = strings.NewReplacer("\r\n", "\n", "\r", "\n")

// Clean returns the text that positions refer to.
func Clean(text []byte) []byte {
	return []byte(newlines.Replace(strings.TrimPrefix(string(text), "\ufeff")))
}

// one guards the parser. It hands out trees from a pool and overwrites them on
// its next call, so each tree is copied before anyone else can call it.
var one sync.Mutex

// Parse reads a module. An error is of type *Error.
func Parse(name string, text []byte) (*File, error) {
	f := &File{Name: name, Text: Clean(text), lines: []int{0}}
	for i, c := range f.Text {
		if c == '\n' {
			f.lines = append(f.lines, i+1)
		}
	}
	f.Parts = []Part{{f.Name, f.Text, 0}}
	if !utf8.Valid(f.Text) {
		return f, &Error{0, "the source is not UTF-8"}
	}
	for i, line := range strings.SplitN(string(f.Text), "\n", 3)[:min(2, len(f.lines))] {
		if m := encoding.FindStringSubmatch(line); m != nil && !slices.Contains([]string{"utf-8", "utf8"}, strings.ReplaceAll(strings.ToLower(m[1]), "_", "-")) {
			return f, &Error{f.lines[i], "the source must be UTF-8, not " + m[1]}
		}
	}
	if err := f.brackets(); err != nil {
		return f, err
	}
	one.Lock()
	defer one.Unlock()
	var words soft
	m, err := parser.ParseFile("", words.read(string(f.Text)))
	if err != nil {
		return f, f.failed(err, &words)
	}
	if err := f.levels(m.Body, &words); err != nil {
		return f, err
	}
	f.Body = duplicate(reflect.ValueOf(m.Body)).Interface().([]parser.Stmt)
	words.restore(f.Body)
	c := checker{File: f}
	c.walk(reflect.ValueOf(f.Body))
	if len(c.errs) > 0 {
		return f, slices.MinFunc(c.errs, func(a, b *Error) int { return a.Offset - b.Offset })
	}
	return f, nil
}

// encoding is the comment of PEP 263.
var encoding = regexp.MustCompile(`^[ \t\f]*#.*?coding[:=][ \t]*([-_.a-zA-Z0-9]+)`)

// failed splits the position from an error of the parser.
func (f *File) failed(err error, words *soft) *Error {
	parts := strings.SplitN(err.Error(), ":", 3)
	if len(parts) == 3 {
		line, e1 := strconv.Atoi(parts[0])
		col, e2 := strconv.Atoi(parts[1])
		if e1 == nil && e2 == nil {
			return &Error{f.offset(words.place(parser.Pos{Line: line, Col: col})), strings.TrimSpace(parts[2])}
		}
	}
	return &Error{0, err.Error()}
}

// duplicate copies a tree.
func duplicate(v reflect.Value) reflect.Value {
	switch v.Kind() {
	case reflect.Interface:
		if v.IsNil() {
			return v
		}
		return duplicate(v.Elem()).Convert(v.Type())
	case reflect.Pointer:
		if v.IsNil() || v.Type().Elem().PkgPath() == "math/big" {
			return v
		}
		out := reflect.New(v.Type().Elem())
		out.Elem().Set(duplicate(v.Elem()))
		return out
	case reflect.Slice:
		if v.IsNil() {
			return v
		}
		out := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		for i := range v.Len() {
			out.Index(i).Set(duplicate(v.Index(i)))
		}
		return out
	case reflect.Struct:
		out := reflect.New(v.Type()).Elem()
		out.Set(v)
		for i := range v.NumField() {
			out.Field(i).Set(duplicate(v.Field(i)))
		}
		return out
	}
	return v
}

func (f *File) offset(p parser.Pos) int {
	if p.Line < 1 || p.Line > len(f.lines) {
		return 0
	}
	return min(f.lines[p.Line-1]+p.Col, len(f.Text))
}

// Line returns the line of an offset, from one.
func (f *File) Line(offset int) int {
	at, found := slices.BinarySearch(f.lines, offset)
	if !found {
		at--
	}
	return at + 1
}

// Start returns the offset of the first token of a node, without parentheses
// around it. The parser gives the place of the operator for an operation.
func (f *File) Start(node any) int {
	switch n := node.(type) {
	case *parser.Attribute:
		return f.Start(n.Value)
	case *parser.Subscript:
		return f.Start(n.Value)
	case *parser.Call:
		return f.Start(n.Func)
	case *parser.BinOp:
		return f.Start(n.Left)
	case *parser.Compare:
		return f.Start(n.Left)
	case *parser.BoolOp:
		return f.Start(n.Values[0])
	case *parser.IfExp:
		return f.Start(n.Body)
	case *parser.NamedExpr:
		return f.Start(n.Target)
	case *parser.Tuple:
		if len(n.Elts) > 0 {
			return min(f.offset(n.P), f.Start(n.Elts[0]))
		}
	}
	return f.offset(reflect.ValueOf(node).Elem().FieldByName("P").Interface().(parser.Pos))
}

// Span covers a node up to the end of its first line, because the parser does
// not tell where a node ends.
func (f *File) Span(node any) avm.Span {
	start := f.Start(node)
	end := len(f.Text)
	if line := f.Line(start); line < len(f.lines) {
		end = f.lines[line] - 1
	}
	return avm.Span{Start: start, End: max(start, start+len(strings.TrimRight(string(f.Text[start:end]), " \t")))}
}

// checker finds what CPython refuses and the parser accepts.
type checker struct {
	*File
	errs   []*Error
	format bool // inside of an f-string, where the parser gives other positions
}

func (c *checker) report(at int, reason string) { c.errs = append(c.errs, &Error{at, reason}) }

var keywords = strings.Fields(`False None True and as assert async await break class continue def del elif else
	except finally for from global if import in is lambda nonlocal not or pass raise return try while with yield`)

// names lists the fields that hold a name, by the type of the node.
var names = map[string][]string{"Name": {"Id"}, "Attribute": {"Attr"}, "Arg": {"Name"}, "Keyword": {"Arg"}, "Alias": {"Name", "Asname"},
	"ImportFrom": {"Module"}, "FunctionDef": {"Name"}, "ClassDef": {"Name"}, "TypeVar": {"Name"}, "MatchAs": {"Name"}, "MatchStar": {"Name"},
	"ExceptHandler": {"Name"}, "AsyncFunctionDef": {"Name"}}

func (c *checker) walk(v reflect.Value) {
	switch v.Kind() {
	case reflect.Interface:
		if !v.IsNil() {
			c.walk(v.Elem())
		}
	case reflect.Slice:
		for i := range v.Len() {
			c.walk(v.Index(i))
		}
	case reflect.Pointer:
		if v.IsNil() || v.Elem().Kind() != reflect.Struct || v.Type().Elem().PkgPath() == "math/big" {
			return
		}
		s := v.Elem()
		for _, field := range names[s.Type().Name()] {
			for word := range strings.SplitSeq(s.FieldByName(field).String(), ".") {
				if slices.Contains(keywords, word) {
					c.report(c.Start(v.Interface()), "invalid syntax: "+word+" is a keyword")
				}
			}
		}
		c.rules(v.Interface())
		if s.Type().Name() == "JoinedStr" {
			defer func(old bool) { c.format = old }(c.format)
			c.format = true
		}
		for i := range s.NumField() {
			c.walk(s.Field(i))
		}
	}
}

// Calls runs f for each call inside of an expression.
func Calls(e any, f func(*parser.Call)) {
	Walk(e, func(node any) {
		if c, ok := node.(*parser.Call); ok {
			f(c)
		}
	})
}

// Walk runs f for each node inside of a tree or a list of them.
func Walk(e any, f func(node any)) {
	Enter(e, func(node any) bool { f(node); return true })
}

// Enter runs f for each node, and goes into those for which it is true.
func Enter(e any, f func(node any) bool) {
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.Interface:
			walk(v.Elem())
		case reflect.Slice:
			for i := range v.Len() {
				walk(v.Index(i))
			}
		case reflect.Pointer:
			if v.IsNil() {
				return
			}
			if !f(v.Interface()) {
				return
			}
			if s := v.Elem(); s.Kind() == reflect.Struct && s.Type().PkgPath() != "math/big" {
				for i := range s.NumField() {
					walk(s.Field(i))
				}
			}
		}
	}
	walk(reflect.ValueOf(e))
}

func (c *checker) rules(node any) {
	switch n := node.(type) {
	case *parser.ImportFrom:
		if n.Module == "" && n.Level == 0 {
			c.report(c.Start(n), "invalid syntax: from needs a module")
		}
	case *parser.AugAssign:
		switch n.Target.(type) {
		case *parser.Name, *parser.Attribute, *parser.Subscript:
		default:
			c.report(c.Start(n), "this cannot be the target of an augmented assignment")
		}
	case *parser.AnnAssign:
		switch n.Target.(type) {
		case *parser.Name, *parser.Attribute, *parser.Subscript:
		default:
			c.report(c.Start(n), "only a single target can be annotated")
		}
	case *parser.Match:
		if s, star := n.Subject.(*parser.Starred); star {
			c.report(c.Start(s), "invalid syntax: a star needs a comma behind its value")
		}
	case *parser.MatchValue:
		if sum, ok := n.Value.(*parser.BinOp); ok {
			if i, ok := sum.Right.(*parser.Constant); !ok || i.Kind != "complex" {
				c.report(c.Start(sum), "invalid syntax: a pattern cannot compute")
			}
		}
	case *parser.Call:
		c.ordered(n.Args, n.Keywords)
	case *parser.ClassDef:
		c.ordered(n.Bases, n.Keywords)
	case *parser.Constant:
		if !c.format && (n.Kind == "str" || n.Kind == "bytes") {
			c.closed(c.Start(n))
		}
		if v, ok := n.Value.(string); ok && c.format && n.Kind == "bytes" && utf8.ValidString(v) && strings.ContainsFunc(v, wide) {
			c.report(c.Start(n), "bytes inside of an f-string can only contain ASCII characters") // the token does not tell more
		}
	case *parser.Arguments:
		// The parser only counts defaults, so one before its parameter
		// belongs to an earlier one.
		all := slices.Concat(n.PosOnly, n.Args)
		for i, d := range n.Defaults {
			if p := all[len(all)-len(n.Defaults)+i]; c.Start(d) < c.offset(p.P) {
				c.report(c.offset(p.P), "parameter without a default follows parameter with a default")
			}
		}
	}
}

// ordered reports a positional argument behind one with a name.
func (c *checker) ordered(args []parser.Expr, named []*parser.Keyword) {
	first := math.MaxInt
	for _, k := range named {
		first = min(first, c.offset(k.P))
	}
	for _, a := range args {
		if _, star := a.(*parser.Starred); !star && c.Start(a) > first {
			c.report(c.Start(a), "positional argument follows keyword argument")
		}
	}
}

// closed reports a string at an offset that goes on in the next line although it
// has only one quote.
func (c *checker) closed(at int) {
	text := string(c.Text[at:])
	text = strings.TrimLeft(text, "rRbBuU")
	if text == "" || text[0] != '\'' && text[0] != '"' || strings.HasPrefix(text, strings.Repeat(text[:1], 3)) {
		return
	}
	for i := 1; i < len(text) && text[i] != text[0]; i++ {
		switch text[i] {
		case '\\':
			i++
		case '\n':
			c.report(at, "unterminated string literal")
			return
		}
	}
}

// Offset returns the place of an error of Parse.
func Offset(err error) int {
	var e *Error
	if errors.As(err, &e) {
		return e.Offset
	}
	return 0
}

// Annotation reads a type that the source has as a string. All its nodes get
// the place of the string.
func Annotation(text string, at *parser.Constant) (parser.Expr, error) {
	f, err := Parse("", []byte("("+text+")"))
	if err != nil {
		return nil, err
	}
	if len(f.Body) == 1 {
		if s, ok := f.Body[0].(*parser.ExprStmt); ok {
			place(reflect.ValueOf(s.Value), at.P)
			return s.Value, nil
		}
	}
	return nil, &Error{0, "no expression"}
}

// Format gives all parts of an f-string its place, because the parser counts
// from another one there.
func Format(n *parser.JoinedStr) { place(reflect.ValueOf(n), n.P) }

func place(v reflect.Value, at parser.Pos) { move(v, func(parser.Pos) parser.Pos { return at }) }

// move gives all nodes of a tree another place.
func move(v reflect.Value, to func(parser.Pos) parser.Pos) {
	switch v.Kind() {
	case reflect.Interface, reflect.Pointer:
		if !v.IsNil() {
			move(v.Elem(), to)
		}
	case reflect.Slice:
		for i := range v.Len() {
			move(v.Index(i), to)
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if f := v.Field(i); f.Type() == reflect.TypeFor[parser.Pos]() {
				f.Set(reflect.ValueOf(to(f.Interface().(parser.Pos))))
			} else if f.Kind() != reflect.Struct && v.Type().Field(i).IsExported() {
				move(f, to)
			}
		}
	}
}
