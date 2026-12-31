// Command random writes TealGo programs with calls and their expected logs.
// Every node carries its source text and a direct Go evaluation, so the
// expectation never depends on the compiler under test.
package main

import (
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/bits"
	"math/rand"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type env struct {
	vars map[string]any
	logs *[]string
}

type trap struct{}
type leave struct{ values []any }
type jump string // break or continue

type expr struct {
	src  string
	eval func(*env) any
}

type stmt struct {
	src  string
	exec func(*env)
}

type function struct {
	name    string
	params  []string // types
	results []string
	body    stmt
}

type gen struct {
	*rand.Rand
	funcs []function
	fresh int
	vars  []map[string]string // name to type, innermost last
	calls int                 // helper calls left in this function
	out   []string            // result types of the current function
	fixed map[string]bool     // loop bindings, which cannot be assigned
	loop  int                 // 1 directly inside a loop, 2 inside a switch in one
	open  bool                // with loops that end at run time
}

func must(ok bool) {
	if !ok {
		panic(trap{})
	}
}

func word(n uint64) string { return string(binary.BigEndian.AppendUint64(nil, n)) }

func (g *gen) pick(kind string) (string, bool) {
	var names []string
	for i := range g.fresh { // stable order
		for _, scope := range g.vars {
			if name := fmt.Sprintf("v%d", i); scope[name] == kind {
				names = append(names, name)
			}
		}
	}
	if len(names) == 0 {
		return "", false
	}
	return names[g.Intn(len(names))], true
}

func (g *gen) expr(kind string, depth int) expr {
	if name, ok := g.pick(kind); ok && (depth == 0 || g.Intn(4) == 0) {
		return expr{name, func(e *env) any { return e.vars[name] }}
	}
	if depth == 0 || g.Intn(8) == 0 {
		switch kind {
		case "uint64":
			n := []uint64{0, 1, 2, 7, 63, 64, 255, 1 << 32, 1<<64 - 1, g.Uint64()}[g.Intn(10)]
			return expr{strconv.FormatUint(n, 10), func(*env) any { return n }}
		case "bool":
			on := g.Intn(2) == 0
			return expr{strconv.FormatBool(on), func(*env) any { return on }}
		}
		raw := make([]byte, g.Intn(5))
		g.Read(raw)
		src := ""
		for _, b := range raw {
			src += fmt.Sprintf("\\x%02x", b)
		}
		return expr{`"` + src + `"`, func(*env) any { return string(raw) }}
	}
	if g.calls > 0 && g.Intn(3) == 0 {
		for _, i := range g.Perm(len(g.funcs)) {
			if f := g.funcs[i]; len(f.results) == 1 && f.results[0] == kind {
				call := g.call(f, depth-1)
				return expr{call.src, func(e *env) any { return call.eval(e).([]any)[0] }}
			}
		}
	}
	switch kind {
	case "uint64":
		if n := g.Intn(9); n == 0 {
			a := g.expr("bytes", depth-1)
			return expr{"Len(" + a.src + ")", func(e *env) any { return uint64(len(a.eval(e).(string))) }}
		} else if n == 1 {
			a := g.expr("uint64", depth-1)
			if constant(a) {
				a.src = "uint64(" + a.src + ")" // without a type it is negative
			}
			return expr{"^" + a.src, func(e *env) any { return ^a.eval(e).(uint64) }}
		}
		op := []string{"+", "-", "*", "/", "%", "&", "|", "^", "<<", ">>", "&", "|", "^", ">>"}[g.Intn(14)]
		a, b := g.expr(kind, depth-1), g.expr(kind, depth-1)
		if fix, ok := total[op]; ok && g.Intn(8) > 0 {
			a, b = fix[0].on(a), fix[1].on(b)
		}
		if constant(a) && constant(b) && !fits(op, a, b) {
			a.src = "Btoi(Itob(" + a.src + "))" // fails in the call and not in the build
		}
		if constant(b) && !fits(op, expr{"", func(*env) any { return uint64(0) }}, b) && op != "-" {
			b.src = "Btoi(Itob(" + b.src + "))" // a zero to divide by or a long shift
		}
		return expr{"(" + a.src + " " + op + " " + b.src + ")", func(e *env) any {
			return arith(op, a.eval(e).(uint64), b.eval(e).(uint64))
		}}
	case "bool":
		switch g.Intn(4) {
		case 0:
			a := g.expr(kind, depth-1)
			return expr{"!" + a.src, func(e *env) any { return !a.eval(e).(bool) }}
		case 1:
			and := g.Intn(2) == 0
			op := map[bool]string{true: "&&", false: "||"}[and]
			a, b := g.expr(kind, depth-1), g.expr(kind, depth-1)
			return expr{"(" + a.src + " " + op + " " + b.src + ")", func(e *env) any {
				if a.eval(e).(bool) != and {
					return !and
				}
				return b.eval(e)
			}}
		case 2:
			of := []string{"uint64", "bytes", "bool"}[g.Intn(3)]
			same := g.Intn(2) == 0
			op := map[bool]string{true: "==", false: "!="}[same]
			a, b := g.expr(of, depth-1), g.expr(of, depth-1)
			return expr{"(" + a.src + " " + op + " " + b.src + ")", func(e *env) any {
				x := a.eval(e)
				return (x == b.eval(e)) == same
			}}
		}
		op := []string{"<", "<=", ">", ">="}[g.Intn(4)]
		a, b := g.expr("uint64", depth-1), g.expr("uint64", depth-1)
		return expr{"(" + a.src + " " + op + " " + b.src + ")", func(e *env) any {
			x, y := a.eval(e).(uint64), b.eval(e).(uint64)
			return map[string]bool{"<": x < y, "<=": x <= y, ">": x > y, ">=": x >= y}[op]
		}}
	}
	if g.Intn(2) == 0 {
		a := g.expr("uint64", depth-1)
		return expr{"Itob(" + a.src + ")", func(e *env) any { return word(a.eval(e).(uint64)) }}
	}
	a, b := g.expr(kind, depth-1), g.expr(kind, depth-1)
	return expr{"(" + a.src + " + " + b.src + ")", func(e *env) any {
		x := a.eval(e).(string)
		s := x + b.eval(e).(string)
		must(len(s) <= 1024) // far below the AVM limit, checked by main
		return s
	}}
}

// constant reports a number that the compiler calculates.
func constant(e expr) bool {
	return !strings.ContainsFunc(strings.ReplaceAll(e.src, "uint64(", "("), func(r rune) bool { return r >= 'A' && r <= 'z' && r != '^' })
}

// fits reports a result of two constants that is the same without the limits
// of a uint64.
func fits(op string, a, b expr) (ok bool) {
	defer func() { ok = recover() == nil && ok }()
	x, y := a.eval(nil).(uint64), b.eval(nil).(uint64)
	v := arith(op, x, y)
	return op != "<<" || v>>y == x
}

// mask keeps an operand in a range where the operator cannot fail. Most
// arithmetic uses one, or nearly every program would trap at once.
type mask struct {
	op string
	n  uint64
}

func (m mask) on(a expr) expr {
	if m.op == "" {
		return a
	}
	return expr{fmt.Sprintf("(%s %s %d)", a.src, m.op, m.n), func(e *env) any { return arith(m.op, a.eval(e).(uint64), m.n) }}
}

var total = map[string][2]mask{
	"+": {{">>", 1}, {">>", 1}}, "-": {{"|", 1 << 63}, {">>", 1}}, "*": {{"&", 1<<32 - 1}, {">>", 32}},
	"/": {{}, {"|", 1}}, "%": {{}, {"|", 1}}, "<<": {{}, {"%", 64}}, ">>": {{}, {"%", 64}},
}

func arith(op string, a, b uint64) uint64 {
	switch op {
	case "+":
		v, c := bits.Add64(a, b, 0)
		must(c == 0)
		return v
	case "-":
		must(a >= b)
		return a - b
	case "*":
		hi, lo := bits.Mul64(a, b)
		must(hi == 0)
		return lo
	case "/":
		must(b != 0)
		return a / b
	case "%":
		must(b != 0)
		return a % b
	case "&":
		return a & b
	case "|":
		return a | b
	case "^":
		return a ^ b
	case "<<":
		must(b < 64)
		return a << b
	}
	must(b < 64)
	return a >> b
}

func (g *gen) call(f function, depth int) expr {
	g.calls--
	var args []expr
	var src []string
	for _, p := range f.params {
		a := g.expr(p, depth)
		args, src = append(args, a), append(src, a.src)
	}
	return expr{f.name + "(" + strings.Join(src, ", ") + ")", func(e *env) any {
		var in []any
		for _, a := range args {
			in = append(in, a.eval(e))
		}
		return f.run(in, e.logs)
	}}
}

func (f function) run(in []any, logs *[]string) (out []any) {
	e := &env{map[string]any{}, logs}
	for i, v := range in {
		e.vars[fmt.Sprintf("v%d", i)] = v
	}
	defer func() {
		if l, ok := recover().(leave); ok {
			out = l.values
		} else if out == nil {
			panic(trap{})
		}
	}()
	f.body.exec(e)
	return []any{}
}

func (g *gen) name(kind string) string {
	n := fmt.Sprintf("v%d", g.fresh)
	g.fresh++
	g.vars[len(g.vars)-1][n] = kind
	return n
}

func (g *gen) finish() stmt {
	var values []expr
	var src []string
	for _, r := range g.out {
		v := g.expr(r, 2)
		values, src = append(values, v), append(src, v.src)
	}
	return stmt{"return " + strings.Join(src, ", "), func(e *env) {
		out := []any{}
		for _, v := range values {
			out = append(out, v.eval(e))
		}
		panic(leave{out})
	}}
}

// block reports whether it always returns.
// used is source that uses variables, because the program may not do so.
func (g *gen) used(names ...string) string {
	src := ""
	for _, n := range names {
		if n != "_" {
			src += "\n_ = " + n
		}
	}
	return src
}

func (g *gen) block(size, nest int, end bool) (stmt, bool) {
	g.vars = append(g.vars, map[string]string{})
	defer func() { g.vars = g.vars[:len(g.vars)-1] }()
	var list []stmt
	done := false
	for range size {
		s, over := g.stmt(nest)
		list = append(list, s)
		if done = over; done {
			break
		}
	}
	if end && !done {
		list, done = append(list, g.finish()), true
	}
	src := ""
	for _, s := range list {
		src += s.src + "\n"
	}
	return stmt{src, func(e *env) {
		for _, s := range list {
			s.exec(e)
		}
	}}, done
}

var kinds = []string{"uint64", "bool", "bytes"}

func (g *gen) stmt(nest int) (stmt, bool) {
	kind := kinds[g.Intn(3)]
	switch n := g.Intn(14); {
	case n == 12 && nest > 0:
		return g.repeat(nest), false
	case n == 13 && g.loop > 0 && g.Intn(2) == 0:
		word := "continue"
		if g.loop == 1 && g.Intn(2) == 0 {
			word = "break"
		}
		return stmt{word, func(*env) { panic(jump(word)) }}, true
	case n < 3:
		v := g.expr(kind, 3)
		name := g.name(kind)
		return stmt{name + " := " + v.src + g.used(name), func(e *env) { e.vars[name] = v.eval(e) }}, false
	case n < 5:
		a, ok := g.pick(kind)
		b, _ := g.pick(kind)
		if !ok || g.fixed[a] || g.fixed[b] {
			break
		}
		if a == b {
			v := g.expr(kind, 3)
			return stmt{a + " = " + v.src, func(e *env) { e.vars[a] = v.eval(e) }}, false
		}
		x, y := g.expr(kind, 2), g.expr(kind, 2)
		return stmt{a + ", " + b + " = " + x.src + ", " + y.src, func(e *env) {
			p := x.eval(e)
			e.vars[b] = y.eval(e)
			e.vars[a] = p
		}}, false
	case n < 6:
		for _, i := range g.Perm(len(g.funcs)) {
			f := g.funcs[i]
			if len(f.results) != 2 || g.calls == 0 {
				continue
			}
			c := g.call(f, 1)
			a := g.name(f.results[0])
			b := "_"
			if g.Intn(3) > 0 {
				b = g.name(f.results[1])
			}
			return stmt{a + ", " + b + " := " + c.src + g.used(a, b), func(e *env) {
				out := c.eval(e).([]any)
				e.vars[a], e.vars[b] = out[0], out[1]
			}}, false
		}
	case n < 7:
		v := g.expr("bool", 2)
		if g.Intn(3) > 0 { // usually true
			w := v
			v = expr{"(" + w.src + " || true)", func(e *env) any { w.eval(e); return true }}
		}
		return stmt{"Assert(" + v.src + ")", func(e *env) { must(v.eval(e).(bool)) }}, false
	case n < 10 && nest > 0:
		if g.Intn(3) == 0 {
			return g.choose(nest)
		}
		c := g.expr("bool", 2)
		a, doneA := g.block(1+g.Intn(3), nest-1, g.Intn(6) == 0)
		if g.Intn(2) == 0 {
			return stmt{"if " + c.src + " {\n" + a.src + "}", func(e *env) {
				if c.eval(e).(bool) {
					a.exec(e)
				}
			}}, false
		}
		b, doneB := g.block(1+g.Intn(3), nest-1, g.Intn(6) == 0)
		return stmt{"if " + c.src + " {\n" + a.src + "} else {\n" + b.src + "}", func(e *env) {
			if c.eval(e).(bool) {
				a.exec(e)
			} else {
				b.exec(e)
			}
		}}, doneA && doneB
	}
	v := g.expr("bytes", 2)
	return stmt{"Log(" + v.src + ")", func(e *env) { *e.logs = append(*e.logs, v.eval(e).(string)) }}, false
}

func (g *gen) repeat(nest int) stmt {
	if g.open {
		return g.until(nest)
	}
	g.vars = append(g.vars, map[string]string{})
	defer func(old int) { g.vars, g.loop = g.vars[:len(g.vars)-1], old }(g.loop)
	i, n := g.name("uint64"), g.Intn(4)
	g.fixed[i], g.loop = true, 1
	head := fmt.Sprintf("for %s := range %d {%s\n", i, n, g.used(i))
	if g.Intn(2) == 0 {
		head = fmt.Sprintf("for %s := 0; %s < %d; %s++ {\n", i, i, n, i)
	}
	body, _ := g.block(1+g.Intn(3), nest-1, false)
	return stmt{head + body.src + "}", func(e *env) {
		for k := range n {
			e.vars[i] = uint64(k)
			if !body.pass(e) {
				return
			}
		}
	}}
}

// pass runs the body of a loop once and reports whether the loop goes on.
func (s stmt) pass(e *env) (more bool) {
	defer func() {
		if r := recover(); r != nil {
			j, ok := r.(jump)
			if !ok {
				panic(r)
			}
			more = j == "continue"
		}
	}()
	s.exec(e)
	return true
}

// until is a loop that ends by a value which only the call decides. None has
// more than three turns.
func (g *gen) until(nest int) stmt {
	form := g.Intn(5)
	var left string
	if form < 2 { // the turns left, declared before the loop
		left = g.name("uint64")
		g.fixed[left] = true
	}
	g.vars = append(g.vars, map[string]string{})
	defer func(old int) { g.vars, g.loop = g.vars[:len(g.vars)-1], old }(g.loop)
	g.loop = 1
	if form < 2 {
		on := g.expr("bool", 2)
		body, _ := g.block(1+g.Intn(3), nest-1, false)
		more := func(e *env) bool { return e.vars[left].(uint64) > 0 && on.eval(e).(bool) }
		src := fmt.Sprintf("%s := 3\nfor %s > 0 && %s {\n%s = %s - 1\n%s}", left, left, on.src, left, left, body.src)
		if form == 1 {
			src = fmt.Sprintf("%s := 3\nfor {\nif %s == 0 || !%s { break }\n%s = %s - 1\n%s}", left, left, on.src, left, left, body.src)
		}
		return stmt{src, func(e *env) {
			e.vars[left] = uint64(3)
			for more(e) {
				e.vars[left] = e.vars[left].(uint64) - 1
				if !body.pass(e) {
					return
				}
			}
		}}
	}
	if form == 2 { // an array that grew and shrank
		kind := kinds[g.Intn(3)]
		a, b, c := g.expr(kind, 1), g.expr(kind, 1), g.expr(kind, 1)
		xs := g.name("array")
		i, v := g.name("uint64"), g.name(kind)
		g.fixed[i], g.fixed[v] = true, true
		body, _ := g.block(1+g.Intn(3), nest-1, false)
		src := fmt.Sprintf("%s, _ := Pop(append(append([]%s{%s}, %s), []%s{%s, %s}...))\nfor %s, %s := range %s {%s\n%s}",
			xs, kind, a.src, b.src, kind, c.src, c.src, i, v, xs, g.used(i, v), body.src)
		return stmt{"if true {\n" + src + "\n}", func(e *env) {
			all := []any{a.eval(e), b.eval(e), c.eval(e), c.eval(e)}
			for k, x := range all[:3] {
				if e.vars[i], e.vars[v] = uint64(k), x; !body.pass(e) {
					return
				}
			}
		}}
	}
	end := g.expr("uint64", 2)
	i := g.name("uint64")
	g.fixed[i] = true
	body, _ := g.block(1+g.Intn(3), nest-1, false)
	limit := func(e *env) uint64 { return end.eval(e).(uint64) % 4 }
	if form == 3 { // read once
		return stmt{fmt.Sprintf("for %s := range %s %% 4 {%s\n%s}", i, end.src, g.used(i), body.src), func(e *env) {
			for k := range limit(e) {
				if e.vars[i] = k; !body.pass(e) {
					return
				}
			}
		}}
	}
	return stmt{fmt.Sprintf("for %s := 0; %s < %s %% 4; %s++ {\n%s}", i, i, end.src, i, body.src), func(e *env) {
		for k := uint64(0); k < limit(e); k++ {
			if e.vars[i] = k; !body.pass(e) {
				return
			}
		}
	}}
}

func (g *gen) choose(nest int) (stmt, bool) {
	defer func(old int) { g.loop = old }(g.loop)
	subject := g.expr("uint64", 2)
	type arm struct {
		n    uint64
		body stmt
	}
	if g.loop > 0 {
		g.loop = 2
	}
	var arms []arm
	src := "switch " + subject.src + " {\n"
	all := true
	for i := range 1 + g.Intn(3) {
		n := uint64(i)
		if i == 2 {
			n = 1<<64 - 1
		}
		b, done := g.block(1+g.Intn(2), nest-1, g.Intn(5) == 0)
		all = all && done
		arms = append(arms, arm{n, b})
		src += fmt.Sprintf("case %d:\n%s", n, b.src)
	}
	last, done := g.block(1+g.Intn(2), nest-1, g.Intn(5) == 0)
	return stmt{src + "default:\n" + last.src + "}", func(e *env) {
		n := subject.eval(e).(uint64)
		for _, a := range arms {
			if a.n == n {
				a.body.exec(e)
				return
			}
		}
		last.exec(e)
	}}, all && done
}

func (g *gen) function(name string, params, results []string) function {
	g.vars, g.fresh, g.calls, g.out = []map[string]string{{}}, 0, 3, results
	for _, p := range params {
		g.name(p)
	}
	body, _ := g.block(2+g.Intn(4), 2, true)
	return function{name, params, results, body}
}

func (f function) source() string {
	var in []string
	for i, p := range f.params {
		in = append(in, fmt.Sprintf("v%d %s", i, p))
	}
	return fmt.Sprintf("func %s(%s) (%s) {\n%s}\n", f.name, strings.Join(in, ", "), strings.Join(f.results, ", "), f.body.src)
}

type call struct {
	Args   []string // hex slots after the selector
	Trap   bool
	Reject bool     `json:",omitempty"`
	Logs   []string // hex, the last one is the ABI return
}

func program(seed int64, open bool) (string, []call) {
	g := &gen{Rand: rand.New(rand.NewSource(seed)), fixed: map[string]bool{}, open: open}
	src := "//tealgo:app extra=3\npackage random\n\n//tealgo:bare create NoOp\n//tealgo:bare call NoOp\nfunc Idle() {}\n\n"
	for i := range 3 {
		var in, out []string
		for range g.Intn(4) {
			in = append(in, kinds[g.Intn(3)])
		}
		for range 1 + g.Intn(2) {
			out = append(out, kinds[g.Intn(3)])
		}
		f := g.function(fmt.Sprintf("f%d", i), in, out)
		src += f.source() + "\n"
		g.funcs = append(g.funcs, f)
	}
	run := g.function("Run", []string{"uint64", "uint64", "bool"}, []string{"uint64", "bool"})
	src += "//tealgo:method\n" + run.source() + "\n//tealgo:clear\nfunc Clear() bool { return true }\n"
	if g.open && !strings.Contains(src, "for ") {
		return "", nil // one of the others
	}
	var calls []call
	for i := range 6 {
		a, b, on := uint64(i), g.Uint64()>>g.Intn(64), i%2 == 1
		var c call
		flag := map[bool]string{false: "\x00", true: "\x80"}
		for _, s := range []string{word(a), word(b), flag[on]} {
			c.Args = append(c.Args, hex.EncodeToString([]byte(s)))
		}
		var logs []string
		func() {
			defer func() {
				if r := recover(); r != nil {
					if _, ok := r.(trap); !ok {
						panic(r)
					}
					c.Trap, logs = true, nil
				}
			}()
			out := run.run([]any{a, b, on}, &logs)
			logs = append(logs, "\x15\x1f\x7c\x75"+word(out[0].(uint64))+flag[out[1].(bool)])
		}()
		size := 0
		for _, l := range logs {
			size += len(l)
			c.Logs = append(c.Logs, hex.EncodeToString([]byte(l)))
		}
		if len(logs) > 32 || size > 1024 {
			return "", nil // outside the AVM log limits
		}
		calls = append(calls, c)
	}
	return src, calls
}

func main() {
	check := func(err error) {
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	count, err := strconv.Atoi(os.Args[2])
	check(err)
	name, open := "random", false
	if len(os.Args) > 3 {
		name, open = "random-"+os.Args[3], true
	}
	first := 1
	if len(os.Args) > 4 {
		first, err = strconv.Atoi(os.Args[4])
		check(err)
	}
	for seed := int64(first); count > 0; seed++ {
		src, calls := program(seed, open)
		if name == "random-forms" {
			src, calls = formsProgram(seed)
		}
		if src == "" {
			continue
		}
		count--
		base := filepath.Join(os.Args[1], fmt.Sprintf("%s%04d", name, seed))
		check(os.WriteFile(base+".go", []byte(src), 0o644))
		data, err := json.Marshal(calls)
		check(err)
		check(os.WriteFile(base+".json", data, 0o644))
	}
}
