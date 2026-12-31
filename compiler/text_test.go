package compiler

import (
	"fmt"
	"strings"
	"testing"
)

// Conversions between string and bytes, characters as numbers and literals in
// StringBytes.

func TestTextPairs(t *testing.T) {
	const top = "const note = \"paid\"\nconst again = note\nconst zero = '0'\nconst first uint8 = 'a'\nconst after = 'a' + 1\nfunc digit(c uint8) uint64 { return Narrow[uint64](c) }\n" +
		"func say(s string) { Log(StringBytes(s)) }\nfunc echo[T ~uint64 | ~uint8](n T) T { return n }\ntype Letter uint8\n"
	const title = "s := AsString(data)\n"
	for _, p := range [][2]string{
		{"say(string(data))", "say(AsString(data))"},
		{"say(string(data[1:3]) + string(\"!\"))", "say(AsString(data[1:3]) + AsString(\"!\"))"},
		{"say(string(note))", "say(AsString(note))"},
		{title + "say(string(s))", title + "say(s)"},
		{"Log(bytes(data))", "Log(data)"},
		{"Log(bytes(\"ALGO\"))", "Log(\"ALGO\")"},
		{title + "Log(bytes(s))", title + "Log(StringBytes(s))"},
		{title + "Log(bytes(s)[1:x])", title + "Log(StringBytes(s)[1:x])"},
		{title + "Log(bytes(s + string(data)))", title + "Log(StringBytes(s + AsString(data)))"},
		{"Log(StringBytes(\"ALGO\"))", "Log(\"ALGO\")"},
		{"Log(StringBytes(\"ALGO\") + data)", "Log(StringBytes(AsString(\"ALGO\")) + data)"},
		{"Log(StringBytes((note)) + avm.StringBytes(again))", "Log(note + note)"},

		{"x = '0'", "x = 48"},
		{"x += 'a' - '0'", "x += 97 - 48"},
		{"x = ByteAt(data, 0) - '0'", "x = ByteAt(data, 0) - 48"},
		{"small = '\\xff'", "small = 255"},
		{"small = 'é'", "small = 233"},
		{"x = '€'", "x = 8364"},
		{"x = '\\U0010ffff'", "x = 1114111"},
		{"x = '\\''\ny = '\\\\'\nsmall = '\\n'", "x = 39\ny = 92\nsmall = 10"},
		{"wide = 'z'", "wide = 122"},
		{"on = data[0] == 'A' || 'z' < data[1]", "on = data[0] == 65 || 122 < data[1]"},
		{"on = small >= '0' && small <= '9'", "on = small >= 48 && small <= 57"},
		{"x = digit('7') + digit(first) + after + zero", "x = digit(55) + digit(97) + 98 + 48"},
		{"small = uint8('a')\nx = uint64('b')", "small = 97\nx = 98"},
		{"small = uint8(echo(Letter('a')))\nx = echo('b')\n_ = echo(small)", "small = uint8(echo(Letter(97)))\nx = echo(98)\n_ = echo(small)"},
		{"small = first\nx = max('a', x)", "small = 97\nx = max(97, x)"},
		{"switch x {\ncase 'a', 'b':\ny = 1\ncase zero:\ny = 2\n}", "switch x {\ncase 97, 98:\ny = 1\ncase 48:\ny = 2\n}"},
		{"a := [3]uint8{'a', 'b', 'c'}\nx = Narrow[uint64](a[y])", "a := [3]uint8{97, 98, 99}\nx = Narrow[uint64](a[y])"},
		{"for i := '0'; i <  '5'; i++ { Log(Itob(i)) }", "for i := 48; i < 53; i++ { Log(Itob(i)) }"},
		{"for i := range '\\x05' { Log(Itob(i)) }", "for i := range 5 { Log(Itob(i)) }"},
	} {
		if strings.Contains(p[0], "Log") || strings.Contains(p[0], "say") {
			same(t, p[0], contest(top, p[0]), contest(top, p[1]))
			continue
		}
		const show = "\nLog(Itob(x + y) + Encode(small) + Encode(wide) + Encode(on))"
		same(t, p[0], contest(top, p[0]+show), contest(top, p[1]+show))
	}
	mustBuild(t, contest("func raw[T bytes | string](x T) bytes { return bytes(x) }\n", "Log(raw(data) + raw(string(data)))"))
	mustBuild(t, "//tealgo:lsig\npackage p\n//tealgo:sign pay allow=close,fee,group\nfunc Run(s string) bool {\nreturn txn.RekeyTo == Zero() && bytes(s)[0] == 'a'\n}\n")
}

