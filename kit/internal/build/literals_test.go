package build

import (
	"cmp"
	"crypto/sha512"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"math/rand/v2"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"github.com/algorand/go-algorand-sdk/v2/abi"

	"github.com/AlgoNode/tealgo/algopy"
	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/tealtest"
)

// constant is a value of Algorand Python as the source writes it, and as the
// caller sends it. The second is made here and not by the compiler.
type constant struct {
	text string // of Python alone: 5, "1.5", b"ab"
	made string // with its class: arc4.UInt8(5)
	wire []byte
}

// subject is a type with some different values of it.
type subject struct {
	param, value string // the type of the argument, and how to get the value from x
	equal        bool   // == takes the constant of Python alone
	cases        bool   // and so does a case
	class        bool   // a case can also name the class
	all          []constant
}

func quote(kind string, data []byte) string {
	var out strings.Builder
	for _, b := range data {
		fmt.Fprintf(&out, `\x%02x`, b)
	}
	return kind + `"` + out.String() + `"`
}

// subjects draws types of all families with random values, which begin with
// those at the ends of the range.
func subjects(r *rand.Rand) (out []subject) {
	noise := func(n int) []byte {
		b := make([]byte, n)
		for i := range b {
			b[i] = byte(r.Uint32())
		}
		return b
	}
	prefixed := func(b []byte) []byte { return append(binary.BigEndian.AppendUint16(nil, uint16(len(b))), b...) }
	numbers := func(bits int, param, value, class string, more bool) {
		s := subject{param: param, value: value, equal: true, cases: true, class: more}
		size := bits / 8
		top := new(big.Int).Lsh(big.NewInt(1), uint(bits))
		few := []*big.Int{new(big.Int), big.NewInt(1), new(big.Int).Sub(top, big.NewInt(1)), big.NewInt(int64(2 + r.IntN(200))),
			new(big.Int).SetBytes(noise(size)), new(big.Int).SetBytes(noise(1 + r.IntN(size)))}
		r.Shuffle(len(few), func(i, j int) { few[i], few[j] = few[j], few[i] })
		for _, n := range few {
			text := n.String()
			if r.IntN(3) == 0 {
				text = "0x" + n.Text(16)
			}
			s.all = append(s.all, constant{text, class + "(" + text + ")", n.FillBytes(make([]byte, size))})
		}
		out = append(out, s)
	}
	for _, bits := range []int{8, 16, 32, 64, 8 * (1 + r.IntN(8)), 128, 256, 512, 8 * (9 + r.IntN(56))} {
		class := map[bool]string{true: "arc4.UIntN", false: "arc4.BigUIntN"}[bits <= 64] + "[Literal[" + strconv.Itoa(bits) + "]]"
		name := "N" + strconv.Itoa(bits)
		numbers(bits, class, "x", name, true)
	}
	numbers(8, "arc4.Byte", "x", "arc4.Byte", true)
	numbers(64, "UInt64", "x", "UInt64", true)
	numbers(512, "arc4.UInt512", "x.as_biguint() + 0", "BigUInt", true) // + 0, because a case looks at the bytes

	places := 1 + r.IntN(9)
	fixed := subject{param: fmt.Sprintf("arc4.UFixedNxM[Literal[32], Literal[%d]]", places), value: "x", cases: true}
	for _, n := range []uint32{uint32(1 + r.IntN(9)), 0, 1<<32 - 1, r.Uint32()} {
		digits := fmt.Sprintf("%0*d", places+1, n)
		text := `"` + digits[:len(digits)-places] + "." + digits[len(digits)-places:] + `"`
		fixed.all = append(fixed.all, constant{text, fixed.param + "(" + text + ")", binary.BigEndian.AppendUint32(nil, n)})
	}
	out = append(out, fixed, subject{param: "arc4.Bool", value: "x", equal: true, cases: true, class: true,
		all: []constant{{"True", "arc4.Bool(True)", []byte{0x80}}, {"False", "arc4.Bool(False)", []byte{0}}}})

	texts := []string{"", "a", "ab", "\u00e9\u20ac", strings.Repeat("x", 100)}
	r.Shuffle(len(texts), func(i, j int) { texts[i], texts[j] = texts[j], texts[i] })
	for _, name := range []string{"arc4.String", "String"} {
		s := subject{param: name, value: "x", equal: true, cases: true, class: true}
		for _, t := range texts {
			s.all = append(s.all, constant{strconv.Quote(t), name + "(" + strconv.Quote(t) + ")", prefixed([]byte(t))})
		}
		out = append(out, s)
	}
	for _, name := range []string{"Bytes", "arc4.DynamicBytes"} {
		s := subject{param: name, value: "x", equal: name == "Bytes", cases: true, class: true}
		for _, b := range [][]byte{noise(1), nil, noise(2), noise(8), noise(60)} {
			s.all = append(s.all, constant{quote("b", b), name + "(" + quote("b", b) + ")", prefixed(b)})
		}
		out = append(out, s)
	}
	size := 1 + r.IntN(40)
	bytes := subject{param: fmt.Sprintf("FixedBytes[Literal[%d]]", size), value: "x", equal: true, cases: true}
	for _, b := range [][]byte{noise(size), append(make([]byte, size-1), 1), make([]byte, size)} {
		bytes.all = append(bytes.all, constant{quote("b", b), bytes.param + "(" + quote("b", b) + ")", b})
	}
	out = append(out, bytes)
	for _, name := range []string{"arc4.Address", "Account"} {
		s := subject{param: name, value: "x", equal: true, cases: true, class: true}
		for _, b := range [][]byte{noise(32), make([]byte, 32), noise(32)} {
			sum := sha512.Sum512_256(b)
			text := `"` + base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(append(b[:32:32], sum[28:]...)) + `"`
			s.all = append(s.all, constant{text, name + "(" + text + ")", b})
		}
		out = append(out, s)
	}
	record := subject{param: "S", value: "x", class: true}
	tuple := subject{param: "arc4.Tuple[arc4.UInt16, arc4.Bool]", value: "x"}
	array := subject{param: "arc4.StaticArray[arc4.UInt8, Literal[2]]", value: "x"}
	for _, n := range []byte{5, 0, 255, 6} {
		record.all = append(record.all, constant{"", fmt.Sprintf("S(arc4.UInt16(%d), arc4.UInt8(%d))", n, n), []byte{0, n, n}})
		tuple.all = append(tuple.all, constant{"", fmt.Sprintf("arc4.Tuple((arc4.UInt16(%d), arc4.Bool(True)))", n), []byte{0, n, 0x80}})
		array.all = append(array.all, constant{"", fmt.Sprintf("arc4.StaticArray(arc4.UInt8(%d), arc4.UInt8(7))", n), []byte{n, 7}})
	}
	out = append(out, record, tuple, array)
	for i := range out {
		switch p, _, _ := strings.Cut(out[i].param, "["); p {
		case "arc4.DynamicBytes", "arc4.Address", "S", "arc4.Tuple", "arc4.StaticArray":
			out[i].value = "x.copy()" // they can change
		}
	}
	return out
}

