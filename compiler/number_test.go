package compiler

import (
	"bytes"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler/ir"
)

// inMethod places statements in a method with fixed-point parameters.
func inMethod(body string) string {
	return head + "type Row struct { Rate ufixed64x2 }\nconst rate ufixed64x2 = 1.25\n//tealgo:method\n" +
		"func Run(x ufixed64x2, y ufixed72x2, z ufixed64x3, n uint24, m uint64, data bytes) {\n" + body + "\n}\n" + tail
}

func TestNumberTypes(t *testing.T) {
	for _, tc := range []struct {
		name           string
		bits, decimals uint64
	}{
		{"byte", 8, 0}, {"uint8", 8, 0}, {"uint24", 24, 0}, {"uint512", 512, 0}, {"ufixed8x1", 8, 1}, {"ufixed512x160", 512, 160},
		{"uint", 0, 0}, {"uint0", 0, 0}, {"uint08", 0, 0}, {"uint7", 0, 0}, {"uint520", 0, 0}, {"uint65544", 0, 0}, {"uint+8", 0, 0}, {"uint8x1", 0, 0}, {"int8", 0, 0},
		{"ufixed", 0, 0}, {"ufixed64", 0, 0}, {"ufixed64x", 0, 0}, {"ufixed64x0", 0, 0}, {"ufixed64x02", 0, 0}, {"ufixed64x161", 0, 0}, {"ufixed63x2", 0, 0},
		{"ufixed520x2", 0, 0}, {"ufixed064x2", 0, 0}, {"ufixed64x2x2", 0, 0}, {"ufixedx2", 0, 0}, {"bytes", 0, 0}, {"record uint24", 0, 0},
	} {
		if bits, decimals := ir.Type(tc.name).Number(); bits != tc.bits || decimals != tc.decimals {
			t.Errorf("%s has %d bits and %d decimals", tc.name, bits, decimals)
		}
	}
}

func TestAcceptedNumbers(t *testing.T) {
	for _, body := range []string{
		"_ = x == y0", "_ = x < 1.25 && 1.2 <= x && (0.0) != x", "x = 184467440737095516.15", "x = 1_000.50", "x, m = 2.0, 1", "_ = Row{Rate: 007.5}",
		"_ = [2]ufixed64x2{0.01, x}", "m = Scaled(x) + 1", "x = FromScaled[ufixed64x2](125)", "x = FromScaled[ufixed64x2](m)",
		"y = FromScaled[ufixed72x2](Narrow[uint72](Big(Scaled(y)) + Big(m)))", "z = Decode[ufixed64x3](data)", "data = Encode(y)", "n = 0xffffff",
		"_ = Narrow[uint504](n)", "_ = Selector(\"f(uint24,ufixed64x2[],(uint504,ufixed512x160))ufixed8x1\")", "uint24 := n; n = uint24", "ufixed8x1 := x; x = ufixed8x1",
	} {
		if _, err := Build("ok.go", []byte(inMethod("y0 := rate\n_ = y0\n"+strings.ReplaceAll(body, ";", "\n")))); err != nil {
			t.Errorf("%v\n%s", err, body)
		}
	}
}

