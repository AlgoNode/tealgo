package compiler

import (
	"fmt"
	"go/constant"
	"go/token"
	"go/types"
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"
)

// The length of a constant text is a constant, as in Go. The program is that of
// the number itself.
func TestLengthPairs(t *testing.T) {
	const names = "const name = \"bal\" + \"ance\"\nconst size = len(name) + 8\n"
	comparePairs(t, []pair{
		{"the item", names, "Log(Itob(size))", "const size uint64 = 15\n", "Log(Itob(size))"},
		{"before the name", "const size = len(name) + 8\nconst name = \"balance\"\n", "Log(Itob(size))", "const size uint64 = 15\n", "Log(Itob(size))"},
		{"every text", "type Role string\nconst a = len(\"\\xff\\u00e9\") + len(string(\"ab\")) + len(Role(\"abc\")) + len(FromHex(\"00ff\")) + len((bytes(\"\")))\n", "Log(Itob(a))", "const a uint64 = 10\n", "Log(Itob(a))"},
		{"both names", "const a, b, c = Len(\"abc\"), avm.len(\"ab\"), avm.Len(\"a\")\n", "Log(Itob(a + b + c))", "const a, b, c uint64 = 3, 2, 1\n", "Log(Itob(a + b + c))"},
		{"conversion", names + "const short = uint8(len(name))\n", "Log(Encode(short))", "const short uint8 = 7\n", "Log(Encode(short))"},
		{"comparison", names + "const large = len(name) > 6 && len(name) != 8\n", "Log(Encode(large))", "const large = true\n", "Log(Encode(large))"},
		{"array", names + "type Row struct { A [len(name)]byte; B [len(\"ab\") * 2]uint16 }\n", "r := Row{}\nr.A[6] = 1\nLog(Encode(r))",
			"type Row struct { A [7]byte; B [4]uint16 }\n", "r := Row{}\nr.A[6] = 1\nLog(Encode(r))"},
		{"in a function", names, "const (\nfirst = len(name) * (iota + 1)\nsecond\n)\nvar xs [len(name)]uint8\nxs[x] = 1\nLog(Encode(xs) + Itob(first + second))",
			"", "const (\nfirst uint64 = 7\nsecond uint64 = 14\n)\nvar xs [7]uint8\nxs[x] = 1\nLog(Encode(xs) + Itob(first + second))"},
		{"case", names, "switch x {\ncase len(name):\ny = 1\ncase len(name) + 1, 20:\ny = 2\n}", "", "switch x {\ncase 7:\ny = 1\ncase 8, 20:\ny = 2\n}"},
		{"bound", names, "for i := range len(name) + size {\nx += i\n}", names, "for i := range len(\"balance\") + size {\nx += i\n}"},
	})
	// In code len stays an operation, whose result cannot be below zero.
	call := runs(t, names, "n uint64", "Log(Itob(len(name) - n))", "run(uint64)void")
	for n, want := range map[uint64][]string{2: {bigEndian(5)}, 8: nil} {
		logs, ok := call(bigEndian(n))
		logged(t, "len in code", want, logs, ok)
	}
	src := inBody("Assert(len(\"abc\") - 4 > x)")
	if code := string(mustPlain(t, src).Files["approval.teal"]); !strings.Contains(code, "\nlen\n") {
		t.Errorf("a len in code became a constant, so a source that builds could be refused\n%s", code)
	}
}

// A template is a constant text too, also in a package.
func TestLengthOfTemplate(t *testing.T) {
	const library = "//tealgo:package\npackage names\n\nconst Prefix = Template[bytes](\"PREFIX\")\nconst Size = len(Prefix) + 8\n"
	src := app + "import \"example.com/m/names\"\nconst most = len(names.Prefix)\nvar total = Global[uint64](names.Prefix + \"t\")\n//tealgo:method\nfunc Run() uint64 {\ntotal = most\nreturn names.Size\n}\n" + tail
	plain := app + "var total = Global[uint64](\"ab:t\")\n//tealgo:method\nfunc Run() uint64 {\ntotal = 3\nreturn 11\n}\n" + tail
	a, err := BuildWith("c.go", []byte(src), Options{Module: module("names/names.go", library), Templates: map[string]string{"PREFIX": `"ab:"`}})
	if err != nil {
		t.Fatal(err)
	}
	if b := mustBuild(t, plain); string(a.Files["approval.bin"]) != string(b.Files["approval.bin"]) {
		t.Errorf("%s\n%s", a.Files["approval.teal"], b.Files["approval.teal"])
	}
	// The key that a build sets collides or is too long at this build only.
	for value, reason := range map[string]string{`"` + strings.Repeat("a", 64) + `"`: "E_SCHEMA: key exceeds 64 bytes"} {
		_, err := BuildWith("c.go", []byte(src), Options{Module: module("names/names.go", library), Templates: map[string]string{"PREFIX": value}})
		if err == nil || !strings.HasSuffix(err.Error(), reason) || strings.Contains(err.Error(), "aaa") {
			t.Errorf("%s: %v", value, err)
		}
	}
	_, err = BuildWith("c.go", []byte(strings.Replace(src, "total = most", "var xs [most]byte\ntotal = len(xs)", 1)), Options{Module: module("names/names.go", library), Templates: map[string]string{"PREFIX": `"ab:"`}})
	if err == nil || !strings.Contains(err.Error(), "Prefix has a value only when somebody builds") {
		t.Error(err)
	}
}

