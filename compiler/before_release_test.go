package compiler

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/front"
)

// Faults that an outside audit found before the first release.

// A token keeps its meaning whatever the source declares under its name.
func TestTokensOfSecondNames(t *testing.T) {
	for _, c := range []struct{ token, other, body string }{
		{"sha256", "keccak256", "Log(Hash(sha256, b))"},
		{"sha512_256", "sha3_256", "Log(Hash(sha512_256, b))"},
		{"sha512", "sha256", "Assert(VerifyRSA2048(sha512, b, b, b))"},
		{"Secp256r1", "Secp256k1", "Assert(VerifyECDSA(Secp256r1, b, b, b, b, b))"},
		{"BN254g1", "BLS12_381g1", "Log(CurveAdd(BN254g1, b, b))"},
		{"BN254g2", "BN254g1", "Assert(CurvePairingCheck(BN254g2, b, b))"},
		{"URLEncoding", "StdEncoding", "Log(Base64Decode(URLEncoding, b))"},
		{"BN254Mp110", "BLS12_381Mp111", "Log(MiMC(BN254Mp110, b))"},
		{"AssetManager", "AssetCreator", "v, _ := AssetParam(n, AssetManager); Log(Encode(v))"},
		{"AssetTotal", "AssetDecimals", "v, _ := AssetParam(n, AssetTotal); Log(Itob(v))"},
		{"AssetFrozen", "AssetBalance", "v, _ := Holding(a, n, AssetFrozen); Assert(v)"},
		{"AppGlobalNumUint", "AppLocalNumUint", "v, _ := AppParam(n, AppGlobalNumUint); Log(Itob(v))"},
		{"AcctTotalAssets", "AcctBalance", "v, _ := AccountParam(a, AcctTotalAssets); Log(Itob(v))"},
		{"BlkSeed", "BlkBranch", "Log(Block(n, BlkSeed))"},
		{"Fee", "Amount", "InnerBegin(pay); InnerFee(0); InnerSubmit(); Log(Itob(InnerField(0, Fee)))"},
		{"Receiver", "Sender", "InnerBegin(pay); InnerSet(Receiver, a); InnerFee(0); InnerSubmit()"},
		{"Accounts", "ApplicationArgs", "InnerBegin(appl); InnerAppend(Accounts, a); InnerFee(0); InnerSubmit()"},
		{"Logs", "ApplicationArgs", "InnerBegin(pay); InnerFee(0); InnerSubmit(); Log(InnerElement(0, Logs, 0))"},
	} {
		build := func(top string) string {
			a, err := Build("c.go", []byte(app+top+"//tealgo:method\nfunc Run(n uint64, a address, b bytes) { "+c.body+" }\n"+tail))
			if err != nil {
				t.Errorf("%s with %q: %v", c.body, top, err)
				return ""
			}
			return string(a.Files["approval.teal"])
		}
		want := build("")
		for _, top := range []string{
			"type " + c.token + " = uint64\n", "type " + c.token + " = [4]byte\n", "type " + c.token + " bytes\n",
			"type " + c.other + " bytes\ntype " + c.token + " = " + c.other + "\n", "const " + c.token + " uint64 = 1\n",
			"type " + c.token + " = Kept\ntype Kept interface { Run(uint64) }\n",
		} {
			if got := build(top); got != want {
				t.Errorf("%s with %q is another program\n%s", c.body, top, got)
			}
		}
		// The name still is the type where a type stands.
		if strings.HasPrefix(c.token, "Fee") {
			build("type " + c.token + " = uint64\nvar kept = BoxMap[Fee, Fee](\"k\")\nfunc same(x Fee) Fee { return Fee(x) + Narrow[Fee](kept[x]) }\n")
		}
	}
	// A name of a package is no token either, whatever it stands for.
	const library = "//tealgo:package\npackage keys\ntype Amount uint64\ntype Fee = Amount\ntype Shop interface { Run(uint64) }\ntype Store = Shop\n"
	for body, want := range map[string]string{
		"InnerBegin(pay); InnerFee(0); InnerSubmit(); Log(Itob(InnerField(0, keys.Fee)))": "E_TYPE: keys.Fee is not a field of this operation",
		"_ = keys.Fee(1); Log(keys.Fee)":                  "keys.Fee is not a value: it is a type",
		"_ = keys.Fee(1); Log(InterfaceID(keys.Store))":   "",
		"_ = keys.Fee(1); Log(InterfaceID((keys.Store)))": "",
	} {
		_, err := BuildWith("c.go", []byte(strings.Replace(app, "package c\n", "package c\nimport \"example.com/m/keys\"\n", 1)+"//tealgo:method\nfunc Run() { "+body+" }\n"+tail), Options{Module: module("keys/keys.go", library)})
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: %v", body, err)
		}
	}
}

