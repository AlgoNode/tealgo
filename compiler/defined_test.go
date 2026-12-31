package compiler

import (
	"strings"
	"testing"
)

// A declared type makes the program of the type that it stands for.
func TestDefinedPairs(t *testing.T) {
	const names = "type Role string\ntype Owner address\ntype Flag bool\ntype Data bytes\ntype Rate ufixed64x2\ntype Seat Leg\ntype Tags []Role\nconst Admin Role = \"admin\"\nconst yes = true\n"
	const plain = "type Tags []string\nconst Admin string = \"admin\"\nconst yes = true\n"
	long := strings.NewReplacer("Role(\"", "string(\"", "Role", "string", "Owner", "address", "Flag", "bool", "Data", "bytes", "Rate", "ufixed64x2", "Seat", "Leg")
	var list []pair
	for _, c := range []struct{ name, top, body string }{
		{"text", "", "r := Role(\"a\")\nr += \"b\"\nif r == Admin || r != \"x\" { r = r + Role(Itob(x)) }\nvar q Role = \"q\"\nvar z Role\nLog(bytes(r + q + z))\nLog(Itob(len(r)))"},
		{"bytes", "", "d := Data(Itob(x))\nd = d[1:y] + \"ab\" + d[y:]\nfor _, c := range d { x += uint64(c) }\nx += uint64(d[1])\nLog(bytes(d))\nvar e Data\nLog(bytes(e) + Encode(d))"},
		{"truth", "", "f := Flag(on)\nf = f && x > y || !f\nvar g Flag = x == y\ng = yes\nif x > 7 { g = !(x == y) }\nif f && !g || f == true { x++ }\nfor f && x < 5 { x++; f = x != 3 }\nAssert(bool(f), \"no\")\nLog(Encode(f) + Encode(g))"},
		{"address", "", "o := Owner(who)\nif o == Owner(Zero()) || address(o) == app.Address { x++ }\nvar n Owner\nLog(Encode(o) + Encode(n))\nx += Balance(address(o))"},
		{"decimal", "", "var r Rate = 1.25\nif r > Rate(0.5) { r = FromScaled[Rate](x) }\nLog(Itob(Scaled(r)))"},
		{"record", "", "l := Seat{N: x, Tag: \"a\"}\nl.N++\nif l != (Seat{1, \"b\"}) { l = Seat(p.Legs[0]) }\np.Legs[1] = Leg(l)\nrow := []Seat{l, {N: 2}}\nLog(Encode(row))"},
		{"storage", "func (o Owner) votes() uint64 { return 1 }\nvar roles = BoxMap[Role, Owner](\"r\")\nvar now = Global[Data](\"d\")\nvar open = Box[Flag](\"f\")\nvar mine = BoxMap[Owner, uint64](\"l\")\n", "roles[Role(\"a\")] = Owner(who)\nif o, ok := roles[\"b\"]; ok { roles[\"c\"] = o }\nnow = \"abc\"\nnow += Data(Itob(x))\nopen = true\nopen = Flag(on)\nif open { x++ }\nmine[Owner(who)] = x\nx += roles.GetOr(\"x\", Owner(who)).votes()"},
		{"functions", "func (r Role) long() bool { return len(r) > 5 }\nfunc both(r Role, f Flag) (Role, Flag) { return r + \"!\", f && r != \"\" }\n", "r := Role(\"abc\")\nr += \"def\"\nq, f := both(r, x > 1)\nif q.long() && bool(f) { x++ }\nLog(bytes(q))"},
		{"lists", "", "tags := Tags{\"a\", Admin}\ntags = append(tags, \"b\", Role(Itob(x)))\nflags := [3]Flag{true, x > y}\nflags[2] = !flags[1]\nfor _, r := range tags { x += len(r) }\nif flags[2] { x++ }\nLog(Encode(tags) + Encode(flags))"},
		{"inference", "func same[T ~string | ~bytes | ~bool](a, b T) bool { return a == b }\n", "r, f, d := Role(Itob(x)), Flag(on), Data(Itob(y))\nif same(\"a\", r) || same(true, f) || same(d, \"b\") { x++ }"},
		{"codec", "", "r := Decode[Role](Encode(x))\nf, d := Decode[Flag](Encode(on)), Decode[[2]Data](Encode(x))\nswitch r {\ncase Admin, \"b\": x = 1\ncase \"c\": x = 2\n}\nif f { x += len(d[1]) + SizeOf[Owner]() + SizeOf[Flag]() }"},
	} {
		list = append(list, pair{c.name, names + c.top, c.body, plain + long.Replace(c.top), long.Replace(c.body)})
	}
	for i := range list { // what has no methods in the plain form is a function there
		c := &list[i]
		c.longTop = strings.NewReplacer("func (r string) long() bool", "func long(r string) bool", "func (o address) votes()", "func votes(o address)").Replace(c.longTop)
		c.longBody = strings.NewReplacer("roles.GetOr(\"x\", address(who)).votes()", "votes(roles.GetOr(\"x\", address(who)))", "func (o address) votes()", "func votes(o address)",
			"q.long()", "long(q)").Replace(c.longBody)
	}
	comparePairs(t, list)
}