func TestRejectLengths(t *testing.T) {
	const other = "E_SYNTAX: a constant is a literal or an expression over other constants"
	refusals(t, []struct{ at, body, reason string }{
		{"b)", "const k = len(b)", "E_TYPE: b is a variable, and only constants can stand here"},
		{"xs)", "xs := [3]uint64{}\n_ = xs\nconst k = len(xs)", "E_TYPE: xs is a variable, and only constants can stand here"},
		{"nope", "const k = len(nope)", "E_NAME: nope is not declared"},
		{"5", "const k = len(5)", "E_TYPE: len in a constant is for a constant text, not for a number"},
		{"count", "const k = len(count)", "E_TYPE: len in a constant is for a constant text, not for a number"},
		{"uint8", "const k = len(uint8(5))", "E_TYPE: len in a constant is for a constant text, not for uint8"},
		{"true", "const k = len(true)", "E_TYPE: len in a constant is for a constant text, not for bool"},
		{"Address", "const k = len(Address(\"Y76M3MSY6DKBRHBL7C3NNDXGS5IIMQVQVUAB6MP4XEMMGVF2QWNPL226CA\"))", "E_TYPE: len in a constant is for a constant text, not for address"},
		{"[3]uint64{}", "const k = len([3]uint64{})", other},
		{"len", "const k = len(name, name)", "E_TYPE: len takes 1 arguments, got 2"},
		{"len", "const k = len()", "E_TYPE: len takes 1 arguments, got 0"},
		{"uint64]", "const k = len[uint64](name)", "E_TYPE: len takes no type arguments"},
		{"len(name)", "const k uint8 = len(name)", "E_TYPE: want uint8, got uint64, convert it with uint8(...)"},
		{"len(name) - 5", "const k = len(name) - 5", "E_TYPE: the constant does not fit uint64"},
		{"len(\"\")", "var xs [len(\"\")]byte; _ = xs", "E_ABI: an array holds 1 to 65535 elements"},
		{"max", "const k = max(len(name), 1)", other},
		{"len(name):", "switch n {\ncase 4:\ncase len(name):\n}", "E_TYPE: case is repeated"},
	}, func(body string) string {
		return head + "const count = 5\nconst name = \"abcd\"\n//tealgo:method\nfunc Run(n uint64, b bytes) {\n" + body + "\n}\n" + tail
	})
	// A declaration of the source keeps the name.
	want(t, "E_SYNTAX", "len(\"a\")", head+"func len(x bytes) uint64 { return 1 }\nconst k = len(\"a\")\n"+route+tail, 0)
	want(t, "E_CYCLE", "k = ", head+"const k = \"a\" + note\nconst note = k\n"+route+tail, 0)
}