// asks writes a method that compares x with the first value in all ways that
// the source has, and with others in some. Each way has a bit. It returns the
// bits that each value must give.
func (s subject) asks(name string) (text string, want []uint64) {
	a, b := s.all[0], s.all[1]
	d := s.all[len(s.all)-1]
	var out strings.Builder
	fmt.Fprintf(&out, "    @arc4.abimethod\n    def %s(self, x: %s, want: UInt64) -> None:\n        v = %s\n        r = UInt64(0)\n", name, s.param, s.value)
	bit, want := uint64(1), make([]uint64, len(s.all))
	way := func(test string, too bool) {
		fmt.Fprintf(&out, "        %s\n            r |= %d\n", strings.ReplaceAll(test, "\n", "\n        "), bit)
		if want[0] |= bit; too {
			want[1] |= bit
		}
		bit *= 2
	}
	match := func(cases string) {
		fmt.Fprintf(&out, "        match v:\n%s", strings.ReplaceAll(cases, "BIT", fmt.Sprint(bit)))
		want[0] |= bit
		bit *= 2
	}
	way("if v == "+a.made+":", false)
	way("if not v != "+a.made+":", false)
	way("if v in ("+a.made+",):", false)
	way("if v in ("+a.made+", "+b.made+"):", true)
	way("if (v, want) == ("+a.made+", want):", false)
	if s.equal {
		way("if v == "+a.text+":", false)
		way("if "+a.text+" == v:", false)
		way("if v != "+a.text+":\n    pass\nelse:", false)
		way("if v in ("+b.text+", "+a.text+"):", true)
		way("if (want, v) == (want, "+a.text+"):", false)
		way("if v == K_"+name+":", false)
	}
	if s.text() && s.param != "arc4.Bool" {
		made := strings.TrimSuffix(a.made, a.text+")") + a.text + " if v == " + a.made + " else " + b.text + ")"
		way("if v == "+made+":", true)
	}
	if s.cases {
		match("            case " + a.text + ":\n                r |= BIT\n")
		match("            case " + b.text + ":\n                r |= 0\n            case " + a.text + ":\n                r |= BIT\n")
		if len(s.all) > 2 {
			want[len(want)-1] |= bit
			match("            case " + d.text + " | " + a.text + ":\n                r |= BIT\n            case _:\n                r |= 0\n")
		}
	}
	if s.class {
		match("            case " + b.made + ":\n                r |= 0\n            case " + a.made + ":\n                r |= BIT\n")
	}
	if s.class && s.cases {
		match("            case " + b.text + ":\n                r |= 0\n            case " + a.made + ":\n                r |= BIT\n")
	}
	out.WriteString("        assert r == want, \"the ways differ\"\n")
	return out.String(), want
}