type (
	goRole string
	goFlag bool
	goData []byte
	goRow  struct {
		Who goRole
		On  goFlag
	}
	goSeat goRow
)

func (r goRole) valid() bool      { return r != "" && r != goAdmin }
func (r *goRole) add(more goRole) { *r += more }

const goAdmin goRole = "admin"

func TestDefinedAsInGo(t *testing.T) {
	const top = `type Role string
type Flag bool
type Data bytes
type Row struct { Who Role; On Flag }
type Seat Row
const Admin Role = "admin"
func (r Role) valid() bool { return r != "" && r != Admin }
func (r *Role) add(more Role) { *r += more }
func same[T ~string](x, y T) bool { return x == y }
`
	call := runs(t, top, "s string, on bool", `r := Role(s)
f := Flag(on) || r == "abc"
Log(Encode(r.valid()) + Encode(f && r != Admin) + Encode(!f) + Encode(same(r, Admin)))
seat := Seat{r, f}
if seat == (Seat{"abc", true}) { seat = Seat(Row{Who: "none"}) }
r.add("-" + seat.Who)
switch r {
case "-": r = "empty"
case "admin-admin", "abc-none": r += "!"
}
Log(bytes(r))
d := Data(s)
sum := uint64(0)
for i, c := range d { sum += uint64(c) * i }
d += "xyz"
Log(bytes(d[len(d)-3:]) + bytes(d))
Log(Itob(sum + len(r)))`, "run(string,bool)void")
	for _, s := range []string{"", "abc", "admin", "-", "żółw", strings.Repeat("ab", 300)} {
		for _, on := range []bool{false, true} {
			r := goRole(s)
			f := goFlag(on) || r == "abc"
			want := []string{boolean(r.valid()) + boolean(bool(f && r != goAdmin)) + boolean(bool(!f)) + boolean(r == goAdmin)}
			seat := goSeat{r, f}
			if seat == (goSeat{"abc", true}) {
				seat = goSeat(goRow{Who: "none"})
			}
			r.add("-" + seat.Who)
			switch r {
			case "-":
				r = "empty"
			case "admin-admin", "abc-none":
				r += "!"
			}
			d, sum := goData(s), uint64(0)
			for i, c := range d {
				sum += uint64(c) * uint64(i)
			}
			d = append(d, "xyz"...)
			want = append(want, string(r), string(d[len(d)-3:])+string(d), bigEndian(sum+uint64(len(r))))
			logs, ok := call(bigEndian(uint64(len(s)))[6:]+s, boolean(on))
			logged(t, s, want, logs, ok)
		}
	}
}