// The type checker of Go measures random texts of quotes, constants and sums in
// random calculations. Its int is uint64 here, so each len is converted first.
func TestLengthsAsInGo(t *testing.T) {
	r := rand.New(rand.NewPCG(297, 1))
	pick := func(list ...string) string { return list[r.IntN(len(list))] }
	const consts = "const a = \"\"\nconst b = \"x\\x00\" + \"\\u20ac\"\nconst c = b + a + b\n"
	in := types.NewPackage("p", "p")
	for name, value := range map[string]string{"a": "", "b": "x\x00\u20ac", "c": "x\x00\u20acx\x00\u20ac"} {
		in.Scope().Insert(types.NewConst(token.NoPos, in, name, types.Typ[types.UntypedString], constant.MakeString(value)))
	}
	var text, number func(depth int) string
	text = func(depth int) string {
		if depth == 0 {
			return pick("a", "b", "c", `""`, `"abc"`, `"\xff"`, `"\u00e9t\u00e9"`, "`a\\n`")
		}
		return "(" + text(depth-1) + " + " + text(depth-1) + ")"
	}
	number = func(depth int) string {
		if depth == 0 {
			return pick("len("+text(r.IntN(3))+")", "len("+text(0)+")", strconv.Itoa(r.IntN(9)))
		}
		return "(" + number(depth-1) + pick(" + ", " - ", " * ", " / ", " % ", " | ", " &^ ") + number(depth-1) + ")"
	}
	taken, refused := 0, 0
	for range 700 {
		e := number(1 + r.IntN(2))
		if !strings.Contains(e, "len") {
			continue
		}
		value, no := types.Eval(token.NewFileSet(), in, token.NoPos, "uint64("+measured(e)+")")
		_, err := Build("p.go", []byte(head+consts+"const got = "+e+"\n"+route+tail))
		if (no == nil) != (err == nil) {
			t.Fatalf("%s\nin Go: %v, here: %v", e, no, err)
		}
		if no != nil {
			refused++
			continue
		}
		taken++
		if n := constant.ToInt(value.Value).ExactString(); taken%12 == 0 {
			same(t, e, head+consts+"const got uint64 = "+e+"\n//tealgo:method\nfunc Run() uint64 { return got }\n"+tail, head+"//tealgo:method\nfunc Run() uint64 { return "+n+" }\n"+tail)
		} else if _, err := Build("p.go", []byte(head+consts+"const got = "+e+"\nconst right = 1 / uint64(got / "+n+")\n"+route+tail)); n != "0" && err != nil {
			t.Fatalf("%s is not %s: %v", e, n, err)
		}
	}
	if t.Logf("%d taken, %d refused", taken, refused); min(taken, refused) < 100 {
		t.Error("too few of one kind")
	}
}

// measured writes uint64(len(x)) for each len(x).
func measured(e string) string {
	var out strings.Builder
	for i := 0; i < len(e); i++ {
		if !strings.HasPrefix(e[i:], "len(") {
			out.WriteByte(e[i])
			continue
		}
		depth, end, quote := 0, i+3, byte(0)
		for ; ; end++ {
			switch c := e[end]; {
			case quote != 0:
				if c == quote {
					quote = 0
				} else if c == '\\' && quote == '"' {
					end++
				}
			case c == '"' || c == '`':
				quote = c
			case c == '(':
				depth++
			case c == ')':
				depth--
			}
			if depth == 0 {
				break
			}
		}
		fmt.Fprintf(&out, "uint64(%s)", e[i:end+1])
		i = end
	}
	return out.String()
}

// The key, prefix or name of storage is a constant expression. All that looks at
// it sees the text.
func TestKeyPairs(t *testing.T) {
	const prefix = "const prefix = \"r:\"\nconst whole = prefix + \"w\"\n"
	same(t, "keys", maps2+prefix+`var a = Global[uint64](prefix + "a")
var b = Local[bytes](prefix + "b" + "c")
var c = GlobalMap[uint64, uint64]("m" + prefix)
var d = LocalMap[uint64, bool](("n" + prefix))
var e = Box[uint64](whole + FromHex("ff"))
var f = BoxMap[uint64, uint64](bytes(prefix) + "f")
var g = Global[address]((whole))
var h = Global[uint64](FromHex("0001"))
//tealgo:method
func Run(x uint64) { a = x; b = "v"; c[x] = 1; d[txn.Sender][x] = true; e = x; f[x] = 1; g = txn.Sender; h = 1 }
`+tail, maps2+`var a = Global[uint64]("r:a")
var b = Local[bytes]("r:bc")
var c = GlobalMap[uint64, uint64]("mr:")
var d = LocalMap[uint64, bool]("nr:")
var e = Box[uint64]("r:w\xff")
var f = BoxMap[uint64, uint64]("r:f")
var g = Global[address]("r:w")
var h = Global[uint64]("\x00\x01")
//tealgo:method
func Run(x uint64) { a = x; b = "v"; c[x] = 1; d[txn.Sender][x] = true; e = x; f[x] = 1; g = txn.Sender; h = 1 }
`+tail)
	short := mustBuild(t, maps2+prefix+"var a = Global[uint64](prefix + \"a\")\nvar f = BoxMap[uint64, uint64](prefix + \"f\")\n"+route+tail)
	long := mustBuild(t, maps2+prefix+"var a = Global[uint64](\"r:a\"        )\nvar f = BoxMap[uint64, uint64](\"r:f\"        )\n"+route+tail)
	if a, b := string(short.Files["contract.arc56.json"]), string(long.Files["contract.arc56.json"]); a != b || !strings.Contains(a, "cjph") {
		t.Errorf("%s\n%s", a, b)
	}
	if a, b := fmt.Sprint(parsed(t, short)["slots"]), fmt.Sprint(parsed(t, long)["slots"]); a != b {
		t.Errorf("%s\n%s", a, b)
	}
}

