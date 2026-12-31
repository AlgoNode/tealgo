package compiler

import (
	"encoding/binary"
	"fmt"
	"strings"
	"testing"
)

type equalLeg struct {
	N  uint16
	On bool
}

type equalRow struct {
	A    uint64
	S    string
	On   bool
	Up   bool
	L    [2]uint8
	Legs [2]equalLeg
	W    [16]byte
	Last bool
}

const equalTop = `
type Leg struct { N uint16; On bool }
type Row struct { A uint64; S string; On, Up bool; L [2]uint8; Legs [2]Leg; W uint128; Last bool }
func small(n uint64) uint8 { return Narrow[uint8](n % 2) }
func pick(i uint64) Row {
	r := Row{A: i % 2, S: "a", On: i/4%2 == 1, Up: i/8%2 == 1, L: [2]uint8{7, small(i / 16)}, Legs: [2]Leg{Leg{1, i/32%2 == 1}, Leg{Narrow[uint16](i / 64 % 2), true}}, W: uint128(5), Last: i/256%2 == 1}
	if i/2%2 == 1 { r.S += "b" }
	if i/128%2 == 1 { r.W++ }
	return r
}
`

// equalPick is pick with the types of Go.
func equalPick(i uint64) equalRow {
	r := equalRow{A: i % 2, S: "a", On: i/4%2 == 1, Up: i/8%2 == 1, L: [2]uint8{7, uint8(i / 16 % 2)}, Legs: [2]equalLeg{{1, i/32%2 == 1}, {uint16(i / 64 % 2), true}}, W: [16]byte{15: 5}, Last: i/256%2 == 1}
	if i/2%2 == 1 {
		r.S += "b"
	}
	if i/128%2 == 1 {
		r.W[15]++
	}
	return r
}

func bigEndian(n uint64) string { return string(binary.BigEndian.AppendUint64(nil, n)) }

// runs builds a method run(...) in every way and calls each program.
func runs(t *testing.T, top, parameters, body, signature string) func(args ...string) (logs [][]string, ok []bool) {
	t.Helper()
	var programs []*machine
	for _, o := range levels {
		a, err := BuildWith("p.go", []byte("//tealgo:app extra=3\npackage p\n"+top+"//tealgo:method\nfunc Run("+parameters+") {\n"+body+"\n}\n"+tail), o)
		if err != nil {
			t.Fatalf("AVM %d, plain %v: %v", o.AVM, o.Plain, err)
		}
		programs = append(programs, assembled(t, a))
	}
	return func(args ...string) (logs [][]string, ok []bool) {
		for _, m := range programs {
			l, fine := m.call(append([]string{selectorOf(signature)}, args...)...)
			logs, ok = append(logs, l), append(ok, fine)
		}
		return logs, ok
	}
}

// logged requires every program to log this, or to fail if want is nil.
func logged(t *testing.T, what string, want []string, logs [][]string, ok []bool) {
	t.Helper()
	for i := range logs {
		if ok[i] != (want != nil) || fmt.Sprintf("%x", logs[i]) != fmt.Sprintf("%x", want) {
			t.Fatalf("%s, %+v: logs %x (%v), want %x", what, levels[i], logs[i], ok[i], want)
		}
	}
}

func boolean(on bool) string {
	if on {
		return "\x80"
	}
	return "\x00"
}

// Records and arrays are equal if every field and element is, as in Go. The
// rows differ in up to nine places, each of them alone too.
func TestEqualAsInGo(t *testing.T) {
	call := runs(t, equalTop, "i, j uint64", `a, b := pick(i), pick(j)
Log(Encode(a == b))
Log(Encode(a != b))
Log(Encode(a.Legs == b.Legs))
Log(Encode(a.Legs[0] == b.Legs[0] && a.L != [2]uint8{7, 1}))
Log(Encode([2]Row{a, b} == [2]Row{b, a}))`, "run(uint64,uint64)void")
	check := func(i, j uint64) {
		a, b := equalPick(i), equalPick(j)
		var want []string
		for _, on := range []bool{a == b, a != b, a.Legs == b.Legs, a.Legs[0] == b.Legs[0] && a.L != [2]uint8{7, 1}, [2]equalRow{a, b} == [2]equalRow{b, a}} {
			want = append(want, boolean(on))
		}
		logs, ok := call(bigEndian(i), bigEndian(j))
		logged(t, fmt.Sprintf("rows %d and %d", i, j), want, logs, ok)
	}
	for i := uint64(0); i < 512; i += 37 {
		check(i, i)
		for bit := range 9 {
			check(i, i^1<<bit)
		}
		check(i, 511-i)
	}
}

