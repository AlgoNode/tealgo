package compiler

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler/avm"
)

// special wraps statements in a method with enough operands.
func special(body string) string {
	return head + "func own(d bytes) bytes { return d }\n//tealgo:method\nfunc Run(n uint64, on bool, who address, text string, a bytes, b bytes, c bytes, d bytes) {\n" + body + "\n}\n" + tail
}

// Every operation with every name that it takes becomes exactly one
// instruction, in both modes, in a readonly method and in a clear program.
func TestKeyedOperations(t *testing.T) {
	groups := "BN254g1 BN254g2 BLS12_381g1 BLS12_381g2"
	for _, x := range []struct{ name, args, op, fields, results string }{
		{"RecoverECDSA", "a, 1, b, c", "ecdsa_pk_recover", "Secp256k1", "bytes, bytes"},
		{"DecompressECDSA", "a", "ecdsa_pk_decompress", "Secp256k1 Secp256r1", "bytes, bytes"},
		{"CurveAdd", "a, b", "ec_add", groups, "bytes"},
		{"CurveScalarMul", "a, b", "ec_scalar_mul", groups, "bytes"},
		{"CurveMultiScalarMul", "a, b", "ec_multi_scalar_mul", groups, "bytes"},
		{"CurvePairingCheck", "a, b", "ec_pairing_check", groups, "bool"},
		{"CurveSubgroupCheck", "a", "ec_subgroup_check", groups, "bool"},
		{"CurveMapTo", "a", "ec_map_to", groups, "bytes"},
		{"VerifyVRF", "a, b, c", "vrf_verify", "VrfAlgorand", "bytes, bool"},
		{"VerifyFalcon", "a, b, c", "falcon_verify", "FalconDet1024 FalconDet512", "bool"},
		{"VerifyMLDSA", "a, b, c, a", "mldsa_verify", "MLDSA44 MLDSA65", "bool"},
		{"MiMC", "a", "mimc", "BN254Mp110 BLS12_381Mp111", "bytes"},
		{"Poseidon2", "a", "poseidon2", "BN254t2 BLS12_381t2", "bytes"},
		{"Base64Decode", "a", "base64_decode", "URLEncoding StdEncoding", "bytes"},
	} {
		for _, field := range strings.Fields(x.fields) {
			for _, prefix := range []string{"", "avm."} {
				call := fmt.Sprintf("%s%s(%s, %s)", prefix, x.name, field, x.args)
				method := "readonly\nfunc Run(a bytes, b bytes, c bytes) (" + x.results + ") { return " + call + " }\n"
				short := strings.Repeat("_, ", strings.Count(x.results, ",")) + "_ = " + call + "\n"
				src := head + "//tealgo:" + method + "//tealgo:clear\nfunc Clear() bool {\na, b, c := txn.Note, txn.Note+\"b\", txn.Note+\"c\"\nAssert(Len(a)+Len(b)+Len(c) > 0)\n" + short + "return true\n}\n"
				for _, version := range avm.Versions {
					if (field == "FalconDet512" || x.name == "VerifyMLDSA") && version == 13 {
						continue
					}
					built, refused := on(t, version, src)
					if refused != "" {
						t.Errorf("%s: %s", call, refused)
						continue
					}
					text := x.op + " " + field + "\n"
					if field == "FalconDet1024" && version == 13 {
						text = x.op + "\n"
					}
					for _, file := range []string{"approval.teal", "clear.teal"} {
						if n := strings.Count(string(built.Files[file]), text); n != 1 {
							t.Errorf("AVM %d %s: %s: %d times %q", version, file, call, n, text)
						}
					}
				}
				mustBuild(t, sigHead+"//tealgo:sign pay allow=rekey,close,fee\nfunc Run(a bytes, b bytes, c bytes) bool {\n"+short+"return Len(a) == Len(b)+Len(c)\n}\n")
			}
		}
		first := strings.Fields(x.fields)[0]
		use := x.name + "(" + first + ", " + x.args + ")"
		blank := strings.Repeat("_, ", strings.Count(x.results, ",")) + "_ = "
		want(t, "E_TYPE", use[:len(use)-1]+", d)", special(blank+use[:len(use)-1]+", d)"), 0)
		want(t, "E_TYPE", x.name+"()", special(blank+x.name+"()"), 0)
		want(t, "E_TYPE", "bytes](", special(blank+strings.Replace(use, "(", "[bytes](", 1)), 0)
		// The algorithm is a name and nothing else, and belongs to the operation.
		for _, wrong := range []string{"sha256", "0", "\"" + first + "\"", "a", "own(d)", "BN254"} {
			want(t, "E_TYPE", wrong+", ", special(blank+strings.Replace(use, first, wrong, 1)), strings.Index(special(""), "\n}\n\n"))
		}
		// Every operand has one type.
		args := strings.Split(x.args, ", ")
		for i := range args {
			wrong := map[bool]string{true: "text", false: "n"}[args[i] == "1"]
			args := append([]string{}, args...)
			args[i] = wrong
			src := special(blank + x.name + "(" + first + ", " + strings.Join(args, ", ") + ")")
			at := strings.Index(src, x.name+"(")
			for j := range i {
				at += len(args[j]) + 2
			}
			want(t, "E_TYPE", wrong, src, at+len(x.name+"("+first+", "))
		}
	}
}