// Two maps of one scope never have an entry with the same name, not even one
// that somebody chooses for it.
func TestMapsThatMeet(t *testing.T) {
	const top = "//tealgo:app global=9,9 local=4,4\npackage p\ntype Pair struct { A, B address }\ntype Text string\ntype Note struct { N uint64; S string }\n"
	for _, scope := range []string{"BoxMap", "GlobalMap", "LocalMap"} {
		for _, c := range []struct {
			one, two string // key type and prefix
			meet     bool
		}{
			{`uint16|a`, `uint8|ab`, true}, // the case of the audit
			{`uint8|ab`, `uint16|a`, true},
			{`uint8|a`, `uint8|ab`, false},
			{`uint32|a`, `uint8|ab`, false},
			{`uint16|a`, `uint8|b`, false},
			{`bool|x`, `[2]bool|x1`, false},
			{`[2]byte|x`, `[8]bool|x1`, true},
			{`address|p:`, `[2]uint16|p`, false},
			{`address|p`, `[31]byte|p:`, true},
			{`[60]byte|abc`, `[63]byte|`, true}, // names of 63 bytes
			{`[64]byte|`, `[61]byte|abc`, true},
			{`[64]byte|`, `[60]byte|abc`, false},
			// A text has its count in front.
			{`bytes|a`, `bytes|ab`, false},
			{`Text|a`, `string|a\x00`, false},
			{`string|a`, `bytes|a\x00\x05`, true},  // 5 bytes are 00 03 and three more
			{`string|a`, `bytes|a\x00\x01`, false}, // no room for the count
			{`string|a`, `bytes|a\x00\x3e`, false}, // more than 64 bytes
			{`bytes|p`, `uint64|p\x00\x08`, true},
			{`bytes|p`, `uint64|p\x00\x07`, false},
			{`bytes|p`, `uint64|p\x00`, true}, // the first byte of the key is the count
			{`bytes|p`, `uint64|p\x01`, false},
			{`bytes|p`, `uint64|px`, false},
			{`bytes|v`, `[64]byte|`, true}, // an allowance and a voucher
			{`bytes|`, `uint64|a:`, false},
			{`bytes|`, `uint64|`, true}, // equal
			{`bytes|e:`, `uint64|`, true},
			{`bytes|entries:`, `uint64|`, false},
			// Of other texts only the shortest length counts.
			{`[]uint64|`, `uint8|a`, true},
			{`[]uint64|a`, `uint8|a:`, true},
			{`Note|a`, `uint64|ab`, false},
			{`Note|a`, `[11]byte|ab`, true},
			{`[]uint8|a`, `[]string|b`, false},
		} {
			decl := func(name, form string) string {
				key, prefix, _ := strings.Cut(form, "|")
				return "var " + name + " = " + scope + "[" + key + ", bool](\"" + prefix + "\")\n"
			}
			if strings.HasPrefix(c.one, "[6") && scope != "BoxMap" && !c.meet {
				continue
			}
			a, err := Build("c.go", []byte(top+decl("a", c.one)+decl("b", c.two)+route+tail))
			switch {
			case c.meet && (err == nil || !strings.Contains(err.Error(), "E_SCHEMA")):
				t.Errorf("%s %s and %s: %v", scope, c.one, c.two, err)
			case !c.meet && err != nil:
				t.Errorf("%s %s and %s: %v", scope, c.one, c.two, err)
			case !c.meet && strings.Contains(string(a.Files["manifest.json"]), "overlapping"):
				t.Errorf("%s %s and %s are listed", scope, c.one, c.two)
			}
		}
	}
	// Different scopes have nothing in common.
	mustBuild(t, top+"var a = BoxMap[uint16, bool](\"a\")\nvar b = GlobalMap[uint8, bool](\"ab\")\nvar c = LocalMap[uint8, bool](\"ab\")\n"+route+tail)
	// A map next to the names of 64 bytes in a package.
	const library = "//tealgo:package\npackage keys\ntype Pair struct { A, B address }\nvar kept = BoxMap[Pair, uint64](\"\")\nfunc Keep(a address) { kept[Pair{A: a, B: a}] = 1 }\n"
	for decl, refused := range map[string]bool{"BoxMap[[61]byte, bool](\"abc\")": true, "BoxMap[bytes, bool](\"v\")": true, "BoxMap[address, bool](\"v\")": false} {
		_, err := BuildWith("c.go", []byte("//tealgo:app\npackage p\nimport \"example.com/m/keys\"\nvar mine = "+decl+"\n//tealgo:method\nfunc Run() { keys.Keep(txn.Sender) }\n"+tail), Options{Module: module("keys/keys.go", library)})
		if refused != (err != nil && strings.Contains(err.Error(), "c.go:4:12: E_SCHEMA: an entry of keys.kept and one of mine can have the same name")) || !refused && err != nil {
			t.Errorf("%s: %v", decl, err)
		}
	}
}

