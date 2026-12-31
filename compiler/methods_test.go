package compiler

import (
	"strings"
	"testing"
)

const kinds = "type State uint64\ntype Small uint8\nconst Open State = 1\ntype Leg struct { N uint64; Tag string }\n" +
	"type Position struct { A uint64; B uint64; On bool; Legs [2]Leg; Data bytes; S State }\n" +
	"var positions = BoxMap[address, Position](\"p\")\nfunc next(n uint64) uint64 { Log(Itob(n)); return n % 2 }\n"

// methodic is a contract with some functions and a method that has values of
// every kind.
func methodic(top, body string) string {
	return head + kinds + top + "\n//tealgo:method\nfunc Run(x, y uint64, on bool, who address, p Position, rows [2]Position, list []Position, s State) {\n" + body +
		"\nLog(Itob(x) + Itob(y) + Encode(p) + Encode(rows) + Encode(list) + Encode(s) + Encode(on))\n}\n" + tail
}

type pair struct{ name, top, body, longTop, longBody string }

func comparePairs(t *testing.T, list []pair) {
	for _, c := range list {
		t.Run(strings.ReplaceAll(c.name, " ", "_"), func(t *testing.T) {
			t.Parallel()
			same(t, c.name, methodic(c.top, c.body), methodic(c.longTop, c.longBody))
		})
	}
}

// A method with a value receiver is a function with the receiver as its first
// parameter.
func TestMethodsEqualFunctions(t *testing.T) {
	const value = "func (p Position) Value(rate uint64) uint64 { return p.A * rate + p.B }\n"
	const valueLong = "func value(p Position, rate uint64) uint64 { return p.A * rate + p.B }\n"
	const step = "func (s State) Next() State { return s + 1 }\n"
	const stepLong = "func after(s State) State { return s + 1 }\n"
	comparePairs(t, []pair{
		{"local", value, "q := p\nx = q.Value(y) + q.Value(3)", valueLong, "q := p\nx = value(q, y) + value(q, 3)"},
		{"parameter", value, "x = p.Value(y)", valueLong, "x = value(p, y)"},
		{"parentheses", value, "x = (p).Value((y))", valueLong, "x = value((p), (y))"},
		{"element", value, "x = rows[next(x)].Value(next(y)) + list[y].Value(2)", valueLong, "x = value(rows[next(x)], next(y)) + value(list[y], 2)"},
		{"field", "func (l Leg) Long() bool { return len(l.Tag) > 3 }", "on = p.Legs[1].Long() && !rows[x].Legs[0].Long()",
			"func long(l Leg) bool { return len(l.Tag) > 3 }", "on = long(p.Legs[1]) && !long(rows[x].Legs[0])"},
		{"result", value + "func make(n uint64) Position { return Position{A: n} }", "x = make(next(x)).Value(next(y))",
			valueLong + "func make(n uint64) Position { return Position{A: n} }", "x = value(make(next(x)), next(y))"},
		{"box", value, "x = positions.Must(who).Value(2)", valueLong, "x = value(positions.Must(who), 2)"},
		{"part of a box", "type Pair struct { A, B uint64 }\nvar table = BoxMap[uint64, [9]Pair](\"t\")\nfunc (p Pair) Sum() uint64 { return p.A + p.B }", "x = table.Part(y)[x].Sum()",
			"type Pair struct { A, B uint64 }\nvar table = BoxMap[uint64, [9]Pair](\"t\")\nfunc sum(p Pair) uint64 { return p.A + p.B }", "x = sum(table.Part(y)[x])"},
		{"literal", value, "x = Position{A: x, B: y}.Value(2)", valueLong, "x = value(Position{A: x, B: y}, 2)"},
		{"constant", step, "s = Open.Next()", stepLong, "s = after(Open)"},
		{"conversion", step, "s = State(x).Next().Next()", stepLong, "s = after(after(State(x)))"},
		{"range", value, "for i, r := range rows { x += r.Value(i) }", valueLong, "for i, r := range rows { x += value(r, i) }"},
		{"small number", "func (n Small) Wide() uint64 { return Btoi(Encode(n)) }", "x = Narrow[Small](x).Wide()", "func wide(n Small) uint64 { return Btoi(Encode(n)) }", "x = wide(Narrow[Small](x))"},
		{"several results", "func (p Position) Both() (a, b uint64) { a = p.A; b = p.B; return }", "x, y = p.Both()\nu, v := rows[0].Both()\nx += u * v",
			"func both(p Position) (a, b uint64) { a = p.A; b = p.B; return }", "x, y = both(p)\nu, v := both(rows[0])\nx += u * v"},
		{"no result", "func (p Position) Check() { Assert(p.A > p.B, \"check\") }", "p.Check()", "func check(p Position) { Assert(p.A > p.B, \"check\") }", "check(p)"},
		{"method in a method", value + "func (p Position) Twice() uint64 { p.A = p.A * 2; return p.Value(2) + p.Legs[0].Size() }\nfunc (l Leg) Size() uint64 { return l.N }", "x = p.Twice()",
			"func twice(p Position) uint64 { p.A = p.A * 2; return value(p, 2) + size(p.Legs[0]) }\nfunc size(l Leg) uint64 { return l.N }\n" + valueLong, "x = twice(p)"},
		{"unused", value + step, "x = p.Value(1)", valueLong, "x = value(p, 1)"},
		{"in conditions", value + step, "if p.Value(1) > 3 && s.Next() == 4 { x = 1 }\nswitch s.Next() {\ncase Open:\ny = 1\ndefault:\n}\nfor i := 0; i < p.Value(0); i++ { x++ }",
			valueLong + stepLong, "if value(p, 1) > 3 && after(s) == 4 { x = 1 }\nswitch after(s) {\ncase Open:\ny = 1\ndefault:\n}\nfor i := 0; i < value(p, 0); i++ { x++ }"},
	})
}