// The kind of the entry is part of the name.
func TestJSONReads(t *testing.T) {
	for name, result := range map[string]string{"JSONString": "string", "JSONUint64": "uint64", "JSONObject": "bytes"} {
		call := name + "(a, \"k\")"
		src := head + "//tealgo:readonly\nfunc Run(a bytes) " + result + " { return " + call + " }\n//tealgo:clear\nfunc Clear() bool {\na := ZeroBytes(9)\n_ = " + call + "\nreturn true\n}\n"
		for _, version := range avm.Versions {
			built, refused := on(t, version, src)
			if refused != "" {
				t.Fatal(refused)
			}
			for _, file := range []string{"approval.teal", "clear.teal"} {
				if n := strings.Count(string(built.Files[file]), "json_ref "+name+"\n"); n != 1 {
					t.Errorf("AVM %d %s: %d reads", version, file, n)
				}
			}
		}
		mustBuild(t, sigHead+"//tealgo:sign pay allow=rekey,close,fee\nfunc Run(a bytes) bool {\n_ = "+call+"\nreturn Len(a) > 0\n}\n")
		for at, body := range map[string]string{
			"text, ":           "_ = " + name + "(text, b)",
			"n)":               "_ = " + name + "(a, n)",
			name + "(a)":       "_ = " + name + "(a)",
			name + "(a, b, c)": "_ = " + name + "(a, b, c)",
			"bytes](a,":        "_ = " + name + "[bytes](a, b)",
		} {
			src := special(body)
			start := strings.Index(src, body)
			want(t, "E_TYPE", at, src, start+strings.Index(body, at))
		}
	}
	for _, body := range []string{"x := JSONString(a, b)\nx = a", "x := JSONObject(a, b)\nx = text", "x := JSONUint64(a, b)\nx = a"} {
		src := special(body)
		want(t, "E_TYPE", "x = ", src, 0)
	}
}

func TestRejectKeyed(t *testing.T) {
	for _, tc := range []struct{ id, at, body string }{
		// The table of the node lists this curve, but the operation always fails.
		{"E_TYPE", "Secp256r1", "_, _ = RecoverECDSA(Secp256r1, a, 1, b, c)"},
		{"E_TYPE", "BN254Mp110", "_ = Poseidon2(BN254Mp110, a)"},
		{"E_TYPE", "BN254t2", "_ = MiMC(BN254t2, a)"},
		{"E_TYPE", "BN254t2", "_ = Hash(BN254t2, a)"},
		{"E_TYPE", "Secp256k1", "_ = CurveAdd(Secp256k1, a, b)"},
		{"E_TYPE", "BN254g1, a, b)", "x, y := CurveAdd(BN254g1, a, b)"},
		{"E_TYPE", "_ = R", "_ = RecoverECDSA(Secp256k1, a, 1, b, c)"},
		{"E_TYPE", "who", "_ = VerifyFalcon(FalconDet512, a, b, who)"},
		{"E_TYPE", "VerifyMLDSA", "_ = VerifyMLDSA(MLDSA44, a, b, c)"},
		{"E_TYPE", "FalconDet512", "_ = VerifyMLDSA(FalconDet512, a, b, c, d)"},
	} {
		src := special(tc.body)
		at := tc.at
		if strings.HasPrefix(tc.body, "x, y") {
			at = "" // the count is reported at the statement
		}
		want(t, tc.id, at, src, strings.Index(src, tc.body))
	}
	_, err := on(t, 13, special("Assert(VerifyFalcon(FalconDet1024, a, b, c))\nAssert(on && VerifyFalcon(FalconDet512, a, b, c))"))
	if !strings.HasPrefix(err, "contract.go:7:14: E_TARGET: falcon_verify FalconDet512 is not in AVM 13") {
		t.Error(err)
	}
	if _, err := on(t, 13, special("Assert(VerifyMLDSA(MLDSA44, a, b, c, d))")); !strings.HasPrefix(err, "contract.go:6:8: E_TARGET: mldsa_verify") {
		t.Error(err)
	}
}