// Clients see the types behind the names. Only a record keeps its own.
func TestDefinedInterface(t *testing.T) {
	const top = "type Role string\ntype Owner address\ntype Flag bool\ntype Data bytes\ntype Tag = [4]byte\ntype Job struct { R Role; T Tag }\ntype Task Job\ntype Told = Job\n" +
		"const text = Template[Data](\"TEXT\")\nvar roles = BoxMap[Role, Owner](\"r\")\nvar jobs = BoxMap[Owner, Task](\"j\")\nvar now = Global[Data](\"n\")\n"
	const body = "//tealgo:method\nfunc Put(r Role, o Owner, f Flag, d [2]Data, j Told, k Task) (Role, []Flag, Tag) {\nroles[r] = o\njobs[o] = k\nnow = text\nEmit(j)\nEmit(k)\nreturn d[0:1][0], []Flag{f}, j.T\n}\n"
	names := head + top + strings.Replace(body, "d[0:1][0]", "Role(d[0])", 1) + tail
	plain := head + strings.NewReplacer("type Role string\ntype Owner address\ntype Flag bool\ntype Data bytes\ntype Tag = [4]byte\n", "", "type Task Job\ntype Told = Job\n", "type Task struct { R string; T [4]byte }\n",
		"Role(", "string(", "Role", "string", "Owner", "address", "Flag", "bool", "Data", "bytes", " Tag", " [4]byte", "Told", "Job").Replace(top+strings.Replace(body, "d[0:1][0]", "Role(d[0])", 1)) + tail
	o := Options{Templates: map[string]string{"TEXT": `"abc"`}}
	a, err := BuildWith("p.go", []byte(names), o)
	if err != nil {
		t.Fatal(err)
	}
	b, err := BuildWith("p.go", []byte(plain), o)
	if err != nil {
		t.Fatal(err, plain)
	}
	for _, file := range []string{"approval.bin", "contract.arc56.json"} {
		if string(a.Files[file]) != string(b.Files[file]) {
			t.Errorf("another %s\n%s\n%s", file, a.Files[file], b.Files[file])
		}
	}
	if !strings.Contains(string(a.Files["manifest.json"]), "put(string,address,bool,byte[][2],(string,byte[4]),(string,byte[4]))(string,bool[],byte[4])") {
		t.Errorf("%s", a.Files["manifest.json"])
	}
	for _, name := range []string{"Role", "Owner", "Flag", "Data", "Told"} {
		if text := string(a.Files["contract.arc56.json"]) + string(a.Files["manifest.json"]) + a.IR; strings.Contains(text, name) {
			t.Errorf("the name %s leaks\n%s", name, text)
		}
	}
}