func TestRejectKeys(t *testing.T) {
	const what = "E_TYPE: the key must be a text in quotes or a constant expression of type bytes"
	for _, c := range []struct{ at, top, reason string }{
		{"prefix + \"b\"", "var a = Global[uint64](\"r:b\")\nvar b = Global[uint64](prefix + \"b\")", "E_SCHEMA: another global descriptor already has this key"},
		{"BoxMap[uint8", "var a = BoxMap[uint16, bool](prefix)\nvar b = BoxMap[uint8, bool](prefix + \"b\")", "E_SCHEMA: an entry of a and one of b can have the same name: choose prefixes so that neither begins with the other"},
		{"Box[bool]", "var a = BoxMap[uint8, bool](prefix)\nvar b = Box[bool](prefix + \"b\")", "E_SCHEMA: the key of one of a and b can be an entry of the other"},
		{"prefix + long", "const long = \"" + strings.Repeat("k", 63) + "\"\nvar b = Box[bool](prefix + long)", "E_SCHEMA: key exceeds 64 bytes"},
		{"note + \"b\"", "const note = string(\"n\")\nvar b = Box[bool](note + \"b\")", what},
		{"note)", "const note string = \"n\"\nvar b = Box[bool](note)", what},
		{"1 + 2", "var b = Box[bool](1 + 2)", what},
		{"5)", "var b = Box[bool](5)", what},
		{"len", "var b = Box[bool](len(prefix))", what},
		{"key()", "func key() bytes { return \"k\" }\nvar b = Box[bool](key())", what},
		{"Itob", "var b = Box[bool](Itob(1))", what},
		{"key()", "func key() bytes { return \"k\" }\nvar b = Box[bool](prefix + key())", "E_SYNTAX: a constant is a literal or an expression over other constants"},
		{"nope", "var b = Box[bool](prefix + nope)", "E_NAME: nope is not declared"},
		{"+", "var b = Box[bool](prefix + 5)", "E_TYPE: operator + on bytes and uint64 in a constant"},
		{"b = Box", "var a = Box[bool](\"a\")\nvar b = Box[bool](prefix + other)\nvar other = Box[bool](\"o\")", "E_TYPE: b needs a literal or a constant, not another name"},
	} {
		src := maps2 + "const prefix = \"r:\"\n" + c.top + route + tail
		at := strings.LastIndex(src, c.at)
		if _, err := Build("p.go", []byte(src)); err == nil || err.Error() != "p.go:"+lineOf(src, at)+": "+c.reason {
			t.Errorf("%s\n got %v\nwant %s: %s", c.top, err, lineOf(src, at), c.reason)
		}
	}
}

// A key that is cut into quotes, constants and conversions at random places is
// the same key.
func TestSplitKeys(t *testing.T) {
	r := rand.New(rand.NewPCG(297, 2))
	for n := range 60 {
		key := make([]byte, 1+r.IntN(20))
		for i := range key {
			key[i] = byte(r.IntN(256))
		}
		consts := ""
		var split func(part []byte) string
		split = func(part []byte) string {
			e := fmt.Sprintf("%q", part)
			if at := r.IntN(len(part) + 1); r.IntN(3) > 0 && len(part) > 1 {
				e = split(part[:at]) + " + " + split(part[at:])
			}
			switch r.IntN(6) {
			case 0:
				e = "(" + e + ")"
			case 1:
				e = "bytes(" + e + ")"
			case 2:
				name := fmt.Sprintf("part%d", strings.Count(consts, "\n"))
				consts, e = consts+"const "+name+" = "+e+"\n", name
			case 3:
				e = fmt.Sprintf("FromHex(\"%x\")", part)
			}
			return e
		}
		storage := []string{"Global[uint64]", "Local[uint64]", "GlobalMap[uint64, uint64]", "LocalMap[uint64, uint64]", "Box[uint64]", "BoxMap[uint64, uint64]"}[n%6]
		short := split(key)
		same(t, storage+" "+short, maps2+consts+"var kept = "+storage+"("+short+")\n"+keyUse(storage), maps2+"var kept = "+storage+"("+fmt.Sprintf("%q", key)+")\n"+keyUse(storage)+"\n")
	}
}

func keyUse(storage string) string {
	form := "kept"
	if strings.HasPrefix(storage, "Local") {
		form += "[txn.Sender]"
	}
	if strings.Contains(storage, "Map") {
		form += "[x]"
	}
	return "//tealgo:method\nfunc Run(x uint64) { " + form + " = x }\n" + tail
}
