package compiler

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler/front"
)

// static places statements in a contract with names of every kind.
func static(consts, body string) string {
	return head + "import \"example.com/m/shop\"\nimport \"tealgo/bin\"\n" + consts + `
type Shares uint64
type Flat struct { On bool; Off bool; Who address; Marks [9]bool; Rate ufixed64x6; Left Shares }
type Loose struct { Name string; N uint64 }
type Vault interface {
	Deposit(memo string, payment pay, amount uint64) uint64
	Price() (uint64, bool)
}
const sig bytes = "price()(uint64,bool)"
const long = "deadBEEF"
const who = "Y76M3MSY6DKBRHBL7C3NNDXGS5IIMQVQVUAB6MP4XEMMGVF2QWNPL226CA"
func size[T any](v T) uint64 { return SizeOf[T]() + SizeOf[[2]T]() }
func plain(n uint64) uint64 { return n }
func (s Shares) Half() Shares { return s / 2 }
//tealgo:method call NoOp name=hand_over
func HandOver(to address, coin asset, n Shares) (Shares, bool) { _ = AssetID(coin); return n, to == Zero() }
//tealgo:method call NoOp name=raw
func DoRaw(n Raw[uint64]) { _ = RawBytes(n) }
//tealgo:method
func Run(x uint64, data bytes, flat Flat, text string) {
` + body + "\n_ = bin.ExtractUint16(data, x) + shop.Price\n_ = flat\n_ = text\nLog(data + Itob(x))\n}\n" + tail
}

var staticShop = module("shop/a.go", lib+"shop\nconst Price = 5\ntype Item struct { A uint64; B uint32 }\ntype Till interface { Pay_in(n uint64) }\n"+
	"func FromHex(s bytes) bytes { return s + \"!\" }\nfunc Own() bytes { return FromHex(\"00\") + avm.FromHex(\"00\") }\n")