// A second name gives the program of the first one, also across packages.
func TestAliasPairs(t *testing.T) {
	comparePairs(t, []pair{
		{"number", "type ID = uint64\ntype Key = ID\nconst first ID = 3\nfunc next2(x Key) ID { return x + first }\n", "x = next2(ID(y))\nvar z Key = x\nLog(Itob(z))", "const first uint64 = 3\nfunc next2(x uint64) uint64 { return x + first }\n", "x = next2(uint64(y))\nvar z uint64 = x\nLog(Itob(z))"},
		{"array", "const size = 4\ntype Tag = [size]byte\ntype Tags = []Tag\nvar tags = BoxMap[Tag, Tags](\"t\")\n", "a := Tag{1, 2}\ntags[a] = Tags{a, {3}}\nb := [4]byte(a)\na = b\nLog(Encode(tags[a]) + Itob(SizeOf[Tag]()))",
			"var tags = BoxMap[[4]byte, [][4]byte](\"t\")\n", "a := [4]byte{1, 2}\ntags[a] = [][4]byte{a, {3}}\nb := [4]byte(a)\na = b\nLog(Encode(tags[a]) + Itob(SizeOf[[4]byte]()))"},
		{"record", "type Seat = Leg\nfunc (s Seat) twice() uint64 { return s.N * 2 }\n", "l := Seat{N: x}\nl = p.Legs[0]\nx += l.twice() + (Leg{N: 1}).twice()", "func (s Leg) twice() uint64 { return s.N * 2 }\n", "l := Leg{N: x}\nl = p.Legs[0]\nx += l.twice() + (Leg{N: 1}).twice()"},
		{"declared type", "type Mode = State\ntype Word = bytes\n", "m := Mode(2) + Open\nm = s\nx = uint64(m)\nw := Word(\"a\")\nLog(w)", "", "m := State(2) + Open\nm = s\nx = uint64(m)\nw := bytes(\"a\")\nLog(w)"},
		{"field and key", "type A = uint64\ntype B = Leg\ntype Pair struct { A A; B B }\n", "q := Pair{A: x, B: B{N: 1}}\nq.A++\nLog(Encode(q))", "type Pair struct { A uint64; B Leg }\n", "q := Pair{A: x, B: Leg{N: 1}}\nq.A++\nLog(Encode(q))"},
		{"interface", "type Shop interface { Price(n uint64) uint64 }\ntype Store = Shop\ntype Narrower = interfaceOf\ntype interfaceOf interface { uint64 | uint8 }\nfunc keep[T Narrower](v T) T { return v }\n", "x = Store{ApplicationID: y, Fee: 0}.Price(keep(x))", "type Shop interface { Price(n uint64) uint64 }\nfunc keep[T uint64 | uint8](v T) T { return v }\n", "x = Shop{ApplicationID: y, Fee: 0}.Price(keep(x))"},
	})
	const library = "//tealgo:package\npackage keys\n\nconst size = 4\n\ntype Tag = [size]byte\n\ntype Row struct {\n\tT Tag\n\tN ID\n}\n\ntype Line = Row\n\ntype ID = uint64\n\nfunc First(t Tag) byte { return t[0] }\n"
	const contract = head + "import \"example.com/m/keys\"\ntype Mine = keys.Line\n//tealgo:method\nfunc Run(r Mine, t keys.Tag, n keys.ID) byte {\nr.T = t\nr = keys.Row{T: keys.Tag{1}, N: n}\nreturn keys.First(r.T)\n}\n" + tail
	a, err := BuildWith("p.go", []byte(contract), Options{Module: module("keys/keys.go", library)})
	if err != nil {
		t.Fatal(err)
	}
	long := strings.NewReplacer("type Mine = keys.Line\n", "", "Mine", "keys.Row", "keys.Tag", "[4]byte", "keys.ID", "uint64").Replace(contract)
	b, err := BuildWith("p.go", []byte(long), Options{Module: module("keys/keys.go", strings.NewReplacer("Tag = [size]byte", "Tag2 = [4]byte", "Tag", "[4]byte").Replace(library))})
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"approval.bin", "contract.arc56.json"} {
		if string(a.Files[file]) != string(b.Files[file]) {
			t.Errorf("another %s", file)
		}
	}
}