func TestRejectNumbers(t *testing.T) {
	for _, tc := range []struct{ id, at, body string }{
		{"E_TYPE", "1.255", "x = 1.255"}, {"E_TYPE", "1.250", "x = 1.250"}, {"E_TYPE", "184467440737095516.16", "x = 184467440737095516.16"},
		{"E_TYPE", "1.255 <", "_ = 1.255 < x"}, {"E_TYPE", "5)", "x = (5)"}, {"E_TYPE", "125", "_ = x == 125"}, {"E_TYPE", "125 ==", "_ = 125 == x"},
		{"E_TYPE", "1.5", "m = 1.5"}, {"E_TYPE", "1.5", "_ = m == 1.5"}, {"E_TYPE", "1.5 ==", "_ = 1.5 == m"}, {"E_TYPE", "1.5", "_ = 1.5"}, {"E_TYPE", "1.5 ==", "_ = 1.5 == 1.5"},
		{"E_TYPE", "1.5", "_ = 1 == 1.5"}, {"E_TYPE", "1.5", "_ = m + 1.5"}, {"E_TYPE", "1.5", "_ = ByteAt(data, 1.5)"},
		{"E_SYNTAX", "1.", "x = 1."}, {"E_SYNTAX", ".5", "x = .5"}, {"E_SYNTAX", "1e2", "x = 1e2"}, {"E_SYNTAX", "1.5e1", "x = 1.5e1"}, {"E_SYNTAX", "0x1.8p1", "x = 0x1.8p1"},
		{"E_SYNTAX", "-1.5", "x = -1.5"}, {"E_SYNTAX", "1.5i", "x = 1.5i"},
		{"E_TYPE", "+ x", "x = x + x"}, {"E_TYPE", "* 1.5", "x = x * 1.5"}, {"E_TYPE", "== y", "_ = x == y"}, {"E_TYPE", "== z", "_ = x == z"}, {"E_TYPE", "== m", "_ = x == m"},
		{"E_TYPE", "x)", "_ = Big(x)"}, {"E_TYPE", "x)", "_ = Legacy(x)"}, {"E_TYPE", "x)", "_ = Narrow[uint64](x)"}, {"E_TYPE", "ufixed64x2]", "x = Narrow[ufixed64x2](m)"},
		{"E_TYPE", "x)", "_ = BitLen(x)"}, {"E_TYPE", "x)", "_ = Itob(x)"}, {"E_TYPE", "m)", "_ = Scaled(m)"}, {"E_TYPE", "1.5)", "_ = Scaled(1.5)"},
		{"E_TYPE", "ufixed64x2]", "_ = Scaled[ufixed64x2](x)"}, {"E_TYPE", "FromScaled(m)", "x = FromScaled(m)"}, {"E_TYPE", "uint64]", "_ = FromScaled[uint64](m)"},
		{"E_TYPE", "n)", "x = FromScaled[ufixed64x2](n)"}, {"E_TYPE", "1.5)", "x = FromScaled[ufixed64x2](1.5)"}, {"E_TYPE", "FromScaled[ufixed64x2]()", "x = FromScaled[ufixed64x2]()"},
		{"E_TYPE", "z =", "z = FromScaled[ufixed64x2](m)"}, {"E_TYPE", "16777216", "n = 16777216"}, {"E_TYPE", "+ m", "n = n + m"}, {"E_TYPE", "1:\ndefault", "switch x {\ncase 1:\ndefault:\n}"},
		{"E_NAME", "uint25]", "_ = Narrow[uint25](m)"}, {"E_NAME", "uint520]", "_ = Decode[uint520](data)"}, {"E_NAME", "ufixed64x161]", "_ = Decode[ufixed64x161](data)"},
		{"E_NAME", "ufixed64x02]", "_ = Decode[ufixed64x02](data)"}, {"E_ABI", "\"f(uint25)void\"", "_ = Selector(\"f(uint25)void\")"},
		{"E_ABI", "\"f(ufixed64x02)void\"", "_ = Selector(\"f(ufixed64x02)void\")"}, {"E_ABI", "\"f(ufixed64)void\"", "_ = Selector(\"f(ufixed64)void\")"},
	} {
		want(t, tc.id, tc.at, inMethod(tc.body), strings.Index(inMethod("@"), "@"))
	}
	for _, tc := range []struct{ id, at, decl string }{
		{"E_TYPE", "1.255", "const c ufixed64x2 = 1.255\n"}, {"E_TYPE", "125", "const c ufixed64x2 = 125\n"}, {"E_TYPE", "1.5", "const c uint64 = 1.5\n"},
		{"E_TYPE", "ufixed64x2]", "var c = Global[ufixed64x2](\"c\")\n"}, {"E_TYPE", "uint24]", "var c = Local[uint24](\"c\")\n"},
		{"E_NAME", "uint24)", "func uint24() {}\nfunc f(x uint24) {}\n"}, {"E_NAME", "uint24 =", "const uint24 uint24 = 1\n"},
	} {
		want(t, tc.id, tc.at, head+tc.decl+route+tail, 0)
	}
}