// Nobody signs the arguments of a signature. Whoever has the program chooses
// them, so a test against one of them is no check of a field.
func TestArgumentsAreNoChecks(t *testing.T) {
	const helpers = `
func below(n, high uint64) bool { return n < high }
func most(a, b uint64) uint64 { return min(a, b) }
func is(a, b address) bool { return a == b }
func five(n uint64) { Assert(n == 5) }
func pick(on bool, a, b uint64) uint64 {
	if on {
		return a
	}
	return b
}
func known(key bytes) bytes {
	Assert(Hash(sha256, key) == OWNER)
	return key
}
func climb(leaf, path bytes, left uint64) bytes {
	for i := 0; i < len(path) / 32; i++ {
		if left >> i & 1 == 1 {
			leaf = Hash(sha256, Extract(path, 32 * i, 32) + leaf)
		} else {
			leaf = Hash(sha256, leaf + Extract(path, 32 * i, 32))
		}
	}
	return leaf
}
`
	program := func(mark, body string) string {
		return "//tealgo:lsig\npackage p\nconst KEY bytes = \"" + strings.Repeat("k", 32) + "\"\nconst OWNER bytes = \"" + strings.Repeat("o", 32) + "\"\nconst KEYS bytes = \"" + strings.Repeat("abcd", 32) + "\"\n" +
			"//tealgo:sign " + mark + "\nfunc Approve(n, m uint64, who address, sig, key, data bytes, on bool) bool {\n" + body + "\n}\n" + helpers
	}
	for _, c := range []struct{ mark, body, missing string }{
		// The cases of the audit.
		{"pay", "return txn.Fee <= n && txn.RekeyTo == who && txn.CloseRemainderTo == who", "txn.RekeyTo, txn.CloseRemainderTo, txn.Fee"},
		{"pay", "Assert(txn.RekeyTo == who)\nAssert(txn.CloseRemainderTo == who)\nAssert(txn.Fee <= n)\nreturn txn.Amount < 10", "txn.RekeyTo, txn.CloseRemainderTo, txn.Fee"},
		{"appl allow=rekey", "return min(txn.Fee, n) < 2000", "txn.Fee"},
		{"axfer allow=rekey,fee", "return txn.AssetCloseTo == who", "txn.AssetCloseTo"},
		{"appl allow=rekey,fee", "return Group(0).Amount > 1 && txn.GroupIndex == n", "txn.GroupIndex"},
		// The same by other ways.
		{"appl allow=fee", "return is(txn.RekeyTo, who)", "txn.RekeyTo"},
		{"appl allow=fee", "a := who\nreturn txn.RekeyTo == a", "txn.RekeyTo"},
		{"appl allow=fee", "return txn.RekeyTo == Zero() || txn.RekeyTo == who", "txn.RekeyTo"},
		{"appl allow=fee", "return AddressBytes(txn.RekeyTo) == Extract(data, 0, 32)", "txn.RekeyTo"},
		{"appl allow=fee", "return Hash(sha256, AddressBytes(txn.RekeyTo)) == data", "txn.RekeyTo"},
		{"appl allow=fee", "return Hash(sha256, AddressBytes(txn.RekeyTo)) == Hash(sha256, data)", "txn.RekeyTo"},
		{"appl allow=fee", "return AddressBytes(txn.RekeyTo) + data == key", "txn.RekeyTo"},
		{"appl allow=rekey", "return below(txn.Fee, n)", "txn.Fee"},
		{"appl allow=rekey", "return txn.Fee < n + 1000", "txn.Fee"},
		{"appl allow=rekey", "return !(txn.Fee > n)", "txn.Fee"},
		{"appl allow=rekey", "if txn.Fee > n {\n\tReject()\n}\nreturn true", "txn.Fee"},
		{"appl allow=rekey", "switch txn.Fee {\ncase n, m:\n\treturn true\n}\nreturn false", "txn.Fee"},
		{"appl allow=rekey", "ScratchPut(1, n)\nreturn txn.Fee < ScratchGet[uint64](1)", "txn.Fee"},
		{"appl allow=rekey", "return txn.Fee < most(n, m)", "txn.Fee"},
		{"appl allow=rekey", "return max(txn.Fee, n) == n", "txn.Fee"},
		{"appl allow=rekey", "return txn.Fee < pick(on, n, 1000)", "txn.Fee"},
		{"appl allow=rekey", "return txn.Fee * n == 0", "txn.Fee"},
		{"appl allow=rekey", "return txn.Fee & n == 0", "txn.Fee"},
		{"appl allow=rekey", "return txn.Fee < 2000 == on", "txn.Fee"},
		{"appl allow=rekey", "return txn.Fee < 2000 || on", "txn.Fee"},
		{"appl allow=rekey", "limit := 1\nfor i := range n {\n\tif i > 0 {\n\t\tlimit *= 2\n\t}\n}\nreturn txn.Fee < limit", "txn.Fee"},
		// An argument that a test does not fix.
		{"appl allow=rekey", "return n > 5 && txn.Fee < n", "txn.Fee"},
		{"appl allow=rekey", "return n < 5000 && txn.Fee < n", "txn.Fee"},
		{"appl allow=rekey", "return n % 2 == 1 && txn.Fee < n", "txn.Fee"},
		{"appl allow=rekey", "return n != 5 && txn.Fee < n", "txn.Fee"},
		{"appl allow=rekey", "return n == m && txn.Fee < n", "txn.Fee"},
		{"appl allow=rekey", "return n == txn.Fee && txn.Fee <= n", "txn.Fee"},
		{"appl allow=rekey", "return n == txn.Amount && txn.Fee <= n", "txn.Fee"},
		{"appl allow=rekey", "return (n == 5 || on) && txn.Fee < n", "txn.Fee"},
		{"appl allow=rekey", "return txn.Fee < n && m == 5", "txn.Fee"},
		{"appl allow=rekey", "return Extract(data, 0, 8) == \"12345678\" && txn.Fee < Btoi(Extract(data, 8, 8))", "txn.Fee"},
		{"appl allow=rekey", "return len(data) == 8 && txn.Fee < Btoi(data)", "txn.Fee"},
		{"appl allow=rekey", "return txn.Fee < Btoi(Extract(KEYS, n, 8))", "txn.Fee"}, // any eight bytes of it
		// Signatures that anybody can make, or that say nothing about the field.
		{"appl allow=rekey", "return VerifyEd25519(Itob(txn.Fee), sig, key)", "txn.Fee"},
		{"appl allow=rekey", "return VerifyEd25519(txn.TxID, sig, key)", "txn.Fee"},
		{"appl allow=rekey", "return VerifyEd25519(data, sig, KEY)", "txn.Fee"},
		{"appl allow=rekey", "return VerifyEd25519(data, sig, key) && txn.Fee < Btoi(data)", "txn.Fee"},
		{"appl allow=rekey", "return VerifyEd25519(Itob(txn.Fee & n), sig, KEY)", "txn.Fee"},
		{"appl allow=rekey", "return VerifyEd25519(Extract(Itob(txn.Fee) + data, n, 8), sig, KEY)", "txn.Fee"},
		{"appl allow=rekey", "return txn.TxID == data", "txn.Fee"},
		{"appl allow=rekey", "x, y := RecoverECDSA(Secp256k1, txn.TxID, n, sig, data)\nreturn x == key && len(y) == 32", "txn.Fee"},
		{"appl allow=rekey", "return climb(Itob(txn.Fee), data, n) == key", "txn.Fee"},
		{"appl allow=rekey", "return VerifyRSA2048(sha256, txn.TxID, sig, key)", "txn.Fee"},
		// Sound, but only by a longer argument than the compiler makes, or with a hole:
		// in a tree of any depth a node can pass for a leaf.
		{"appl allow=rekey", "return txn.Fee < Btoi(Extract(KEYS, 8*n, 8))", "txn.Fee"},
		{"any", "return VerifyEd25519(txn.TxID, sig, Extract(KEYS, 32 * n, 32))", "txn.RekeyTo, txn.CloseRemainderTo, txn.AssetCloseTo, txn.Fee"},
		{"any", "out, ok := VerifyVRF(VrfAlgorand, txn.TxID, sig, KEY)\nreturn ok && len(out) == 64", "txn.RekeyTo, txn.CloseRemainderTo, txn.AssetCloseTo, txn.Fee"},
		{"appl allow=rekey", "out, ok := VerifyVRF(VrfAlgorand, data, sig, KEY)\nreturn ok && txn.Fee < Btoi(Extract(data, 0, 8)) && len(out) == 64", "txn.Fee"},
		{"appl allow=rekey", "return Btoi(Encode(VerifyEd25519(Itob(txn.Fee), sig, KEY))) + Btoi(Encode(VerifyEd25519(Itob(txn.Fee), data, OWNER))) > 200", "txn.Fee"},
		{"appl allow=rekey", "return climb(Itob(txn.Fee), data, n) == OWNER", "txn.Fee"},
		{"appl allow=rekey", "return climb(Hash(sha256, Itob(txn.Fee)), data, n) == OWNER", "txn.Fee"},

		// Fields that the program checks, whatever the arguments are.
		{"appl allow=rekey", "return txn.Fee < 2000 && txn.Fee < n", ""},
		{"appl allow=rekey", "return txn.Fee < pick(on, 2000, 1000)", ""},
		{"appl allow=rekey", "limit := 1000\nif n > 7 {\n\tlimit = 2000\n}\nreturn txn.Fee < limit", ""},
		{"appl allow=rekey", "return txn.Fee < 2000 && on", ""},
		{"appl allow=rekey", "return on && txn.Fee < 2000 && VerifyEd25519(data, sig, key)", ""},
		// Arguments that are fixed on the path.
		{"appl allow=rekey", "return n == 5 && txn.Fee < n", ""},
		{"appl allow=rekey", "return n == 5 && txn.Fee < n * 1000", ""},
		{"appl allow=rekey", "five(n)\nreturn txn.Fee < n", ""},
		{"appl allow=rekey", "if n != 5 {\n\tReject()\n}\nreturn txn.Fee < n", ""},
		{"appl allow=rekey", "switch n {\ncase 5, 6:\n\treturn txn.Fee < n\n}\nreturn false", ""},
		{"appl allow=fee", "return Hash(sha256, AddressBytes(who)) == OWNER && txn.RekeyTo == who", ""},
		{"appl allow=fee", "return Hash(sha256, data + AddressBytes(who)) == OWNER && txn.RekeyTo == who", "txn.RekeyTo"},
		{"appl allow=rekey", "return Extract(data, 0, 8) == \"12345678\" && txn.Fee < Btoi(Extract(data, 0, 8))", ""},
		{"appl allow=rekey", "return Hash(sha256, data) == OWNER && txn.Fee < Btoi(Extract(data, 5, 8))", ""},
		// A key signs the whole transaction or nothing that counts.
		{"appl allow=rekey", "return VerifyEd25519(data, sig, KEY) && txn.Fee < Btoi(data)", "txn.Fee"},
		{"appl allow=rekey", "return VerifyEd25519(Hash(sha256, data), sig, KEY) && txn.Fee < Btoi(Extract(data, 5, 8))", "txn.Fee"},
		{"appl", "return VerifyEd25519(Itob(txn.Fee) + AddressBytes(txn.RekeyTo), sig, KEY)", "txn.RekeyTo, txn.Fee"},
		{"appl", "return VerifyEd25519(\"pay\" + data + Itob(txn.Fee) + AddressBytes(txn.RekeyTo), sig, KEY)", "txn.RekeyTo, txn.Fee"},
		{"any", "return VerifyEd25519(txn.TxID, sig, KEY)", ""},
		{"any", "return VerifyEd25519(txn.TxID, sig, known(key))", ""},
		{"any", "return VerifyEd25519(txn.TxID, sig, AddressBytes(txn.Sender))", ""},
		{"any", "return VerifyFalcon(FalconDet512, txn.TxID, sig, known(key))", ""},
		{"any", "return VerifyMLDSA(MLDSA65, txn.TxID, sig, known(key), \"\")", ""},
		{"any", "return VerifyRSA2048(sha256, txn.TxID, sig, known(key))", ""},
		{"any", "x, y := RecoverECDSA(Secp256k1, txn.TxID, n, sig, data)\nreturn Extract(Hash(keccak256, x + y), 12, 20) == \"12345678901234567890\"", "txn.RekeyTo, txn.CloseRemainderTo, txn.AssetCloseTo, txn.Fee"},
		{"any", "x, y := RecoverECDSA(Secp256k1, txn.TxID, n, sig, data)\nreturn x == KEY && y == KEY", ""},
		{"any", "return VerifyECDSA(Secp256r1, txn.TxID, sig, data, KEY, OWNER)", ""},
		{"appl allow=rekey", "votes := 0\nif VerifyEd25519(Itob(txn.Fee), sig, KEY) {\n\tvotes++\n}\nif VerifyEd25519(Itob(txn.Fee), data, OWNER) {\n\tvotes++\n}\nreturn votes >= 2", "txn.Fee"},
		{"appl allow=rekey", "votes := 0\nif VerifyEd25519(txn.TxID, sig, KEY) {\n\tvotes++\n}\nif VerifyEd25519(txn.TxID, data, OWNER) {\n\tvotes++\n}\nreturn votes >= 2", ""},
	} {
		_, err := Build("p.go", []byte(program(c.mark, c.body)))
		if c.missing == "" && err != nil {
			t.Errorf("%s: %s\n%v", c.mark, c.body, err)
		}
		if want := "E_FLOW: this can accept without a check of " + c.missing + ";"; c.missing != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: %s\n%v instead of %s", c.mark, c.body, err, want)
		} else if c.missing != "" && strings.Contains(c.body, "txn.Fee < n &&") && !strings.Contains(err.Error(), "against an argument or another field") {
			t.Errorf("no reason: %v", err)
		}
	}
}