const (
	add         = "func (p *Position) Add(n uint64) { p.A = p.A + n }\n"
	addLong     = "func add(p Position, n uint64) Position { p.A = p.A + n; return p }\n"
	take        = "func (p *Position) Take() uint64 { p.A = p.A - 1; return p.A * 2 }\n"
	takeLong    = "func take(p Position) (uint64, Position) { p.A = p.A - 1; return p.A * 2, p }\n"
	move        = "func (s *State) Move(n State) { *s = *s + n }\nfunc (s *State) Next() State { *s++; return *s }\n"
	moveLong    = "func moved(s, n State) State { s = s + n; return s }\nfunc after(s State) (State, State) { s = s + 1; return s, s }\n"
	enlarge     = "func (l *Leg) Grow(n uint64) bool { l.N += n; return l.N > 9 }\nfunc (l *Leg) Clear() { *l = Leg{} }\n"
	enlargeLong = "func grow(l Leg, n uint64) (bool, Leg) { l.N = l.N + n; return l.N > 9, l }\nfunc clears(l Leg) Leg { l = Leg{}; return l }\n"
)

// A method with a pointer receiver returns the new value behind its results,
// and the call assigns it.
func TestPointerMethodsEqualFunctions(t *testing.T) {
	comparePairs(t, []pair{
		{"local", add, "q := p\nq.Add(x)\nx = q.A + p.A", addLong, "q := p\nq = add(q, x)\nx = q.A + p.A"},
		{"parameter", add, "p.Add(3)", addLong, "p = add(p, 3)"},
		{"parentheses", add, "(p).Add(3)\n(rows[1]).Add(4)", addLong, "p = add(p, 3)\nrows[1] = add(rows[1], 4)"},
		{"named result", add + "func made(n uint64) (r Position) { r.Add(n); return }", "p = made(x)", addLong + "func made(n uint64) (r Position) { r = add(r, n); return }", "p = made(x)"},
		{"element", add, "rows[1].Add(x)\nrows[y].Add(next(x))\nlist[x].Add(y)", addLong, "rows[1] = add(rows[1], x)\nrows[y] = add(rows[y], next(x))\nlist[x] = add(list[x], y)"},
		{"index with a call", add, "rows[next(x)].Add(next(y))", addLong, "i := next(x)\nrows[i] = add(rows[i], next(y))"},
		{"field", enlarge, "p.Legs[1].Clear()\nrows[y].Legs[0].Clear()", enlargeLong, "p.Legs[1] = clears(p.Legs[1])\nrows[y].Legs[0] = clears(rows[y].Legs[0])"},
		{"two indices with calls", enlarge, "rows[next(x)].Legs[next(y)].Clear()", enlargeLong, "i := next(x)\nj := next(y)\nrows[i].Legs[j] = clears(rows[i].Legs[j])"},
		{"result of a variable", take, "v := p.Take()\nx = v", takeLong, "v, p := take(p)\nx = v"},
		{"result assigned", take, "x = p.Take()\n_ = p.Take()\nq := p\ny = q.Take()\nx += q.B", takeLong, "x, p = take(p)\n_, p = take(p)\nq := p\ny, q = take(q)\nx += q.B"},
		{"result of a part", enlarge, "on = p.Legs[0].Grow(x)", enlargeLong, "v, q := grow(p.Legs[0], x)\np.Legs[0] = q\non = v"},
		{"result of an element", enlarge, "on = rows[next(x)].Legs[1].Grow(next(y))", enlargeLong, "i := next(x)\nv, q := grow(rows[i].Legs[1], next(y))\nrows[i].Legs[1] = q\non = v"},
		{"several results", "func (p *Position) Pair(n uint64) (a uint64, b bool) { a = p.A; p.A = n; b = a > n; return }", "x, on = p.Pair(y)\nu, v := p.Pair(3)\nif v { x = u }",
			"func both(p Position, n uint64) (uint64, bool, Position) { a := 0\nb := false\na = p.A; p.A = n; b = a > n; return a, b, p }", "x, on, p = both(p, y)\nu, v, p := both(p, 3)\nif v { x = u }"},
		{"early return", "func (p *Position) Cap(n uint64) { if p.A < n { return }\np.A = n }", "p.Cap(y)", "func limit(p Position, n uint64) Position { if p.A < n { return p }\np.A = n\nreturn p }", "p = limit(p, y)"},
		{"number type", move, "s.Move(3)\np.S.Move(Open)\nt := s.Next()\ns = t", moveLong, "s = moved(s, 3)\np.S = moved(p.S, Open)\nt, s := after(s)\ns = t"},
		// A call inside of an expression is one on the line before.
		{"result returned", take + "func f(p Position) uint64 { return p.Take() }", "x = f(p)", takeLong + "func f(p Position) uint64 { v, p := take(p); return v }", "x = f(p)"},
		{"sum", take, "x = p.Take() + 1", takeLong, "v, p := take(p)\nx = v + 1"},
		{"argument", take, "x = next(p.Take())", takeLong, "v, p := take(p)\nx = next(v)"},
		{"condition", take, "if p.Take() > 3 { x = p.A }", takeLong, "v, p := take(p)\nif v > 3 { x = p.A }"},
		{"switch", take, "switch p.Take() {\ncase 1:\nx = 3\ndefault:\n}", takeLong, "v, p := take(p)\nswitch v {\ncase 1:\nx = 3\ndefault:\n}"},
		{"whole record", "func (p *Position) Swap(q Position) Position { old := *p\n*p = q\nreturn old }", "rows[0] = p.Swap(rows[1])", "func swap(p, q Position) (Position, Position) { old := p\np = q\nreturn old, p }", "v, p := swap(p, rows[1])\nrows[0] = v"},
		{"declared", take, "var v = p.Take()\nvar w uint64 = p.Take()\nx = v + w", takeLong, "v, p := take(p)\nw, p := take(p)\nx = v + w"},
		// An argument that changes the receiver runs before it is read.
		{"argument changes the receiver", add + take, "p.Add(p.Take())", addLong + takeLong, "v, p := take(p)\np = add(p, v)"},
		{"argument changes another part", enlarge + "func (l *Leg) Up() uint64 { l.N++; return l.N }\n", "on = p.Legs[0].Grow(p.Legs[1].Up())", enlargeLong + "func up(l Leg) (uint64, Leg) { l.N = l.N + 1; return l.N, l }\n",
			"w, r := up(p.Legs[1])\np.Legs[1] = r\na := w\nv, q := grow(p.Legs[0], a)\np.Legs[0] = q\non = v"},
		{"argument changes another variable", add + take, "q := p\nq.Add(p.Take())", addLong + takeLong, "q := p\nv, p := take(p)\nq = add(q, v)"},
		{"operator reads first", take, "p.A += p.Take()", take, "u := p.A + p.Take()\np.A = u"},
		{"operator on an element", take, "rows[next(x)].A += p.Take()", take, "i := next(x)\nu := rows[i].A + p.Take()\nrows[i].A = u"},
		{"operator on a deep element", enlarge + take, "rows[next(x)].Legs[next(y)].N += p.Take()", enlarge + take, "i := next(x)\nj := next(y)\nu := rows[i].Legs[j].N + p.Take()\nrows[i].Legs[j].N = u"},
		{"in a built-in function", take, "x = min(p.Take(), 3)", takeLong, "v, p := take(p)\nx = min(v, 3)"},
		// So does a new value or an index of an assignment to a part.
		{"value changes the variable", take, "p.B = p.Take()", takeLong, "v, p := take(p)\np.B = v"},
		{"value changes the array", take, "rows[next(x)].B = rows[y].Take()", takeLong, "i := next(x)\nv, q := take(rows[y])\nrows[y] = q\nw := v\nrows[i].B = w"},
		{"index changes the array", "func (p *Position) Step() uint64 { p.A++; return p.A % 2 }", "rows[rows[0].Step()].B = 5", "func step(p Position) (uint64, Position) { p.A = p.A + 1; return p.A % 2, p }",
			"v, q := step(rows[0])\nrows[0] = q\ni := v\nrows[i].B = 5"},
	})
}