func TestRejectDefined(t *testing.T) {
	const top = "type Role string\ntype Owner address\ntype Flag bool\ntype Data bytes\ntype Tag = [4]byte\ntype Copy Row\ntype Near struct { Who address; N uint64; Small uint16; Q Point }\nconst Admin Role = \"a\"\nvar roles = BoxMap[Role, uint64](\"q\")\nfunc needs(r Role) {}\n"
	source := strings.Replace(hinted, "package p\n", "package p\n"+top, 1)
	refusals(t, []struct{ at, body, reason string }{
		{"== text", "_ = Role(\"a\") == text", "E_TYPE: operator == on Role and string, convert the string with Role(...)"},
		{"text", "var r Role = text; _ = r", "E_TYPE: r is Role, not string, convert it with Role(...)"},
		{"data", "var r Data = data; _ = r", "E_TYPE: r is Data, not bytes, convert it with Data(...)"},
		{"text)", "needs(text)", "E_TYPE: want Role, got string, convert it with Role(...)"},
		{"Admin)", "Log(Admin)", "E_TYPE: want bytes, got Role, convert it with bytes(...)"},
		{"text]", "roles[text] = 1", "E_TYPE: want Role, got string, convert it with Role(...)"},
		{"&& on", "if Flag(on) && on { x++ }", "E_TYPE: operator && on Flag and bool, convert the bool with Flag(...)"},
		{"flag:", "flag := Flag(on)\nswitch { case flag: x = 1 }", "E_TYPE: want bool, got Flag, convert it with bool(...)"},
		{"flag:", "flag := Flag(on)\nswitch { case on: x = 1; case x > 5, flag: x = 2 }", "E_TYPE: want bool, got Flag, convert it with bool(...)"},
		{"!flag", "flag := Flag(on)\nswitch { case !flag, on: x = 1 }", "E_TYPE: want bool, got Flag, convert it with bool(...)"},
		{"flag, ", "flag := Flag(on)\nswitch { case flag, x > 5: x = 1 }", "E_TYPE: want bool, got Flag, convert it with bool(...)"},
		{"|| Flag", "g := on || Flag(on); _ = g", "E_TYPE: operator || on bool and Flag, convert the Flag with bool(...)"},
		{"Flag", "Assert(Flag(on))", "E_TYPE: want bool, got Flag, convert it with bool(...)"},
		{"on", "var g Flag = on; _ = g", "E_TYPE: g is Flag, not bool, convert it with Flag(...)"},
		{"Owner", "x = Balance(Owner(who))", "E_TYPE: want address, got Owner, convert it with address(...)"},
		{"data)", "_ = Owner(data)", "E_TYPE: cannot convert bytes to Owner, write Owner(AsAddress(...))"},
		{"who)", "_ = Role(who)", "E_TYPE: cannot convert address to Role"},
		{"who)", "_ = Data(who)", "E_TYPE: cannot convert address to Data, write Encode(x)"},
		{"x)", "_ = Flag(x)", "E_TYPE: cannot convert uint64 to Flag, compare it as in x != 0"},
		{"row", "var c Copy = row; _ = c", "E_TYPE: c is Copy, not Row, convert it with Copy(...)"},
		{"row)", "_ = Near(row)", "E_TYPE: cannot convert Row to Near"},
		{"x)", "_ = Copy(x)", "E_TYPE: cannot convert uint64 to Copy"},
		{"Tag :=", "Tag := 1; _ = Tag", "E_NAME: Tag conflicts with another name: it is a type, declared on line 7"},
	}, func(body string) string { return strings.Replace(source, "%s", body, 1) })
	refusals(t, []struct{ at, body, reason string }{
		{"biguint", "type A biguint", "E_TYPE: a declared type stands for a number, bool, string, bytes, address, an array or a record, not for biguint"},
		{"pay", "type A pay", noTransaction},
		{"cell", "type A cell", "E_ABI: a cell is only a local value"},
		{"A = B", "type A = B\ntype B = A", "E_CYCLE: type A is defined by itself"},
		{"A = [2]A", "type A = [2]A", "E_CYCLE: type A is defined by itself"},
		{"nope", "type A = nope", "E_NAME: unknown type nope"},
		{"nn", "type A = nn\nconst nn = 1", "E_NAME: unknown type nn"},
		{"= struct", "type A = struct { X uint64 }", "E_SYNTAX: a second name is for a type that has one, or for an array: write type A without the ="},
		{"= []T", "type A[T any] = []T", "E_SYNTAX: a second name is for a type that has one, or for an array: write type A without the ="},
		{"A = bool", "type A = uint64\ntype A = bool", "E_NAME: A is already declared: it is a type, declared on line 3"},
		{"[]byte", "type A = []byte", "E_TYPE: use bytes for a dynamic byte array"},
	}, func(top string) string { return head + top + "\n//tealgo:method\nfunc Run() {}\n" + tail })
}