// As in Go, = stores a text or a list of any length in a box. Set is strict.
func TestAssignmentsOfAnotherLength(t *testing.T) {
	const top = `
type Note struct {
	N    uint64
	Text string
	Tags []uint16
}
var texts = BoxMap[uint64, string]("t")
var notes = BoxMap[uint64, Note]("n")
var note = Box[Note]("note")
var raw = Box[bytes]("raw")
var rows = BoxMap[uint64, [2]uint64]("r")
func next(n uint64) uint64 {
	Log(Itob(n))
	return n + 1
}
func after(s bytes) bytes {
	Log(s)
	return s
}
`
	long := strings.Repeat("x", 100)
	for _, c := range []struct {
		body string
		want []string // nil if the call fails
	}{
		{`texts[1] = "abc"
texts[1] = "abcd"
texts[1] = "a"
texts[1] = "b"
Log(bytes(texts[1]))`, []string{"b"}},
		{`note = Note{N: 1, Text: "abc"}
note = Note{N: 2, Text: string("` + long + `"), Tags: []uint16{1, 2, 3}}
Log(bytes(note.Text))
note = Note{}
Log(bytes(note.Text) + Itob(note.N) + Itob(len(note.Tags)))`, []string{long, strings.Repeat("\x00", 16)}},
		{`raw = "abc"
raw += "def"
raw += ""
Log(raw)`, []string{"abcdef"}},
		// The operands come first, and the key once. The new value can come from the old one.
		{`raw = "ab"
notes[next(6)] = Note{Text: string(after(raw + "!"))}
notes[next(6)] = Note{Text: string(after(bytes(notes[7].Text) + "?"))}
Log(bytes(notes[7].Text))`, []string{bigEndian(6), "ab!", bigEndian(6), "ab!?", "ab!?"}},
		{`texts[1], texts[2] = "one", "seven"
texts[1], texts[2] = texts[2], texts[1]
Log(bytes(texts[1]) + "," + bytes(texts[2]))`, []string{"seven,one"}},
		{`raw = "abc"
for i := range 3 {
	raw = raw + Itob(i)
}
Log(Itob(len(raw)))`, []string{bigEndian(27)}},
		{`rows[1] = [2]uint64{1, 2}
rows[1] = [2]uint64{3, 4}
Log(Itob(rows[1][1]))`, []string{bigEndian(4)}},
		// Set keeps the size.
		{`texts.Set(1, "abc")
texts.Set(1, "xyz")
Log(bytes(texts[1]))`, []string{"xyz"}},
		{`texts.Set(1, "abc")
texts.Set(1, "abcd")`, nil},
		{`note.Set(Note{Text: "abc"})
note.Set(Note{Text: "ab"})`, nil},
		// A failure behind the write undoes it, and a value that is too long for a name stays one.
		{`BoxPut("r" + Itob(1), "abc")
rows[1] = [2]uint64{3, 4}`, nil},
	} {
		logs, ok := runs(t, top, "", c.body, "run()void")()
		logged(t, c.body, c.want, logs, ok)
	}

	// A value of a fixed size is written by the program that Set makes, one of
	// another length by one more delete.
	made := func(top, body string) string {
		a, err := BuildWith("p.go", []byte("//tealgo:app\npackage p\n"+top+"//tealgo:method\nfunc Run(k uint64) {\n"+body+"\n}\n"+tail), Options{})
		if err != nil {
			t.Fatal(body, err)
		}
		return string(a.Files["approval.teal"])
	}
	const fixed, grows = "var m = BoxMap[uint64, [2]uint64](\"m\")\n", "var m = BoxMap[uint64, []uint64](\"m\")\n"
	code := func(text string) (ops []string) {
		for line := range strings.Lines(text) {
			line, _, _ = strings.Cut(line, "//")
			if line = strings.TrimSpace(line); line != "" {
				ops = append(ops, line)
			}
		}
		return ops
	}
	if a, b := code(made(fixed, "m[k] = [2]uint64{k, 1}")), code(made(fixed, "m.Set(k, [2]uint64{k, 1})")); !slices.Equal(a, b) {
		t.Errorf("another program for a fixed size:\n%s\n%s", a, b)
	}
	if a, b := made(grows, "m[k] = []uint64{k}"), made(grows, "m.Set(k, []uint64{k})"); strings.Count(a, "box_del") != 1 || strings.Contains(b, "box_del") {
		t.Errorf("deletes:\n%s\n%s", a, b)
	}

	// A readonly method reports it once, and the checks see no delete in it.
	head := "//tealgo:app\npackage p\nvar m = BoxMap[uint64, string](\"m\")\nvar s = Box[string](\"s\")\n"
	for _, body := range []string{"m[k] = v", "s = v"} {
		_, err := Build("p.go", []byte(head+"//tealgo:readonly\nfunc Run(k uint64, v string) {\n"+body+"\n}\n"+tail))
		if err == nil || strings.Count(err.Error(), "E_READONLY") != 1 {
			t.Errorf("%s in a readonly method: %v", body, err)
		}
	}
	findings := func(body string) (ids []string) {
		found, err := Vet("p.go", []byte(head+"//tealgo:method\nfunc Run(k uint64, v string) {\n"+body+"\n}\n"+tail), Options{})
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range found {
			ids = append(ids, f.ID)
		}
		return ids
	}
	for _, c := range [][2]string{{"m[k] = v", "m.Set(k, v)"}, {"s = v", "s.Set(v)"}} {
		if a, b := findings(c[0]), findings(c[1]); !slices.Equal(a, b) {
			t.Errorf("%s has the findings %s, and %s has %s", c[0], a, c[1], b)
		}
	}
}