// A text in quotes is a string where a string is expected, and a switch takes
// one, as in Go.
func TestTextAsInGo(t *testing.T) {
	const top = "const word = \"ab\"\nfunc twice(s string) (string, string) { return s + \"-\", \"-\" + s }\n"
	const body = `var t string = "abc"
u, v := twice("q")
t = "<" + t + s + ">"
Log(bytes(t + u + v))
Log(Encode(s == "ab" || "x" == s))
Log(Encode(s != word))
switch s {
case "a", "x":
	Log("1")
case word:
	Log("2")
case "":
	Log("3")
default:
	Log("4")
}
list := []string{"a", s}
list = append(list, word)
list[0] = "b"
for _, one := range list { Log(bytes(one)) }`
	model := func(s string) (out []string) {
		const word = "ab"
		var t string = "abc"
		twice := func(s string) (string, string) { return s + "-", "-" + s }
		u, v := twice("q")
		t = "<" + t + s + ">"
		out = append(out, t+u+v, boolean(s == "ab" || "x" == s), boolean(s != word))
		switch s {
		case "a", "x":
			out = append(out, "1")
		case word:
			out = append(out, "2")
		case "":
			out = append(out, "3")
		default:
			out = append(out, "4")
		}
		list := []string{"a", s}
		list = append(list, word)
		list[0] = "b"
		return append(out, list...)
	}
	call := runs(t, top, "s string", body, "run(string)void")
	for _, s := range []string{"", "a", "b", "x", "ab", "abc", "ba", "a\x00", "\x00\x02ab", "é"} {
		logs, ok := call(string(binary.BigEndian.AppendUint16(nil, uint16(len(s)))) + s)
		logged(t, fmt.Sprintf("%q", s), model(s), logs, ok)
	}
}

// A switch takes an integer of every width.
func TestSwitchOnWidths(t *testing.T) {
	for _, bits := range []int{8, 24, 56, 64, 72, 128, 512} {
		call := runs(t, "", fmt.Sprintf("x uint%d", bits), "switch x {\ncase 0, 7:\nLog(\"a\")\ncase 200 + 1:\nLog(\"b\")\ndefault:\nLog(\"c\")\n}", fmt.Sprintf("run(uint%d)void", bits))
		for _, x := range []int64{0, 1, 7, 200, 201, 255} {
			want := "c"
			switch x {
			case 0, 7:
				want = "a"
			case 200 + 1:
				want = "b"
			}
			logs, ok := call(string(num(x).FillBytes(make([]byte, bits/8))))
			logged(t, fmt.Sprintf("%d of %d bits", x, bits), []string{want}, logs, ok)
		}
	}
}

func TestRejectEqual(t *testing.T) {
	refusals(t, []struct{ at, body, reason string }{
		{"== xs", "on = xs == xs", "E_TYPE: operator == is not defined on []uint64, as in Go: compare the bytes, as in Encode(x) == Encode(y)"},
		{"!= [2]", "on = [2][]uint64{xs, xs} != [2][]uint64{xs, xs}", "E_TYPE: operator != is not defined on [2][]uint64, as in Go, because it contains []uint64: compare the bytes, as in Encode(x) != Encode(y)"},
		{"== p", "on = row == p", "E_TYPE: operator == on Row and Point"},
		{"< p", "on = p < p", "E_TYPE: operator < is not defined on Point"},
		{"text", "switch data { case text: x = 1 }", "E_TYPE: operator == on bytes and string, convert the string with bytes(...)"},
		{"5", "switch text { case 5: x = 1 }", "E_TYPE: want a string case, got uint64"},
		{"300", "switch u8 { case 300: x = 1 }", "E_TYPE: literal does not fit uint8"},
		{"\"a\": x = 2", "switch text { case \"a\": x = 1; case \"a\": x = 2 }", "E_TYPE: case is repeated"},
		{"text =", "a := \"abc\"\ntext = a\n", "E_TYPE: text is string, not bytes, convert it with string(...)"},
		{"< \"b\"", "on = text < \"b\"", "E_TYPE: operator < is not defined on string"},
	}, func(body string) string { return strings.Replace(hinted, "%s", body, 1) })
}