// The compiler evaluates these forms. The program is that of the result.
func TestStaticForms(t *testing.T) {
	for _, tc := range []struct{ consts, form, long string }{
		{"", "x += SizeOf[uint64]() + SizeOf[bool]() + SizeOf[address]() + SizeOf[uint24]()", "x += 8 + 1 + 32 + 3"},
		{"", "x += SizeOf[Flat]() + SizeOf[[3]Flat]() + SizeOf[Shares]() + SizeOf[shop.Item]()", "x += 51 + 153 + 8 + 12"},
		{"", "x += SizeOf[[8]bool]() + SizeOf[[9]bool]() + SizeOf[[4000]uint64]()", "x += 1 + 2 + 32000"},
		{"", "x += size(x) + size(flat) + size(true)", "x += (8 + 16) + (51 + 102) + (1 + 1)"},
		{"", "switch x {\ncase SizeOf[Flat]():\nx = 1\ndefault:\nx = 2\n}", "switch x {\ncase 51:\nx = 1\ndefault:\nx = 2\n}"},
		{"", "x = Narrow[uint64](uint8(SizeOf[Flat]()))", "x = Narrow[uint64](uint8(51))"},
		{"", "ScratchPut(SizeOf[uint16](), x)", "ScratchPut(2, x)"},
		{"const deposit = 2_500 + 400*(SizeOf[Flat]()+avm.SizeOf[uint64]())", "x += deposit", "x += 26100"},
		{"const (\n\ta uint64 = SizeOf[Flat]()\n\tb\n)", "x += a + b", "x += 51 + 51"},

		{"", "data += Selector(HandOver)", "data += Selector(\"hand_over(address,asset,uint64)(uint64,bool)\")"},
		{"", "data += Selector(DoRaw) + avm.Selector(Run)", "data += Selector(\"raw(uint64)void\") + Selector(\"run(uint64,byte[],(bool,bool,address,bool[9],ufixed64x6,uint64),string)void\")"},
		{"", "data += Selector(Vault.Deposit) + Selector((Vault.Price)) + Selector(sig)", "data += Selector(\"deposit(string,pay,uint64)uint64\") + Selector(\"price()(uint64,bool)\") + Selector(\"price()(uint64,bool)\")"},
		{"", "data += Selector(shop.Till.Pay_in)", "data += Selector(\"pay_in(uint64)void\")"},
		{"", "switch data {\ncase Selector(Vault.Price):\nx = 1\ncase Selector(DoRaw), FromHex(\"00\"):\nx = 2\n}", "switch data {\ncase Selector(\"price()(uint64,bool)\"):\nx = 1\ncase Selector(\"raw(uint64)void\"), \"\\x00\":\nx = 2\n}"},

		{"", "data += FromHex(\"00fF7a\") + FromHex(\"\") + FromHex(long)", "data += \"\\x00\\xff\\x7a\" + \"\" + \"\\xde\\xad\\xbe\\xef\""},
		{"", "data += FromBase32(\"MZXW6===\") + avm.FromBase32(\"MZXW6\") + FromBase32(\"\")", "data += \"foo\" + \"foo\" + \"\""},
		{"", "data += FromBase64(\"+/8=\") + FromBase64(\"+/8\") + FromBase64(\"Zm9v\")", "data += \"\\xfb\\xff\" + \"\\xfb\\xff\" + \"foo\""},
		{"const key bytes = FromHex(\"0102\")\nconst other = FromBase64(text64)\nconst text64 = \"Zm9v\"\nvar held = Global[uint64](key)", "data += key + other\nheld = x", "data += \"\\x01\\x02\" + \"foo\"\nheld = x"},

		{"", "data += AddressBytes(Address(\"Y76M3MSY6DKBRHBL7C3NNDXGS5IIMQVQVUAB6MP4XEMMGVF2QWNPL226CA\")) + AddressBytes(avm.Address(who))", "data += FromHex(\"c7fccdb258f0d4189c2bf8b6d68ee697508642b0ad001f31fcb918c354ba859a\") + FromHex(\"c7fccdb258f0d4189c2bf8b6d68ee697508642b0ad001f31fcb918c354ba859a\")"},
		{"const sink address = Address(who)\nconst same = Address(who)", "data += AddressBytes(sink) + AddressBytes(same)", "data += FromHex(\"c7fccdb258f0d4189c2bf8b6d68ee697508642b0ad001f31fcb918c354ba859a\") + FromHex(\"c7fccdb258f0d4189c2bf8b6d68ee697508642b0ad001f31fcb918c354ba859a\")"},

		// Numbers without a type are exact in every place, so ^0 is -1.
		{"", "x += ^0 % 9 + 8 + uint64(^0 % 9 + 8) + uint64(uint8(^7 & 0xff)) + ^(^5)", "x += 7 + 7 + 248 + 5"},
		{"", "switch x {\ncase ^0 % 9 + 8:\nx = 1\ndefault:\nx = 2\n}", "switch x {\ncase 7:\nx = 1\ndefault:\nx = 2\n}"},
		{"", "data += Itob(x >> (^0 % 9 + 8))", "data += Itob(x >> 7)"},
		{"const k = ^0 % 9 + 8", "const l = ^0 % 9 + 8\nx += k + l + SizeOf[[^0 % 9 + 8]uint64]()", "x += 7 + 7 + 56"},

		{"", "x += bin.ExtractUint32(data, 4) + bin.ExtractUint64(data, x+1)", "x += ExtractUint32(data, 4) + ExtractUint64(data, x+1)"},
	} {
		for _, options := range []Options{{AVM: 13}, {AVM: 14}, {AVM: 13, Plain: true}, {AVM: 14, Plain: true}} {
			options.Module = staticShop
			form, err := BuildWith("c.go", []byte(static(tc.consts, tc.form)), options)
			if err != nil {
				t.Errorf("%s: %v", tc.form, err)
				break
			}
			long, err := BuildWith("c.go", []byte(static(tc.consts, tc.long)), options)
			if err != nil {
				t.Fatal(tc.long, err)
			}
			// Without the optimizer a sum is still made by the program, and so is a call.
			if (!options.Plain || !strings.Contains(tc.long, "+") && !strings.Contains(tc.form, "size(")) && !bytes.Equal(form.Files["approval.bin"], long.Files["approval.bin"]) {
				t.Errorf("AVM %d, plain %t, not the bytes of the long form: %s", options.AVM, options.Plain, tc.form)
			}
		}
	}
}

// The word reads have one instruction. The same reads through Btoi keep two,
// so earlier programs stay as they are.
func TestWordReads(t *testing.T) {
	for _, v := range []int{13, 14} {
		for width, op := range map[string]string{"16": "extract_uint16", "32": "extract_uint32", "64": "extract_uint64"} {
			n := map[string]string{"16": "2", "32": "4", "64": "8"}[width]
			for body, one := range map[string]bool{"ExtractUint" + width + "(data, x)": true, "Btoi(Extract(data, x, " + n + "))": false} {
				a, err := BuildWith("c.go", []byte(head+"//tealgo:method\nfunc Run(data bytes, x uint64) uint64 { return "+body+" }\n"+tail), Options{AVM: v})
				if err != nil {
					t.Fatal(err)
				}
				teal := string(a.Files["approval.teal"])
				_, teal, _ = strings.Cut(teal, "ApplicationArgs 2\n") // after the length of data
				if strings.Contains(teal, op+"\n") != one || strings.Contains(teal, "extract3\n") == one {
					t.Errorf("AVM %d: %s gives\n%s", v, body, teal)
				}
			}
		}
	}
}

