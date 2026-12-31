package compiler

import (
	"fmt"
	"strings"
	"testing"
)

// A constant key, signature, proof, digest, point or context of a length that
// the instruction never accepts stops the build. The table of the lengths is
// checked against the node by TestOperandLengths in tealtest.
func TestConstantLengths(t *testing.T) {
	const head = "const KEY = Template[bytes](\"KEY\")\nconst right = FromHex(\"d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a\")\n"
	const helpers = `
func longer(data, sig, key bytes) bool {
	key = key + "0"
	return VerifyEd25519(data, sig, key)
}
func other(data, sig, key bytes) bool {
	key = sig
	return VerifyEd25519(data, sig, key)
}
func text(data, sig bytes, key string) bool { return VerifyEd25519(data, sig, bytes(key)) }
func own(data, sig, key bytes) bool { return VerifyEd25519(data, sig, key) }
func either(old bool, data, sig, key bytes) bool {
	if old {
		return VerifyEd25519(data, sig, key)
	}
	return VerifyFalcon(FalconDet512, data, sig, key)
}
`
	build := func(app bool, key, body string) error {
		head := head
		if strings.Contains(body, "crypto.") {
			head = "import \"tealgo/crypto\"\n" + head
		}
		src := "//tealgo:lsig\npackage p\n" + head + "//tealgo:sign pay allow=rekey,close,fee\nfunc Approve(a, b, c bytes) bool {\n" + body + "\n}\n" + helpers
		if app {
			src = "//tealgo:app\npackage p\n" + head + "//tealgo:bare create NoOp\nfunc Create() {}\n//tealgo:method\nfunc Run(a, b, c bytes) bool {\n" + body + "\n}\n" + helpers + "//tealgo:clear\nfunc Clear() bool { return true }\n"
		}
		_, err := BuildWith("p.go", []byte(src), Options{AVM: 14, Templates: map[string]string{"KEY": key}})
		return err
	}
	short, long := "0x"+strings.Repeat("ab", 31), "0x"+strings.Repeat("ab", 32)
	for _, app := range []bool{false, true} {
		for body, want := range map[string]string{
			"return VerifyEd25519(a, b, KEY)":                                            "key has 31 bytes, but the instruction needs 32 bytes",
			"return VerifyEd25519Bare(a, \"sig\", b)":                                    "signature has 3 bytes, but the instruction needs 64 bytes",
			"return VerifyECDSA(Secp256k1, \"hello\", a, b, c, c)":                       "digest has 5 bytes",
			"_, y := DecompressECDSA(Secp256k1, right)\nreturn y == a":                   "key has 32 bytes, but the instruction needs 33 bytes",
			"x, _ := RecoverECDSA(Secp256k1, KEY, 0, a, b)\nreturn x == c":               "digest has 31 bytes",
			"_, ok := VerifyVRF(VrfAlgorand, a, b, KEY)\nreturn ok":                      "key has 31 bytes",
			"_, ok := VerifyVRF(VrfAlgorand, a, right, b)\nreturn ok":                    "proof has 32 bytes, but the instruction needs 80 bytes",
			"return VerifyFalcon(FalconDet1024, a, b, right)":                            "key has 32 bytes, but the instruction needs 1793 bytes",
			"return VerifyMLDSA(MLDSA65, a, b, right, \"\")":                             "key has 32 bytes, but the instruction needs 1952 bytes",
			"return VerifyMLDSA(MLDSA44, a, right, b, \"\")":                             "signature has 32 bytes, but the instruction needs 2420 bytes",
			"return VerifyMLDSA(MLDSA44, a, b, c, \"" + strings.Repeat("c", 256) + "\")": "context has 256 bytes, but the instruction needs at most 255 bytes",
			"return VerifyRSA2048(sha256, a, b, right)":                                  "key has 32 bytes, but the instruction needs 256 bytes",
			"return VerifyRSA2048(sha256, a, right, b)":                                  "signature has 32 bytes",
			"return CurveAdd(BN254g1, a, right) == b":                                    "point has 32 bytes, but the instruction needs 64 bytes",
			"return CurveScalarMul(BLS12_381g2, a, right + \"0\") == b":                  "scalar has 33 bytes, but the instruction needs at most 32 bytes",
			"return CurveMultiScalarMul(BN254g1, a, KEY) == b":                           "scalars has 31 bytes",
			"return CurvePairingCheck(BN254g1, a, right)":                                "points has 32 bytes, but the instruction needs a multiple of 128 bytes",
			"return CurveSubgroupCheck(BLS12_381g1, right)":                              "point has 32 bytes, but the instruction needs 96 bytes",
			"return CurveMapTo(BN254g2, right) == a":                                     "element has 32 bytes",
			"return MiMC(BN254Mp110, KEY) == a":                                          "data has 31 bytes, but the instruction needs a multiple of 32 bytes",
			"return Poseidon2(BN254t2, \"\") == a":                                       "data has 0 bytes",
			// Through a variable, a function and the library.
			"k := KEY\nreturn VerifyEd25519(a, b, k)":              "key has 31 bytes",
			"return VerifyEd25519(a, b, KEY[1:])":                  "key has 30 bytes",
			"return VerifyEd25519(a, b, Extract(right, 1, 30))":    "key has 30 bytes",
			"s := \"short\"\nreturn VerifyEd25519(a, b, bytes(s))": "key has 5 bytes",
			"return VerifyRSA2048(sha256, a, b, AddressBytes(Address(\"Y76M3MSY6DKBRHBL7C3NNDXGS5IIMQVQVUAB6MP4XEMMGVF2QWNPL226CA\")))": "key has 32 bytes",
			"return text(a, b, \"short\")":               "key has 5 bytes",
			"return VerifyEd25519(a, ZeroBytes(32), b)":  "signature has 32 bytes",
			"return own(a, b, KEY)":                      "key has 31 bytes",
			"return crypto.Ed25519VerifyBare(a, b, KEY)": "key has 31 bytes",
			"return false && VerifyEd25519(a, b, KEY)":   "key has 31 bytes",
		} {
			if err := build(app, short, body); err == nil || !strings.Contains(err.Error(), "E_TYPE: this "+want) {
				t.Errorf("app %t: %s\ngot %v, want %s", app, body, err, want)
			}
		}
		for _, body := range []string{
			"return VerifyEd25519(a, b, KEY)", "return own(a, b, KEY) || own(a, b, right)", "return crypto.Ed25519VerifyBare(a, b, KEY)",
			"return VerifyECDSA(Secp256k1, KEY, \"1\", b, \"\\x01\", c)", // a number has no fixed length
			"x, _ := RecoverECDSA(Secp256k1, KEY, 0, FromHex(\"01\"), b)\nreturn x == c",
			"return VerifyMLDSA(MLDSA44, a, b, c, \"" + strings.Repeat("c", 255) + "\")", "return VerifyFalcon(FalconDet512, a, \"\", b)",
			"return CurveScalarMul(BN254g1, a, \"\\x05\") == b", "return CurveMapTo(BN254g1, \"one\") == a", "return MiMC(BN254Mp110, KEY + right) == a",
			"return either(len(a) == 1, a, b, KEY)", // not every call comes to the check
			"return longer(a, b, KEY)", "return other(a, b, \"unused\")",
			"k := KEY\nif len(a) == 1 {\n\tk = b\n}\nreturn VerifyEd25519Bare(a, c, k + \"\")",
		} {
			if err := build(app, long, body); err != nil {
				t.Errorf("app %t: %s\n%v", app, body, err)
			}
		}
	}
	// Many calls and sums take no time.
	src := "//tealgo:lsig\npackage p\nconst KEY = \"k\"\nfunc f0(k bytes) bool { return VerifyEd25519(\"a\", \"b\", k) }\n"
	for i := range 40 {
		src += fmt.Sprintf("func f%d(k bytes) bool { return f%d(k) || f%d(k) }\n", i+1, i, i)
	}
	src += "//tealgo:sign pay allow=rekey,close,fee\nfunc Approve(a bytes) bool {\n\tk0 := KEY\n"
	for i := range 11 {
		src += fmt.Sprintf("\tk%d := k%d + k%d\n", i+1, i, i)
	}
	if _, err := Build("p.go", []byte(src+"\treturn a == k11 || f40(KEY)\n}\n")); err == nil || strings.Count(err.Error(), "E_TYPE: this") != 2 {
		t.Error(err)
	}
	// A package without a contract.
	shop := module("keys/keys.go", "//tealgo:package\npackage keys\nfunc Right(sig bytes) bool { return VerifyEd25519(txn.TxID, sig, \"short\") }\n")
	if err := Check("example.com/m/keys", Options{Module: shop}); err == nil || !strings.Contains(err.Error(), "E_TYPE: this key has 5 bytes") {
		t.Error(err)
	}
	// A value that comes after the build has its length from its type.
	later := func(n string) error {
		_, err := Build("p.go", []byte("//tealgo:lsig\npackage p\nvar key = Later[["+n+"]byte](\"KEY\")\n//tealgo:sign pay\nfunc Approve(sig bytes) bool { return VerifyEd25519(txn.TxID, sig, bytes(key[:])) }\n"))
		return err
	}
	if err := later("32"); err != nil {
		t.Error(err)
	}
	if err := later("31"); err == nil || !strings.Contains(err.Error(), "p.go:5:74: E_TYPE: this key has 31 bytes") {
		t.Error(err)
	}
	if err := build(false, short, "return VerifyEd25519(a, b, KEY)"); err == nil || !strings.HasPrefix(err.Error(), "p.go:7:28: E_TYPE") {
		t.Error(err)
	}
}