// In an inner block := cannot name the receiver again, so the long form declares
// the result with a value of its own. The optimizer drops that one.
func TestPointerMethodsInBlocks(t *testing.T) {
	for _, c := range [][2]string{
		{"if on && p.Take() > 3 { x = 1 }", "if on { var v uint64\nv, p = take(p)\nif v > 3 { x = 1 } }"},
		{"for p.Take() > 3 { x++ }", "for { var v uint64\nv, p = take(p)\nif v > 3 { x = x + 1 } else { break } }"},
	} {
		for _, avm := range []int{13, 14} {
			short, err := BuildWith("p.go", []byte(methodic(take, c[0])), Options{AVM: avm})
			if err != nil {
				t.Fatal(err)
			}
			long, err := BuildWith("p.go", []byte(methodic(takeLong, c[1])), Options{AVM: avm})
			if err != nil {
				t.Fatal(err)
			}
			if string(short.Files["approval.bin"]) != string(long.Files["approval.bin"]) {
				t.Errorf("%s, AVM %d: %d bytes, long form %d", c[0], avm, short.Size["approval"], long.Size["approval"])
			}
		}
	}
}

// Methods have names of their own.
func TestMethodNames(t *testing.T) {
	for _, src := range []string{
		methodic("func (p Position) next() uint64 { return next(p.A) }\nfunc (l Leg) next() uint64 { return l.N }\nfunc (s State) positions() State { return s }\nfunc (s State) Open() bool { return s == Open }",
			"x = p.next() + p.Legs[0].next()\non = s.positions().Open()"),
		methodic("func (p Position) init() {}\nfunc (p Position) main() {}\nfunc (p Position) len() uint64 { return len(p.Data) }\nfunc (p Position) Must() uint64 { return p.A }\nfunc (p Position) Set(n uint64) uint64 { return n }\nfunc (p Position) Itob() uint64 { return 4 }\nfunc (p Position) uint64() uint64 { return 5 }\nfunc (p Position) String() uint64 { return 1 }",
			"p.init()\np.main()\nx = p.len() + p.Must() + p.Set(4) + p.Itob() + p.uint64() + p.String()"),
	} {
		mustBuild(t, src)
	}
	// The names of a package and of a type with methods can be the same.
	files := module("own/position/a.go", lib+"position\nfunc Value() uint64 { return 7 }\n")
	a, err := BuildWith("c.go", []byte(head+"import pos \"example.com/m/own/position\"\ntype position struct { A uint64 }\nfunc (p position) Value() uint64 { return p.A + 1 }\n"+
		"//tealgo:method\nfunc Run(p position) uint64 { return p.Value() * pos.Value() + p.Value() }\n"+tail), Options{Module: files, Plain: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{"\nf_position.Value:", "\nf_example.com/m/own/position.Value:"} {
		if !strings.Contains(string(a.Files["approval.teal"]), label) {
			t.Error("no label", label)
		}
	}
}

func TestRejectMethods(t *testing.T) {
	const value = "func (p Position) Value(rate uint64) uint64 { return p.A * rate }\n"
	for _, c := range []struct{ id, at, says, top, body string }{
		{"E_SYNTAX", "(p [2]Position)", "a receiver has a type that this package declares", "func (p [2]Position) F() {}", ""},
		{"E_SYNTAX", "(p []Leg)", "a receiver has a type that this package declares", "func (p []Leg) F() {}", ""},
		{"E_SYNTAX", "(p Raw[Leg])", "a receiver has a type that this package declares", "func (p Raw[Leg]) F() {}", ""},
		{"E_NAME", "Bank Position", "conflicts with another name", "const Bank = 1\nfunc (Bank Position) F() {}", ""},
		{"E_NAME", "p uint64", "conflicts with another name", "func (p Position) F(p uint64) {}", ""},
		{"E_NAME", "_()", "needs a name", "func (p Position) _() {}", ""},
		{"E_TYPE", "uint64) F", "is built in", "func (p uint64) F() {}", ""},
		{"E_TYPE", "bytes) F", "is built in", "func (p bytes) F() {}", ""},
		{"E_TYPE", "uint24) F", "is built in", "func (p uint24) F() {}", ""},
		{"E_TYPE", "Open) F", "no methods", "func (p Open) F() {}", ""},
		{"E_TYPE", "Bank) F", "no methods", "type Bank interface { F() }\nfunc (p Bank) F() {}", ""},
		{"E_NAME", "Nope) F", "unknown type Nope", "func (p Nope) F() {}", ""},
		{"E_NAME", "A()", "Position has a field A", "func (p Position) A() {}", ""},
		{"E_NAME", "A()", "Chair has a field A", "type Chair Position\nfunc (c Chair) A() {}", ""},
		{"E_NAME", "A()", "Chair has a field A", "type Chair Position\nfunc (c *Chair) A() { c.A = 1 }", ""},
		{"E_NAME", "N()", "Stool has a field N", "func (s Stool) N() {}\ntype Stool Chair\ntype Other = Leg\ntype Chair Other", ""},
		{"E_NAME", "A()", "Position has a field A", "type Seat = Position\nfunc (s Seat) A() {}", ""},
		{"E_CYCLE", "A\nfunc", "defined by itself", "type A B\ntype B A\nfunc (b B) F() {}", ""},
		{"E_NAME", "F() bool", "already has a method F", "func (p Position) F() {}\nfunc (q Position) F() bool { return true }", ""},
		{"E_DIRECTIVE", "//tealgo:method\nfunc (p", "no entry point", "//tealgo:method\nfunc (p Position) F() {}", ""},
		{"E_DIRECTIVE", "//tealgo:clear\nfunc (p", "no entry point", "//tealgo:clear\nfunc (p Position) clear() bool { return true }", ""},
		{"E_CYCLE", "F() uint64", "Position.F calls itself", "func (p Position) F() uint64 { return p.F() }", ""},
		{"E_CYCLE", "F() uint64", "Position.F calls itself", "func (p Position) F() uint64 { return back(p) }\nfunc back(p Position) uint64 { return p.F() }", ""},
		{"E_TYPE", "+ true }", "operator + on uint64 and bool", "func (p Position) F() uint64 { return p.A + true }", ""}, // not used
		{"E_TYPE", "Value\n", "no method values", value, "f := p.Value\n_ = f"},
		{"E_TYPE", "Value == 1", "no method values", value, "on = p.Legs[0].N == 1 && p.Value == 1"},
		{"E_TYPE", "Position.Value(p", "call Value on a value of it", value, "x = Position.Value(p, 1)"},
		{"E_TYPE", "Position.Value\n", "call Value on a value of it", value, "f := Position.Value\n_ = f"},
		{"E_TYPE", "Value(1)", "Leg has no method Value", value, "x = p.Legs[0].Value(1)"},
		{"E_TYPE", "Value(1)", "uint64 has no method Value", value, "x = x.Value(1)"},
		{"E_TYPE", "Value(1)", "[2]Position has no method Value", value, "x = rows.Value(1)"},
		{"E_TYPE", "Data()", "Data is a field of Position", value, "_ = p.Data()"},
		{"E_TYPE", "p.Value()", "Position.Value takes 1 arguments, got 0", value, "x = p.Value()"},
		{"E_TYPE", "p.Value(1, 2)", "takes 1 arguments, got 2", value, "x = p.Value(1, 2)"},
		{"E_TYPE", "on)\n", "want uint64, got bool", value, "x = p.Value(on)\n"},
		{"E_TYPE", "uint64](1)", "takes no type arguments", value, "x = p.Value[uint64](1)"},
		{"E_TYPE", "Value(1)", "State has no method Value", value, "x = s.Value(1)"},
		{"E_TYPE", "p.Value(1)", "result is not used", value, "p.Value(1)"},

		{"E_SYNTAX", "(p **Position)", "a receiver has a type that this package declares", "func (p **Position) F() {}", ""},
		{"E_SYNTAX", "(p *[2]Position)", "a receiver has a type that this package declares", "func (p *[2]Position) F() {}", ""},
		{"E_TYPE", "uint64) F", "is built in", "func (p *uint64) F() {}", ""},
		{"E_NAME", "Add() bool", "already has a method Add", add + "func (p Position) Add() bool { return true }", ""},
		{"E_SYNTAX", "*Position) {", "only the receiver of a method can be a pointer", "func f(p *Position) {}", ""},
		{"E_SYNTAX", "*Position {", "only the receiver of a method can be a pointer", "func f() *Position { return p }", ""},
		{"E_SYNTAX", "*Leg }", "only the receiver of a method can be a pointer", "type Bad struct { L *Leg }", ""},
		{"E_SYNTAX", "*Leg\n", "only the receiver of a method can be a pointer", "", "var l *Leg\n"},
		{"E_SYNTAX", "&p", "there are no pointers", "", "q := &p"},
		{"E_SYNTAX", "&p", "there are no pointers", add, "(&p).Add(1)"},
		{"E_SYNTAX", "*rows[0]", "there are no other pointers", "", "q := *rows[0]"},
		{"E_TYPE", "*p", "there are no other pointers", "", "q := *p"},
		{"E_TYPE", "*nope", "there are no other pointers", "", "q := *nope"},
		{"E_TYPE", "*q", "there are no other pointers", "func (p *Position) F(q Position) { p.A = (*q).A }", ""},
		{"E_TYPE", "p\n", "write *p for a copy", "func (p *Position) F() { q := p\n_ = q }", ""},
		{"E_TYPE", "p)", "write *p for a copy", "func f(p Position) {}\nfunc (p *Position) F() { f(p) }", ""},
		{"E_TYPE", "p }", "write *p for a copy", "func (p *Position) F() Position { return p }", ""},
		{"E_TYPE", "p == q", "write *p for a copy", "func (p *State) F(q State) bool { return p == q }", ""},
		{"E_TYPE", "p == nil", "write *p for a copy", "func (p *Position) F() bool { return p == nil }", ""},
		{"E_TYPE", "p = Position", "p is a pointer and stays the same", "func (p *Position) F() { p = Position{} }", ""},
		{"E_TYPE", "p, n := ", "p is a pointer and stays the same", "func (p *Position) F() { p, n := *p, 1\n_ = n }", ""},
		{"E_TYPE", "*p := ", "does not declare", "func (p *Position) F() { *p := 1 }", ""},
		{"E_TYPE", "p = 1 }", "p is Position, not uint64", "func (p *Position) F(q Position) { *p = 1 }", ""},
		{"E_FLOW", "}\n//", "missing return", "func (p *Position) F() uint64 { p.A = 1 }\n//", ""},
		{"E_TYPE", "return 1, 2", "want 1 results, got 2", "func (p *Position) F() uint64 { return 1, 2 }", ""},
		{"E_CYCLE", "F() {", "Position.F calls itself", "func (p *Position) F() { p.G() }\nfunc (p *Position) G() { p.F() }", ""},
		{"E_TYPE", "r.Add", "loop binding r cannot be changed", add, "for i, r := range rows { r.Add(i) }"},
		{"E_TYPE", "r.S.Next()", "loop binding r cannot be changed", move, "for _, r := range rows { r.S.Next() }"},
		{"E_TYPE", "positions.Must(who)", "positions is in storage: copy the value to a variable, change that and write it back with Set", add, "positions.Must(who).Add(1)"},
		{"E_TYPE", "positions.Must(who).Legs[0]", "positions is in storage", enlarge, "positions.Must(who).Legs[0].Clear()"},
		{"E_TYPE", "positions.Other(5).Must(who)", "positions is in storage", add, "positions.Other(5).Must(who).Add(1)"},
		{"E_TYPE", "table.Part(1)[0]", "table is in storage", enlarge + "type Fix struct { A uint64 }\nfunc (f *Fix) Up() { f.A++ }\nvar table = BoxMap[uint64, [2]Fix](\"t\")", "table.Part(1)[0].Up()"},
		{"E_TYPE", "Open.Next()", "has to be a variable", move, "s = Open.Next()"},
		{"E_TYPE", "Position{A: 1}", "has to be a variable", add, "Position{A: 1}.Add(1)"},
		{"E_TYPE", "f(p)", "has to be a variable", add + "func f(p Position) Position { return p }", "f(p).Add(1)"},
		{"E_TYPE", "State(x)", "has to be a variable", move, "s = State(x).Next()"},
		{"E_TYPE", "Add\n", "no method values", add, "f := p.Add\n"},
		{"E_TYPE", "p.Take()", "result is not used", take, "p.Take()"},
		{"E_TYPE", "p.Add(1)", "want one value, got 0", add, "x = 1 + p.Add(1)"},
		{"E_SYNTAX", "Leg }", "named fields", "type Both struct { Leg }", ""},
	} {
		src := methodic(c.top, c.body)
		from := strings.Index(src, c.top)
		if c.body != "" {
			from = strings.Index(src, c.body)
		}
		want(t, c.id, c.at, src, from)
		says(t, src, c.says)
		if _, err := Build("x.go", []byte(src)); err != nil && strings.Contains(err.Error(), "\n") {
			t.Errorf("one mistake, but\n%v", err)
		}
	}
	// A stored value is copied, changed and written back.
	mustBuild(t, methodic(add, "q := positions.Must(who)\nq.Add(1)\npositions.Set(who, q)"))
	for body, id := range map[string]string{"x = *x": "E_TYPE", "who = &who": "E_SYNTAX"} {
		want(t, id, body[strings.IndexAny(body, "*&"):], inBody(body), 0)
	}
}

// Methods belong to the package of their type and are exported like functions.
func TestSharedMethods(t *testing.T) {
	const own = lib + "own\ntype Row struct { A uint64 }\ntype Kind uint64\nconst Good Kind = 3\nfunc (r Row) Sum(k Kind) uint64 { return r.hidden() + uint64(k.Up()) }\nfunc (r Row) hidden() uint64 { return r.A }\n"
	const more = lib + "own\nfunc (k Kind) Up() Kind { return k + 1 }\n" // another file of the package
	files := module("own/a.go", own, "own/b.go", more)
	build := func(top, body string) (*Artifact, error) {
		return BuildWith("c.go", []byte(head+"import \"example.com/m/own\"\n"+top+"\n//tealgo:method\nfunc Run(r own.Row, k own.Kind) uint64 {\n"+body+"\n}\n"+tail), Options{Module: files, Plain: true})
	}
	short, err := build("", "return r.Sum(k) + own.Row{A: 4}.Sum(own.Good.Up())")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(short.Files["approval.teal"]), "\nf_own.Row.Sum:") {
		t.Error("no readable label")
	}
	long, err := BuildWith("c.go", []byte(head+"type Row struct { A uint64 }\nfunc sum(r Row, k uint64) uint64 { return hidden(r) + up(k) }\nfunc hidden(r Row) uint64 { return r.A }\nfunc up(k uint64) uint64 { return k + 1 }\n"+
		"//tealgo:method\nfunc Run(r Row, k uint64) uint64 {\nreturn sum(r, k) + sum(Row{A: 4}, up(3))\n}\n"+tail), Options{Plain: true})
	if err != nil {
		t.Fatal(err)
	}
	if string(short.Files["approval.bin"]) != string(long.Files["approval.bin"]) {
		t.Error("other bytes")
	}
	for _, c := range [][3]string{
		{"", "return r.hidden()", "E_NAME: hidden is not exported by package example.com/m/own"},
		{"func (r own.Row) More() {}", "return 1", "E_NAME: own.Row belongs to another package"},
		{"", "return own.Row.Sum(r, k)", "E_TYPE: own.Row is a type, call Sum on a value of it"},
		{"", "return own.Sum(r, k)", "E_NAME: package example.com/m/own has no Sum"},
	} {
		if _, err := build(c[0], c[1]); err == nil || !strings.Contains(err.Error(), c[2]) {
			t.Errorf("got %v, want %s", err, c[2])
		}
	}
}

// The hidden variables of many calls share their place.
func TestManyChanges(t *testing.T) {
	for _, line := range []string{"Log(Itob(c.Take()))", "x = c.Take() + 1", "if c.Take() > 3 { x++ }", "for c.Take() > 3 { x++ }", "switch c.Take() {\ncase 1:\nx++\n}"} {
		src := "//tealgo:app extra=3\npackage p\ntype Count uint64\nfunc (c *Count) Take() uint64 { *c--; return uint64(*c) }\n" +
			"//tealgo:method\nfunc Run(x uint64, c Count) uint64 {\n" + strings.Repeat(line+"\n", 260) + "return x + uint64(c)\n}\n" + tail
		if _, err := BuildWith("p.go", []byte(src), Options{Plain: true}); err != nil {
			t.Errorf("%s: %v", line, err)
		}
	}
}