// A log is decoded like the result of a typed call.
func TestDecodeLog(t *testing.T) {
	for _, typ := range []string{"uint64", "bool", "string", "address", "[]uint64", "Pair"} {
		src := func(read string) string {
			return head + "type Pair struct { A string; B bool }\ntype Other interface { Get() " + typ + " }\n" +
				"//tealgo:method\nfunc Run(id uint64) " + typ + " {\n" + read + "\n}\n" + tail
		}
		for _, options := range []Options{{AVM: 13}, {AVM: 14}, {AVM: 13, Plain: true}, {AVM: 14, Plain: true}} {
			short, err := BuildWith("c.go", []byte(src("return Other{ApplicationID: id, Fee: 0}.Get()")), options)
			if err != nil {
				t.Fatal(err)
			}
			long, err := BuildWith("c.go", []byte(src("InnerBegin(appl)\nInnerSet(ApplicationID, id)\nInnerFee(0)\nInnerAppend(ApplicationArgs, Selector(Other.Get))\nInnerSubmit()\nreturn DecodeLog["+typ+"](InnerField(0, LastLog))")), options)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(short.Files["approval.bin"], long.Files["approval.bin"]) {
				t.Errorf("%+v %s\n%s\n%s", options, typ, short.Files["approval.teal"], long.Files["approval.teal"])
			}
			if !strings.Contains(string(long.Files["approval.map.json"]), "the log is no result of a method") {
				t.Error("the failure has no text")
			}
		}
	}
}

// Declarations of a source come first, as for append. Only a package has
// functions with a capital letter and no directive.
func TestStaticNames(t *testing.T) {
	const use = head + "import \"example.com/m/shop\"\n//tealgo:method\nfunc Run(x uint64) uint64 { return shop.Own(x) }\n" + tail
	src := lib + `shop
type SizeOf struct { A uint64 }
func FromHex(s bytes) bytes { return s + "!" }
func FromBase32(s uint64) uint64 { return s + 1 }
func DecodeLog[T any](v T) T { return v }
func ExtractUint64(s bytes) uint64 { return 7 }
func Selector(n uint64) uint64 { return n + 2 }
func Own(x uint64) uint64 {
	row := SizeOf{A: Selector(ExtractUint64(FromHex("zz")))}
	FromBase64 := x
	return DecodeLog(row.A) + FromBase32(FromBase64) + avm.SizeOf[SizeOf]() + Len(avm.Selector("a()void") + avm.FromHex("00"))
}
`
	if _, err := BuildWith("c.go", []byte(use), Options{Module: module("shop/a.go", src)}); err != nil {
		t.Fatal(err)
	}
	// In a constant too: a call of a function is no constant.
	own := func(form string) error {
		src := lib + "shop\nfunc FromHex(s bytes) bytes { return s }\nfunc SizeOf(n uint64) uint64 { return n }\nconst c = " + form + "\nfunc Own(x uint64) uint64 { _ = c; return x }\n"
		_, err := BuildWith("c.go", []byte(use), Options{Module: module("shop/a.go", src)})
		return err
	}
	for _, form := range []string{`FromHex("00")`, "SizeOf(1)"} {
		if err := own(form); err == nil || !strings.Contains(err.Error(), "a.go:") {
			t.Error(form, err)
		}
	}
	for _, form := range []string{`avm.FromHex("00")`, "avm.SizeOf[uint64]()"} {
		if err := own(form); err != nil {
			t.Error(form, err)
		}
	}
	// A package hides a name for itself alone.
	for _, options := range []Options{{}, {Plain: true}} {
		var programs [2][]byte
		for i, own := range []string{`FromHex("00") + avm.FromHex("00")`, `"00" + "!" + "\x00"`} {
			options.Module = module("shop/a.go", lib+"shop\nfunc FromHex(s bytes) bytes { return s + \"!\" }\nfunc Own() bytes { return "+own+" }\n")
			a, err := BuildWith("c.go", []byte(head+"import \"example.com/m/shop\"\n//tealgo:method\nfunc Run() { Log(shop.Own() + FromHex(\"01\")) }\n"+tail), options)
			if err != nil {
				t.Fatal(err)
			}
			programs[i] = a.Files["approval.bin"]
		}
		if !options.Plain && !bytes.Equal(programs[0], programs[1]) {
			t.Error("a package calls another FromHex")
		}
	}
}