// The bounds know the length of a point and the price of each operand length.
func TestKeyedBounds(t *testing.T) {
	bound := func(version int, body string) (cost, logged int) {
		t.Helper()
		a, refused := on(t, version, special(body))
		if refused != "" {
			t.Fatal(refused)
		}
		var m struct {
			Routes []struct {
				Resources struct{ Cost, LogBytes int }
			}
		}
		if err := json.Unmarshal(a.Files["manifest.json"], &m); err != nil {
			t.Fatal(body, err)
		}
		return m.Routes[0].Resources.Cost, m.Routes[0].Resources.LogBytes
	}
	const sizes = "Assert(Len(a) <= 64)\nAssert(Len(b) <= 96)\n"
	for _, version := range avm.Versions {
		plain, _ := bound(version, sizes+"Log(a)\nAssert(Len(b) > 0)")
		for call, want := range map[string][2]int{ // added cost for 13 and 14, about
			"Log(MiMC(BN254Mp110, a))":                                        {1110, 1110},
			"Log(Poseidon2(BLS12_381t2, b))":                                  {1057, 1057},
			"Log(CurveMultiScalarMul(BLS12_381g2, a, b))":                     {14850 + 3*485, 14850 + 3*485},
			"Assert(CurvePairingCheck(BN254g1, a, b))":                        {8000 + 2*7400, 8000 + 2*7400},
			"Assert(CurvePairingCheck(BN254g2, a, b))":                        {8000 + 7400, 8000 + 7400},
			"Log(Base64Decode(StdEncoding, b))":                               {8, 8},
			"Log(JSONObject(b, \"k\"))":                                       {55, 55},
			"Assert(VerifyFalcon(FalconDet1024, b, a, a))":                    {1700, 1420},
			"_, ok := VerifyVRF(VrfAlgorand, a, b, b)\nAssert(ok)":            {5700, 6193},
			"x, _ := DecompressECDSA(Secp256r1, a)\nLog(x)":                   {2400, 270},
			"x, y := RecoverECDSA(Secp256k1, a, n, b, b)\nLog(x)\nLog(y)":     {2000, 2000},
			"Log(MiMC(BN254Mp110, CurveAdd(BN254g2, a, b)))":                  {170 + 2210, 170 + 2210},
			"Assert(CurveSubgroupCheck(BN254g2, CurveMapTo(BN254g2, a)))":     {6400, 6400},
			"Log(CurveScalarMul(BLS12_381g1, CurveMapTo(BLS12_381g1, a), b))": {4900, 4900},
		} {
			cost, _ := bound(version, sizes+call)
			if more := cost - plain - want[version-13]; more < -25 || more > 25 {
				t.Errorf("AVM %d, %s: %d, want about %d more than %d", version, call, cost, want[version-13], plain)
			}
		}
		for call, want := range map[string]int{"CurveAdd(BN254g1, a, b)": 64, "CurveMapTo(BN254g2, a)": 128, "CurveScalarMul(BLS12_381g1, a, b)": 96,
			"Base64Decode(URLEncoding, b)": 72, "JSONObject(b, a)": 96, "StringBytes(JSONString(b, a))": 288, "StringBytes(JSONString(c, a))": 4096, "Itob(JSONUint64(b, a))": 8,
			"CurveMultiScalarMul(BLS12_381g2, a, b)": 192, "MiMC(BN254Mp110, a)": 32, "Poseidon2(BN254t2, a)": 32} {
			if _, n := bound(version, sizes+"Log("+call+")"); n != want {
				t.Errorf("AVM %d, %s: %d bytes, want %d", version, call, n, want)
			}
		}
	}
}