// byte and uint8 mix without a conversion and make the program of one of them.
// An array without a name mixes with a named one of its form.
func TestBytePairs(t *testing.T) {
	const both = "type Digest [32]byte\ntype List []uint8\ntype Two struct { A byte; B uint8 }\ntype Pair struct { A, B uint8 }\nconst one byte = 1\nconst two uint8 = one + 1\nvar marks = BoxMap[uint8, byte](\"m\")\nvar sums = BoxMap[uint64, Digest](\"s\")\n" +
		"func first(d Digest) uint8 { return d[0] }\nfunc top[T uint8 | uint16](a, b T) T { if a > b { return a }\nreturn b }\nfunc some(b bytes) (byte, uint8) { return two, b[0] }\nfunc (t *Two) set(b byte) { t.B = b }\n"
	one := strings.NewReplacer("bytes", "bytes", "byte", "uint8")
	var list []pair
	for _, c := range [][2]string{
		{"variables", "b := Itob(x)\nvar u uint8 = b[7]\nu = b[6]\nu += b[5]\nv, w := some(b)\nv, w = w, v\nLog(Encode(u + b[1]) + Encode(v) + Encode(w))"},
		{"compare", "b := Itob(x)\nu := Narrow[uint8](y % 256)\nif u == b[7] || b[6] < u { x++ }\nswitch u {\ncase one, 7: x = 1\ncase two: x = 2\n}\nswitch b[7] { case two: y = 1 }\nLog(Itob(x + y))"},
		{"arrays", "b := Itob(x)\nl := []uint8{b[7], two, 'a'}\nl = append(l, b[6], one)\nvar n List = l\nl = n\nn = append(n, l...)\nq := [2]uint8{b[7], 1}\nif q == [2]byte{1, 1} { x++ }\nLog(Encode(n) + Encode(q) + Itob(x))"},
		{"named arrays", "var a [32]byte = Digest{7}\na[1] = Narrow[uint8](y % 256)\nvar d Digest = a\nif d == a { x += uint64(first(a)) }\nsums[x] = a\na = sums[x]\nd, a = a, d\nLog(Encode(d) + Encode([2]Digest{a, d}) + Encode(sums.GetOr(9, a)))"},
		{"records", "b := Itob(x)\nr := Two{b[7], b[6]}\nr = Two(Pair{two, one})\nr.set(b[5])\nr.A++\nLog(Encode(r) + Encode(max(r.A, r.B, 3)))"},
		{"storage", "b := Itob(x)\nu := Narrow[uint8](y % 256)\nmarks[b[7]] = u\nmarks[u] += b[7]\nu = marks.GetOr(b[6], two)\nLog(Encode(u))"},
		{"generic", "b := Itob(x)\nu := Narrow[uint8](y % 256)\nLog(Encode(top(u, b[7])) + Encode(top[uint8](b[7], u)))"},
		{"conversions", "b := Itob(x)\nu := byte(Narrow[uint8](y % 256))\nLog(Encode(uint8(b[7])) + Encode(u) + Encode(uint8(one) + byte(two)))"},
	} {
		list = append(list, pair{c[0], both, c[1], one.Replace(both), one.Replace(c[1])})
	}
	comparePairs(t, list)
}

func TestByteAsInGo(t *testing.T) {
	type digest [4]byte
	call := runs(t, "type Digest [4]byte\ntype Both struct { A byte; B uint8 }\nfunc mix(a byte, b uint8) uint8 { return a ^ b &^ 15 }\nfunc whole(d Digest) [4]uint8 { return d }\n", "a byte, b uint8", `r := Both{b, a}
a, r.A = r.A, b
r.B |= a
var d Digest = [4]byte{a, r.A, mix(b, a), mix(a, b)}
e := whole(d)
e[3] = b
if e == d { r.A = d[3] }
for _, c := range e { a ^= c }
Log(Encode(a) + Encode(r) + Encode(d) + Encode(e))`, "run(byte,uint8)void")
	mix := func(a byte, b uint8) uint8 { return a ^ b&^15 }
	for a := 0; a < 256; a += 5 {
		for _, b := range []uint8{0, 1, 15, 16, 127, 128, 255, uint8(a)} {
			a := byte(a)
			want := string([]byte{a, b})
			rA, rB := b, a
			a, rA = rA, b
			rB |= a
			var d digest = [4]byte{a, rA, mix(b, a), mix(a, b)}
			e := [4]uint8(d)
			e[3] = b
			if e == d {
				rA = d[3]
			}
			for _, c := range e {
				a ^= c
			}
			logs, ok := call(want[:1], want[1:])
			logged(t, want, []string{string([]byte{a, rA, rB}) + string(d[:]) + string(e[:])}, logs, ok)
		}
	}
}