func TestRejectStatic(t *testing.T) {
	for _, tc := range []struct{ id, at, body string }{
		{"E_TYPE", "string]", "x = SizeOf[string]()"},
		{"E_TYPE", "bytes]", "x = SizeOf[bytes]()"},
		{"E_TYPE", "Loose]", "x = SizeOf[Loose]()"},
		{"E_TYPE", "[]uint64]", "x = SizeOf[[]uint64]()"},
		{"E_TYPE", "[2]string]", "x = SizeOf[[2]string]()"},
		{"E_ABI", "biguint]", "x = SizeOf[biguint]()"},
		{"E_ABI", "70000]", "x = SizeOf[[70000]uint64]()"},
		{"E_NAME", "None]", "x = SizeOf[None]()"},
		{"E_TYPE", "SizeOf()", "x = SizeOf()"},
		{"E_TYPE", "x)", "x = SizeOf[uint64](x)"},
		{"E_TYPE", "size(text)", "x = size(text)"},
		{"E_TYPE", "data = ", "data = SizeOf[uint64]()"},

		{"E_TYPE", "plain)", "data = Selector(plain)"},
		{"E_TYPE", "size)", "data = Selector(size)"},
		{"E_NAME", "DoRaw :=", "DoRaw := text\ndata = Selector(DoRaw)"}, // so a method is never hidden
		{"E_TYPE", "Clear)", "data = Selector(Clear)"},
		{"E_TYPE", "Vault)", "data = Selector(Vault)"},
		{"E_NAME", "None)", "data = Selector(Vault.None)"},
		{"E_TYPE", "x)", "data = Selector(x)"},
		{"E_TYPE", "data)", "data = Selector(data)"},
		{"E_TYPE", "flat.Who)", "data = Selector(flat.Who)"},
		{"E_TYPE", "Shares.Half)", "data = Selector(Shares.Half)"},
		{"E_TYPE", "Run.X)", "data = Selector(Run.X)"},
		{"E_NAME", "nothing)", "data = Selector(nothing)"},
		{"E_ABI", "long)", "data = Selector(long)"},
		{"E_ABI", "\"run\")", "data = Selector(\"run\")"},
		{"E_TYPE", "Selector()", "data = Selector()"},

		{"E_TYPE", "\"0\")", "data = FromHex(\"0\")"},
		{"E_TYPE", "\"0x00\")", "data = FromHex(\"0x00\")"},
		{"E_TYPE", "\"0g\")", "data = FromHex(\"0g\")"},
		{"E_TYPE", "\"00 11\")", "data = FromHex(\"00 11\")"},
		{"E_TYPE", "sig)", "data = FromHex(sig)"},
		{"E_TYPE", "data)", "data = FromHex(data)"},
		{"E_TYPE", "data + ", "data = FromHex(data + data)"},
		{"E_TYPE", "5)", "data = FromHex(5)"},
		{"E_TYPE", "FromHex()", "data = FromHex()"},
		{"E_TYPE", "uint64](\"00\"", "data = FromHex[uint64](\"00\")"},
		{"E_TYPE", "\"mzxw6\")", "data = FromBase32(\"mzxw6\")"},
		{"E_TYPE", "\"MZXW6=\")", "data = FromBase32(\"MZXW6=\")"},
		{"E_TYPE", "\"MZXW7===\")", "data = FromBase32(\"MZXW7===\")"}, // bits after the last byte
		{"E_TYPE", "\"MZXW6=\\n==\")", "data = FromBase32(\"MZXW6=\\n==\")"},
		{"E_TYPE", "\"M\")", "data = FromBase32(\"M\")"},
		{"E_TYPE", "\"MZXW6189\")", "data = FromBase32(\"MZXW6189\")"},
		{"E_TYPE", "\"-_8=\")", "data = FromBase64(\"-_8=\")"},
		{"E_TYPE", "\"+/9=\")", "data = FromBase64(\"+/9=\")"},
		{"E_TYPE", "\"+/8==\")", "data = FromBase64(\"+/8==\")"},
		{"E_TYPE", "\"Zg=\")", "data = FromBase64(\"Zg=\")"},
		{"E_TYPE", "\"Zm9\\nv\")", "data = FromBase64(\"Zm9\\nv\")"},
		{"E_TYPE", "\"Z\")", "data = FromBase64(\"Z\")"},

		{"E_TYPE", "\"Y77", "_ = Address(\"Y77M3MSY6DKBRHBL7C3NNDXGS5IIMQVQVUAB6MP4XEMMGVF2QWNPL226CA\")"},
		{"E_TYPE", "\"76", "_ = Address(\"76M3MSY6DKBRHBL7C3NNDXGS5IIMQVQVUAB6MP4XEMMGVF2QWNPL226CA\")"},
		{"E_TYPE", "\"AY76", "_ = Address(\"AY76M3MSY6DKBRHBL7C3NNDXGS5IIMQVQVUAB6MP4XEMMGVF2QWNPL226CA\")"},
		{"E_TYPE", "\"y76", "_ = Address(\"y76m3msy6dkbrhbl7c3nndxgs5iimqvqvuab6mp4xemmgvf2qwnpl226ca\")"},
		{"E_TYPE", "\"Y76", "_ = Address(\"Y76M3MSY6DKBRHBL7C3NNDXGS5IIMQVQVUAB6MP4XEMMGVF2QWNPL226CB\")"}, // bits after the last byte
		{"E_TYPE", "\"\"", "_ = Address(\"\")"},
		{"E_TYPE", "data)", "_ = Address(data)"},
		{"E_TYPE", "Address()", "_ = Address()"},
		{"E_TYPE", "FromBase32", "_ = AsAddress(FromBase32(\"Y76M3MSY6DKBRHBL7C3NNDXGS5IIMQVQVUAB6MP4XEMMGVF2QWNPL226CA\"))"},
		{"E_TYPE", "\"\"", "_ = AsAddress(\"\")"},
		{"E_TYPE", "\"abc\" +", "_ = AsAddress(\"abc\" + \"d\")"},

		{"E_TYPE", "DecodeLog(", "x = DecodeLog(data)"},
		{"E_ABI", "biguint]", "_ = DecodeLog[biguint](data)"},
		{"E_TYPE", "x)", "x = DecodeLog[uint64](x)"},
		{"E_TYPE", "DecodeLog[uint64]()", "x = DecodeLog[uint64]()"},
		{"E_TYPE", "text, 1)", "x = ExtractUint16(text, 1)"},
		{"E_TYPE", "ExtractUint32(data)", "x = ExtractUint32(data)"},
	} {
		src := static("", tc.body)
		at := strings.Index(src, "Flat, text string) {\n") + 21
		if i := strings.Index(tc.body, tc.at); i < 0 {
			t.Fatal(tc.body, tc.at)
		} else {
			at += i
		}
		_, err := BuildWith("c.go", []byte(src), Options{Module: staticShop})
		list, _ := err.(front.Errors)
		if len(list) != 1 || list[0].ID != tc.id || list[0].Offset != at {
			t.Errorf("%s: got %v, want %s at %d", tc.body, err, tc.id, at)
		}
	}
	for _, c := range []struct{ id, at, text string }{
		{"E_TYPE", "string]", "const c = SizeOf[string]()"},
		{"E_TYPE", "SizeOf", "const c uint8 = SizeOf[uint64]()"},
		{"E_TYPE", "\"0\"", "const c = FromHex(\"0\")"},
		{"E_TYPE", "FromHex", "const c uint64 = FromHex(\"00\")"},
		{"E_CYCLE", "c = FromHex(c)", "const c = FromHex(c)"},
		{"E_NAME", "none", "const c = FromHex(none)"},
	} {
		want(t, c.id, c.at, head+c.text+"\n"+route+tail, 0)
	}
	// The value of a template stays out of the message.
	src := head + "const secret = Template[bytes](\"SECRET\")\n//tealgo:method\nfunc Run() { Log(FromHex(secret)) }\n" + tail
	if _, err := BuildWith("c.go", []byte(src), Options{Templates: map[string]string{"SECRET": "\"0a\""}}); err != nil {
		t.Error(err)
	}
	if _, err := BuildWith("c.go", []byte(src), Options{Templates: map[string]string{"SECRET": "\"hush\""}}); err == nil || strings.Contains(err.Error(), "hush") {
		t.Error(err)
	}
}

// The example of the language page builds, and its comment tells the size.
func TestStaticDocument(t *testing.T) {
	doc, err := os.ReadFile("../docs/TealGo.md")
	if err != nil {
		t.Fatal(err)
	}
	_, part, _ := strings.Cut(string(doc), "\n### Sizes, selectors and literals\n")
	_, part, _ = strings.Cut(part, "```go\n")
	part, _, found := strings.Cut(part, "```")
	const size, comment = "SizeOf[order]()", " // 40"
	if !found || !strings.Contains(part, size+comment) {
		t.Fatal(part)
	}
	a, b := mustBuild(t, head+part+tail), mustBuild(t, head+strings.Replace(part, size, "40", 1)+tail)
	if !bytes.Equal(a.Files["approval.bin"], b.Files["approval.bin"]) {
		t.Error("another size")
	}
}