// A storage constructor without its arguments is an error like any other.
func TestStorageWithoutArguments(t *testing.T) {
	for _, scope := range []string{"Global[uint64]", "Local[bytes]", "Box[uint64]", "GlobalMap[uint64, uint64]", "LocalMap[uint64, uint64]", "BoxMap[uint64, uint64]", "BoxMap[uint64]", "Global"} {
		for _, args := range []string{"", `"a", "b"`} {
			_, err := Build("p.go", []byte("//tealgo:app global=1,1 local=1,1\npackage p\nvar a = "+scope+"("+args+")\n//tealgo:method\nfunc Run() {}\n"+tail))
			if err == nil || !strings.Contains(err.Error(), "p.go:3:9: E_TYPE: ") {
				t.Errorf("%s(%s): %v", scope, args, err)
			}
		}
	}
}

// The time for a chain of constants grows with the square of its length at most.
func TestLongConstants(t *testing.T) {
	const terms = 600
	for _, form := range []string{"return 1%s", "x := uint64(1)%s\nreturn x", "return n + 1%s", "return uint64(1)%s + n", "if n > 1%s {\nreturn 1\n}\nreturn 0", "var x uint128 = 1%s\nreturn Narrow[uint64](x)", "return min(n, 1%s)"} {
		src := "//tealgo:app\npackage p\n//tealgo:method\nfunc Run(n uint64) uint64 {\n" + strings.Replace(form, "%s", strings.Repeat("+1", terms), 1) + "\n}\n" + tail
		start := time.Now()
		if _, err := front.Compile("p.go", []byte(src), nil, avm.V14, nil, nil); err != nil {
			t.Error(form, err)
		}
		took := time.Since(start)
		t.Log(form, took)
		if took > 5*time.Second {
			t.Fatalf("%s takes %s", form, took)
		}
	}
}