// A signature has the spelling that its entry point, record or interface has.
// What the compiler finds by itself never reaches one.
func TestByteInterface(t *testing.T) {
	const top = "type Tag [4]byte\ntype Sum [4]uint8\ntype Octet = byte\ntype Small uint8\ntype Row struct { A byte; B uint8; T Tag; S Sum }\nvar marks = BoxMap[uint8, byte](\"m\")\n" +
		"type Other interface { Send(a uint8, b byte) uint8 }\nfunc id[T any](v T) T { return v }\n"
	a, err := BuildWith("p.go", []byte(head+top+"//tealgo:method\nfunc Put(a byte, b uint8, c Octet, d Small, x [2]uint8, y [2]byte, r Row, l []uint8, m bytes) (uint8, byte, Row) {\nx = y\nEmit(Row{b, a, x2(y), x2(x)})\nmarks[a] = b\n_ = Other{ApplicationID: 1, Fee: 0}.Send(a, b)\n_, _, _, _ = c, d, l, m\nreturn id(a), id(b), Row{b, a, r.S2(), r.T2()}\n}\n"+
		"func x2(a [2]byte) [4]uint8 { return [4]uint8{a[0], a[1]} }\nfunc (r Row) S2() [4]byte { return r.S }\nfunc (r Row) T2() [4]uint8 { return r.T }\n"+tail), Options{})
	if err != nil {
		t.Fatal(err)
	}
	const row = "(byte,uint8,byte[4],uint8[4])"
	text := string(a.Files["contract.arc56.json"]) + string(a.Files["manifest.json"])
	for _, want := range []string{"put(byte,uint8,byte,uint8,uint8[2],byte[2]," + row + ",uint8[],byte[])(uint8,byte," + row + ")", `"keyType":"uint8"`, `"valueType":"byte"`} {
		if !strings.Contains(text, want) {
			t.Errorf("%s is not in\n%s", want, text)
		}
	}
	if sent := selectorOf("send(uint8,byte)uint8"); !strings.Contains(string(a.Files["approval.bin"]), sent) {
		t.Error("the call has another selector")
	}
	if event := selectorOf("Row" + row); !strings.Contains(string(a.Files["approval.bin"]), event) {
		t.Error("the event has another selector")
	}
}

func TestRejectByte(t *testing.T) {
	refusals(t, []struct{ at, body, reason string }{
		{"uint8]", "func f[T byte | uint8](a T) {}", "E_TYPE: the constraint lists uint8 twice, byte and uint8 are one type"},
		{"mark", "type Small uint8\nconst c Small = mark\nconst mark byte = 1", "E_TYPE: want Small, got byte, convert it with Small(...)"},
		{"return", "type A [4]byte\ntype B [4]uint8\nfunc f(a A) B { return a }", "E_TYPE: result 1: want B, got A, convert it with B(...)"},
		{"return", "type A [4]byte\nfunc f(a [2]A) [2][4]byte { return a }", "E_TYPE: result 1: want [2][4]byte, got [2]A"},
		{"[]byte", "func f(a []byte) {}", "E_TYPE: use bytes for a dynamic byte array"},
	}, func(top string) string { return head + top + "\n//tealgo:method\nfunc Run() {}\n" + tail })
}