func (s subject) text() bool { return s.all[0].text != "" }

// TestPythonLiterals compares values with the same constant through ==, !=, in,
// match and if, on a ledger. All must give the answer that the values have.
// LITERALS_SEED draws others.
func TestPythonLiterals(t *testing.T) {
	if _, err := exec.LookPath(cmp.Or(os.Getenv("TEALGO_ALGOD"), "algod")); err != nil {
		t.Skip("NOT RUN: there is no node, see docs/CLIENTS.md")
	}
	seed, _ := strconv.ParseUint(os.Getenv("LITERALS_SEED"), 10, 64)
	r := rand.New(rand.NewPCG(seed, 314))
	node := tealtest.Start(t)
	who := node.Account(t, 100_000_000)
	calls := 0
	for round := range 3 {
		all := subjects(r)
		for from := 0; from < len(all); from += 4 {
			some := all[from:min(from+4, len(all))]
			head := "from typing import Literal\nfrom algopy import *\nclass S(arc4.Struct):\n    a: arc4.UInt16\n    b: arc4.UInt8\n"
			for bits := 8; bits <= 512; bits += 8 {
				head += fmt.Sprintf("N%d = %s[Literal[%d]]\n", bits, map[bool]string{true: "arc4.UIntN", false: "arc4.BigUIntN"}[bits <= 64], bits)
			}
			body, wants := "class A(ARC4Contract):\n", [][]uint64{}
			for i, s := range some {
				name := fmt.Sprintf("m%d", i)
				text, want := s.asks(name)
				if s.equal {
					head += "K_" + name + " = " + s.all[0].text + "\n"
				}
				body, wants = body+text, append(wants, want)
			}
			options := []compiler.Options{{AVM: 14}, {AVM: 13}, {AVM: 14, Plain: true}}[round]
			built, err := algopy.Compile("a.py", []byte(head+body), options)
			if err != nil {
				t.Fatalf("%v\n%s", err, body)
			}
			c := &tealtest.Contract{Artifact: built[0].Artifact}
			var spec struct{ Methods []abi.Method }
			if err := json.Unmarshal(c.Files["contract.arc56.json"], &spec); err != nil {
				t.Fatal(err)
			}
			app, err := node.Create(c, who, "")
			if err != nil {
				t.Fatal(err)
			}
			for i, s := range some {
				for k, v := range s.all {
					want := wants[i][k]
					calls++
					if _, err := app.Try(who, 1, "", spec.Methods[i].GetSelector(), v.wire, binary.BigEndian.AppendUint64(nil, want)); err != nil {
						text, _ := s.asks("m")
						t.Errorf("round %d: %s of %s, sent as %s, must give %b: %v\n%s", round, cmp.Or(v.text, v.made), s.param, hex.EncodeToString(v.wire), want, err, text)
					}
				}
			}
		}
	}
	if calls < 300 {
		t.Error("only", calls, "calls")
	}
}