// A declaration of the contract with the name of a number type keeps its meaning.
func TestNumberNames(t *testing.T) {
	own := `const uint40 uint64 = 7
type uint24 struct { A uint64; B bool }
type ufixed64x2 struct { Rows [2]uint24; Note string }
var uint48 = BoxMap[uint24, ufixed64x2]("b")
func scaled(x uint24) uint64 { return x.A + uint40 }
func fromScaled(uint56 uint64) uint24 { return uint24{A: uint56, B: true} }
//tealgo:method
func Run(x ufixed64x2) ufixed64x2 {
	y := Decode[ufixed64x2](Encode(x))
	y.Rows[1] = fromScaled(scaled(x.Rows[0]))
	uint48.Set(y.Rows[1], y)
	return uint48.Must(x.Rows[0])
}
`
	plain := strings.NewReplacer("uint24", "Pair", "ufixed64x2", "Rows2").Replace(own)
	{
		a, b := mustBuild(t, head+own+tail), mustBuild(t, head+plain+tail)
		if !bytes.Equal(a.Files["approval.bin"], b.Files["approval.bin"]) {
			t.Error("the name of a record changes the program")
		}
		if text := string(a.Files["contract.arc56.json"]); !strings.Contains(text, "((uint64,bool)[2],string)") {
			t.Error(text)
		}
	}
	// The name of an event is that of the record.
	a := mustBuild(t, head+"type uint24 struct { A uint40 }\n//tealgo:method\nfunc Run() { Emit(uint24{A: 1}) }\n"+tail)
	if text := string(a.Files["manifest.json"]); !strings.Contains(text, `"uint24(uint40)"`) {
		t.Error(text)
	}
}

// A decimal literal is its scaled integer, also as a template value.
func TestDecimalIsScaled(t *testing.T) {
	source := func(a, b, c string) string {
		return inMethod("Assert(x == " + a + ")\nAssert(y <= " + b + ")\nz = " + c + "\nLog(Encode(z))")
	}
	a := mustBuild(t, source("rate", "0.0", "12.3"))
	b := mustBuild(t, source("FromScaled[ufixed64x2](125)", "FromScaled[ufixed72x2](0)", "FromScaled[ufixed64x3](12_300)"))
	if !bytes.Equal(a.Files["approval.bin"], b.Files["approval.bin"]) {
		t.Errorf("%s\n%s", a.Files["approval.teal"], b.Files["approval.teal"])
	}
	templated := strings.Replace(source("rate", "0.0", "12.3"), "const rate ufixed64x2 = 1.25", "const rate = Template[ufixed64x2](\"RATE\")", 1)
	for _, tc := range []struct{ give, want string }{{"1.25", "1.25"}, {"0.0", "0.00"}, {"0.07", "0.07"}, {"1_0.5", "10.50"}} {
		c, err := BuildWith("p.go", []byte(templated), Options{Templates: map[string]string{"RATE": tc.give}})
		if err != nil {
			t.Fatal(err)
		}
		list := parsed(t, c)["templates"].([]any)
		if !reflect.DeepEqual(list[0], map[string]any{"name": "RATE", "type": "ufixed64x2", "value": tc.want}) {
			t.Error(list[0])
		}
		if tc.give == "1.25" && !bytes.Equal(a.Files["approval.bin"], c.Files["approval.bin"]) {
			t.Error("the template value gives another program")
		}
	}
	for _, bad := range []string{"125", "1.255", "", "-1.0", "1.25 ", "1e2", "true", "\"1.25\""} {
		if _, err := BuildWith("p.go", []byte(templated), Options{Templates: map[string]string{"RATE": bad}}); err == nil || !strings.Contains(err.Error(), "E_TYPE") && !strings.Contains(err.Error(), "E_SYNTAX") {
			t.Errorf("%q gives %v", bad, err)
		}
	}
}

// Every width has its own largest literal and no larger one, and is the width of
// the integer behind a fixed-point value.
func TestLiteralWidths(t *testing.T) {
	for bits := 8; bits <= 512; bits += 8 {
		body := func(digits string) string {
			return inMethod(fmt.Sprintf("_ = Narrow[uint%d](m) == 0x%s", bits, digits))
		}
		most := strings.Repeat("ff", bits/8)
		mustBuild(t, body(most))
		mustBuild(t, inMethod(fmt.Sprintf("_ = Scaled(Decode[ufixed%[1]dx1](data)) == Narrow[uint%[1]d](m)", bits)))
		want(t, "E_TYPE", "0x1", body("1"+strings.Repeat("00", bits/8)), 0)
	}
}