// The tests see each of these mistakes.
func TestSeededBeforeRelease(t *testing.T) {
	const tests = "TokensOfSecondNames|MapsThatMeet|ArgumentsAreNoChecks|SettledArguments|AssignmentsOfAnotherLength|LongConstants|VetRules"
	for _, c := range []struct{ name, file, old, new string }{
		{"tokens are types", "alias.go", "if _, name := a.(*ast.Ident); !name {", "if _, name := a.(*ast.Ident); name || !name {"},
		{"maps may meet", "box.go", "if same {\n\t\t\treturn true", "if same {\n\t\t\treturn false"},
		{"no count", "box.go", "if text(d.KeyType) {", "if false {"},
		{"any test counts", "influence.go", "ways := p.judge().counts(t)", "ways := [2]uint{t.risks, t.risks}"},
		{"an approval of one value refuses the others", "influence.go", "if n.accept != nil || n.risks&risk != 0 && !refuses[n] {", "if n.accept != nil && n.settled&risk == 0 || n.risks&risk != 0 && !refuses[n] {"},
		{"facts of one way", "influence.go", "return !p.facts[t] })", "return false })"},
		{"a field is known", "argument.go", "op == \"block\" ||", "op == \"block\" || op != \"txn\" &&"},
		{"a place of the sender", "argument.go", "} else if c != nil && c != of {", "} else if false {"},
		{"any limit of a loop", "argument.go", "case a.steered || b.steered || ", "case "},
		{"a text that is no ID", "argument.go", "keys != nil && t.args[0].isID() {", "keys != nil {"},
		{"a piece of the ID", "argument.go", "keys != nil && t.args[0].isID() {", "keys != nil && t.args[0].risks == everything {"},
		{"signed by nobody", "argument.go", "return j.chosen(t.args[k]) != nil })", "return false })"},
		{"a field as key", "argument.go", "return j.chosen(t.args[k]) != nil })", "return j.chosen(t.args[k]) != nil && t.args[k].op != \"txn\" })"},
		{"any context", "argument.go", "\"mldsa_verify\": {2, 3}", "\"mldsa_verify\": {2}"},
		{"half a key", "argument.go", "\"ecdsa_verify\": {3, 4}", "\"ecdsa_verify\": {3}"},
		{"a test of the ID", "argument.go", " && !t.isID() {", " {"},
		{"an equal value of the sender", "argument.go", "j.chosen(other) == nil {", "true {"},
		{"any exponent", "argument.go", "other.args[1].word.Data == \"\\x01\\x00\\x01\"", "true"},
		{"any modulus", "argument.go", " && j.chosen(other.args[2]) == nil && padded(a)", " && padded(a)"},
		{"no encoding", "argument.go", " && padded(a) {", " {"},
		{"no padding", "argument.go", " && len(text)+hash.size >= 127", ""},
		{"a padding of the sender", "argument.go", "return \"?\"", "return \"\""},
		{"a padding of zeros", "argument.go", " && strings.Trim(ones, \"\\xff\") == \"\"", ""},
		{"no first byte", "argument.go", "return ok && end", "return (ok || true) && end"},
		{"no header", "argument.go", "return ok && end", "return ok && (end || true)"},
		{"an encoding of another text", "argument.go", " || !t.args[1].args[0].isID() {", " {"},
		{"a chain of hashes", "argument.go", "j.agree(a, !other.open)", "j.agree(a, true)"},
		{"a hash in a hash", "argument.go", "j.agree(t.hash.args[0], false)", "j.agree(t.hash.args[0], true)"},
		{"joined values", "argument.go", " || t.op == \"concat\" {", " {"},
		{"a recovered key of another text", "argument.go", "case t.op == \"ecdsa_pk_recover\" && t.args[0].isID():", "case t.op == \"ecdsa_pk_recover\":"},
		{"a short piece", "argument.go", "case opens && t.width >= strong:", "case opens && t.hash != nil:"},
		{"a piece from any place", "argument.go", "\t\tif a.word == nil {\n\t\t\treturn\n\t\t}\n", "\t\tif a.word == nil {\n\t\t\tat = append(at, 0)\n\t\t\tcontinue\n\t\t}\n"},
		{"a weak hash", "argument.go", "\"sha512\": 64}", "\"sha512\": 64, \"sumhash512\": 64, \"mimc\": 32}"},
		{"a signature on one of two ways", "argument.go", "p.facts, p.fixed, p.signed = facts, map[*term]bool{}, false", "p.facts, p.fixed = facts, map[*term]bool{}"},
		{"a value of the group", "argument.go", "\"GroupSize\": true, ", ""},
		{"box of one size", "places.go", "\t\treturn resizing\n", "\t\treturn \"Set\"\n"},
		{"finding for the delete", "asks.go", "!w.entry.replaced[in] && args", "args"},
		{"constants again", "arith.go", "b.steps = map[ast.Expr]figured{}", "b.steps = nil"},
	} {
		t.Run(c.name, func(t *testing.T) { planted(t, c.file, c.old, c.new, tests) })
	}
}