// The value of a template inside of an embedded program can be a character.
func TestCharacterForTemplate(t *testing.T) {
	child := head + "const Letter = Template[uint64](\"LETTER\")\n//tealgo:method\nfunc Run() uint64 { return Letter }\n" + tail
	parent := func(value string) string {
		return head + "var child = Program(\"child.go\", Template(\"LETTER\", " + value + "))\n//tealgo:method\nfunc Run() bytes { return child.Approval() }\n" + tail
	}
	files := module("child.go", child)
	a, err := BuildWith("p.go", []byte(parent("'a'")), Options{Module: files})
	if err != nil {
		t.Fatal(err)
	}
	b, err := BuildWith("p.go", []byte(parent("97")), Options{Module: files})
	if err != nil {
		t.Fatal(err)
	}
	if string(a.Files["approval.bin"]) != string(b.Files["approval.bin"]) {
		t.Error("other bytes")
	}
}

func TestRejectText(t *testing.T) {
	const number = "string(x) of a %s would be the character with that number and not its digits"
	for _, tc := range []struct{ id, at, body, text string }{
		{"E_TYPE", "x))", "Log(bytes(string(x)))", fmt.Sprintf(number, "uint64")},
		{"E_TYPE", "5)", "_ = string(5)", fmt.Sprintf(number, "uint64")},
		{"E_TYPE", "'0')", "_ = string('0')", fmt.Sprintf(number, "uint64")},
		{"E_TYPE", "small)", "_ = string(small)", fmt.Sprintf(number, "uint8")},
		{"E_TYPE", "data[0])", "_ = string(data[0])", fmt.Sprintf(number, "byte")},
		{"E_TYPE", "wide)", "_ = string(wide)", fmt.Sprintf(number, "uint256")},
		{"E_TYPE", "Big(x))", "_ = string(Big(x))", fmt.Sprintf(number, "biguint")},
		{"E_TYPE", "who)", "_ = string(who)", "cannot convert address to string"},
		{"E_TYPE", "on)", "_ = string(on)", "cannot convert bool to string"},
		{"E_TYPE", "x)", "_ = bytes(x)", "cannot convert uint64 to bytes, write Encode(x)"},
		{"E_TYPE", "'a')", "_ = bytes('a')", "cannot convert uint64 to bytes, write Encode(x)"},
		{"E_TYPE", "who)", "_ = bytes(who)", "cannot convert address to bytes, write Encode(x)"},
		{"E_TYPE", "on)", "_ = bytes(on)", "cannot convert bool to bytes"},
		{"E_TYPE", "xs)", "xs := [2]uint8{1, 2}\n_ = bytes(xs)", "cannot convert [2]uint8 to bytes"},
		{"E_TYPE", "string(", "_ = string(data, data)", "string takes 1 arguments, got 2"},
		{"E_TYPE", "uint64]", "_ = bytes[uint64](data)", "takes no type arguments"},
		{"E_SYNTAX", "[]uint8", "_ = []uint8(data)", "write bytes(x) or []byte(x) for the bytes of a string"},
		{"E_TYPE", "data", "_ = []uint64(data)", "cannot convert bytes to []uint64, write Decode"},

		{"E_TYPE", "data)", "_ = StringBytes(data)", "want string, got bytes"},
		{"E_TYPE", "typed)", "_ = StringBytes(typed)", "want string, got bytes"},
		{"E_TYPE", "typed", "_ = StringBytes(typed + \"b\")", "want string, got bytes"},
		{"E_TYPE", "5)", "_ = StringBytes(5)", "want string, got uint64"},
		{"E_TYPE", "'a')", "_ = StringBytes('a')", "want string, got uint64"},

		{"E_TYPE", "'€'", "small = '€'", "literal does not fit uint8"},
		{"E_TYPE", "'\\u0100'", "small = '\\u0100'", "literal does not fit uint8"},
		{"E_TYPE", "'€'", "small = uint8('€')", "the constant does not fit uint8"},
		{"E_TYPE", "'€'", "small = small + '€'", "literal does not fit uint8"},
		{"E_TYPE", "+ 'a'", "data = data + 'a'", "operator + on bytes and uint64"},
		{"E_TYPE", "== 'a'", "on = data == 'a'", "operator == on bytes and uint64"},
		{"E_TYPE", "'a')", "Log('a')", "want bytes, got uint64"},
		{"E_TYPE", "'a')", "Assert(on, 'a')", "string literal or constant"},
		{"E_TYPE", "97", "switch x {\ncase 'a', 97:\n}", "case is repeated"},
		{"E_SYNTAX", "1i", "x = 1i", "only integer and string literals are supported"},
	} {
		src := contest("const typed bytes = \"t\"\n", tc.body)
		want(t, tc.id, tc.at, src, strings.Index(src, tc.body))
		says(t, src, tc.text)
		if _, err := Build("x.go", []byte(src)); err != nil && strings.Contains(err.Error(), "\n") {
			t.Errorf("one mistake, but\n%v", err)
		}
	}
	// Go refuses a character with several letters or none, before any of this.
	for _, body := range []string{"x = 'ab'", "x = ''", "x = '\\xfff'"} {
		want(t, "E_PARSE", "", contest("", body), 0)
	}
}
