package compiler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler/avm"
)

// shared holds the packages that some contracts of m1/testdata import.
var shared = ModuleOf("../m1/testdata/vault.go")

// ported has the translated contracts that are tested too, see ports_test.go.
var ported []string

// contracts lists the whole contracts that are tested in several ways. Examples
// with templates need values, and tealtest/signatures_test.go builds them.
func contracts(t testing.TB) (names []string) {
	t.Helper()
	for _, pattern := range []string{"../m1/testdata/*.go", "../examples/testdata/*.go", "../docs/examples/testdata/*.go"} {
		files, err := filepath.Glob(pattern)
		if err != nil || len(files) == 0 {
			t.Fatal(pattern, files, err)
		}
		for _, name := range files {
			source, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(name, "../examples/") || !strings.Contains(string(source), "= Template") {
				names = append(names, name)
			}
		}
	}
	return append(names, ported...)
}

// on builds for a version at both levels, which must agree on the diagnostics.
func on(t *testing.T, version int, src string) (*Artifact, string) {
	t.Helper()
	small, err := BuildWith("contract.go", []byte(src), Options{AVM: version, Module: shared})
	plain, other := BuildWith("contract.go", []byte(src), Options{AVM: version, Plain: true, Module: shared})
	if fmt.Sprint(err) != fmt.Sprint(other) || (small == nil) != (plain == nil) {
		t.Errorf("the levels disagree: %v, %v without the optimizer", err, other)
	}
	if err != nil {
		return nil, err.Error()
	}
	return small, ""
}

// Every body builds for AVM 14. The marker stands before the operation that
// AVM 13 refuses.
func TestAVM13(t *testing.T) {
	sized := "Assert(Len(data) <= 64)\n"
	for _, c := range []struct{ body, want string }{
		{"Log(~Hash(sumhash512, data))", "sumhash512 is not in AVM 13"},
		{"Log(~ModExp(data, data, data))", "bmodexp is not in AVM 13"},
		{"Assert(~VerifyRSA2048(sha256, data, data, data))", "bmodexp is not in AVM 13"},
		{"Log(Hash(sha256, data))\nLog(Hash(keccak256, data))\nLog(Hash(sha3_256, data))\nLog(Hash(sha512_256, data))\nLog(Hash(sha512, data))", ""},
		// Lengths that a path has not limited are refused, whatever the operation.
		{"Log(Magnitude(~BigBytes(data) + Big(x)))", "an operand of b+ can have 4094 bytes, AVM 13 takes 64"},
		{"Log(Magnitude(~BigSqrt(BigBytes(data))))", "an operand of bsqrt can have"},
		{"Assert(~BigBytes(data) == Big(x))", "an operand of b== can have"},
		{"Assert(~BigBytes(data) < Big(x))", "an operand of b< can have"},
		{"if on {\n" + sized + "}\nLog(Magnitude(~BigBytes(data) % Big(x)))", "an operand of b% can have"},
		{"Assert(Len(data) <= 65)\nLog(Magnitude(~BigBytes(data) - Big(0)))", "an operand of b- can have 65 bytes"},
		{sized + "n := BigBytes(data)\nLog(Magnitude(~n * n / n))", "an operand of b/ can have 128 bytes"},
		{sized + "n := BigBytes(data)\nfor i := range 2 {\nn = ~n + n\nLog(Itob(i))\n}\nLog(Itob(Len(Magnitude(n))))", "an operand of b+ can have"},
		{"Log(Itob(~Narrow[uint64](BigBytes(data))))", "an operand of b+ can have"},
		{sized + "n := BigBytes(data)\nLog(Magnitude(n * n))", ""},
		{sized + "Log(Magnitude(BigBytes(data) + Big(x)))\nAssert(BigBytes(data) != Big(x))\nLog(Magnitude(BigSqrt(BigBytes(data))))", ""},
		{"if Len(data) > 64 {\nreturn\n}\nLog(Magnitude(BigBytes(data) * Big(x) / Big(3)))", "an operand of b/ can have 72 bytes"},
		{"if Len(data) > 56 {\nreturn\n}\nLog(Magnitude(BigBytes(data) * Big(x) / Big(3)))", ""},
		// Legacy operations always had the limit of AVM 13.
		{"a, b := LegacyBytes(data), LegacyBytes(tag)\nLog(Magnitude(a * a * b))\nAssert(a < b)", ""},
		// Fixed-width numbers are short, and Narrow makes a result short again.
		{"n := Decode[uint256](data)\nfor i := range 9 {\nn = Narrow[uint256](Big(i) * Big(n) / (Big(n) + Big(1)))\n}\nLog(Itob(Narrow[uint64](Big(n) % Big(9))))", ""},
		{"names := Decode[[]string](data)\nnames[x] = text\nLog(Encode(names))", ""},
		// A longer operand is no difference if the program fails for it later.
		{"n := BigBytes(data) + Big(x)\n" + sized + "Log(Magnitude(n))", ""},
		{"n := ~BigBytes(data) + Big(x)\nif on {\n" + sized + "}\nLog(Magnitude(n))", "an operand of b+ can have 4094 bytes"},
		{"n := BigBytes(data) + Big(x)\nif on {\nTrap()\n}\n" + sized + "Log(Magnitude(n))", ""},
		{"n := ~BigBytes(data) + Big(x)\nif on {\nreturn\n}\n" + sized + "Log(Magnitude(n))", "an operand of b+ can have 4094 bytes"},
		{"n := ~BigBytes(data) + Big(x)\nAssert(Len(data) <= 65)\nLog(Magnitude(n))", "an operand of b+ can have 4094 bytes"},
		{"n := ~BigBytes(data) + Big(x)\nAssert(Len(text) <= 64)\nLog(Magnitude(n))", "an operand of b+ can have 4094 bytes"},
		// The check has to be one of the same value, not of a later one.
		{"for i := range 2 {\nn := ~BigBytes(data) + Big(i)\ndata = Extract(data, 1, 9)\nAssert(Len(data) <= 64)\nLog(Magnitude(n))\n}", "an operand of b+ can have"},
		{"for i := range 2 {\nraw := txn.ApplicationArgs[i]\nn := BigBytes(raw) + Big(i)\nAssert(Len(raw) <= 64)\nLog(Magnitude(n))\n}", ""},
		{"raw := txn.ApplicationArgs[x]\nfor i := range 2 {\nn := ~BigBytes(raw) + Big(i)\nraw = txn.ApplicationArgs[i]\nLog(Magnitude(n))\n}\nAssert(Len(raw) <= 64)", "an operand of b+ can have"},
		// A checked sum covers its parts, but not the zeros in front of one.
		{sized + "n := BigBytes(data) * BigBytes(data)\nn = n + Big(x) + Big(7)\nAssert(Len(Magnitude(n)) <= 64)", ""},
		{"Assert(Len(data) <= 65)\nn := ~BigBytes(data) + Big(x)\nAssert(Len(Magnitude(n)) <= 64)", "an operand of b+ can have 65 bytes"},
		{sized + "n := BigBytes(data) * BigBytes(data)\nn = ~n - Big(x)\nAssert(Len(Magnitude(n)) <= 64)", "an operand of b- can have 128 bytes"},
		// Results have no zeros in front, so their bits say how long they are.
		{sized + "n := BigBytes(data)\nLog(Encode(Narrow[uint256](n * n)))", ""},
		{"Assert(BitLen(data) <= 256)\nLog(Magnitude(~BigBytes(data) * Big(x)))", "an operand of b* can have 4094 bytes"},
		// Nothing else writes the state of the application while it runs.
		{"Assert(Len(name.Must()) <= 64)\nLog(Magnitude(BigBytes(name.Must()) + Big(x)))", ""},
		{"Log(Magnitude(BigBytes(name.Must()) + Big(x)))\nAssert(Len(name.Must()) <= 64)", ""},
		{sized + "name.Set(data)\nLog(Magnitude(BigBytes(name.Must()) + Big(x)))", ""},
		{sized + "name.Set(data)\nGPut(tag+\"n\", txn.ApplicationArgs[1])\nLog(Magnitude(BigBytes(name.Must()) + Big(x)))", ""},
		{"" + sized + "name.Set(data)\nGPut(txn.ApplicationArgs[1], Extract(data, 0, 70))\nLog(Magnitude(~BigBytes(name.Must()) + Big(x)))", "an operand of b+ can have 128 bytes"},
		{"Assert(Len(name.Must()) <= 64)\nif on {\nGPut(\"n\", txn.ApplicationArgs[1])\n}\nLog(Magnitude(~BigBytes(name.Must()) + Big(x)))", "an operand of b+ can have"},
		{"Assert(Len(name.Must()) <= 64)\nn, _ := OtherGlobalRaw(x, \"n\")\nLog(Magnitude(~BigBytes(CellBytes(n)) + Big(x)))", "an operand of b+ can have 128 bytes"},
		{"Assert(Len(name.Must()) <= 64)\nother, _ := GRaw(\"m\")\nLog(Magnitude(~BigBytes(CellBytes(other)) + Big(x)))", "an operand of b+ can have 128 bytes"},
	} {
		body := strings.Replace(c.body, "~", "", 1)
		src := inBody(body)
		if strings.Contains(body, "GPut") {
			src = strings.Replace(src, "//tealgo:app", "//tealgo:app global=4,4", 1)
		}
		if _, err := on(t, 14, src); err != "" {
			t.Errorf("%s: %s", body, err)
			continue
		}
		_, err := on(t, 13, src)
		if c.want == "" {
			if err != "" {
				t.Errorf("%s: %s", body, err)
			}
			continue
		}
		at := ""
		if before, _, ok := strings.Cut(inBody(c.body), "~"); ok {
			at = fmt.Sprintf("contract.go:%d:%d: ", 1+strings.Count(before, "\n"), len(before)-strings.LastIndex(before, "\n"))
		}
		if !strings.HasPrefix(err, at) || !strings.Contains(err, "E_TARGET: "+c.want) {
			t.Errorf("%s: got %q, want %s %s", body, err, at, c.want)
		}
	}
	if _, err := on(t, 12, inBody("")); err != "contract.go:1:1: E_TARGET: AVM 12 is not one of [13 14]" {
		t.Error(err)
	}
}

// Both targets and levels give their own version, prices and profile.
func TestTargetInOutputs(t *testing.T) {
	files := contracts(t)
	built := 0
	for _, name := range files {
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		// Without the optimizer some need more pages, see m1/run.sh.
		a, refusal := on(t, 13, strings.Replace(string(src), " extra=1\n", " extra=3\n", 1))
		if refusal != "" {
			if !strings.Contains(refusal, "AVM 13") {
				t.Error(name, refusal)
			}
			continue
		}
		built++
		var m struct {
			AVM    int
			Target string
		}
		if err := json.Unmarshal(a.Files["manifest.json"], &m); err != nil || m.AVM != 13 || !strings.HasSuffix(m.Target, " ConsensusV43") {
			t.Errorf("%s: %+v %v", name, m, err)
		}
		for file, data := range a.Files {
			if strings.HasSuffix(file, ".bin") && data[0] != 13 || strings.HasSuffix(file, ".teal") && !bytes.HasPrefix(data, []byte("#pragma version 13\n")) {
				t.Error(name, file, "has another version")
			}
		}
		for _, code := range a.code {
			for _, in := range code {
				if in.Op != "" && !avm.V13().Has(in.Op, in.Imm) {
					t.Error(name, "contains", in)
				}
			}
		}
	}
	if built < 25 {
		t.Error("only", built, "fixtures build for AVM 13")
	}
}

// The bounds in the manifest use the prices of the target. These hashes cost
// 35 + 130 units in AVM 13 and 9 + 19 in AVM 14. Nothing else here differs.
func TestTargetPrices(t *testing.T) {
	cost := func(version int) int {
		a, err := on(t, version, inBody("Log(Hash(sha256, tag))\nLog(Hash(keccak256, tag))"))
		if err != "" {
			t.Fatal(err)
		}
		var m struct {
			Routes []struct{ Resources struct{ Cost int } }
		}
		if err := json.Unmarshal(a.Files["manifest.json"], &m); err != nil || len(m.Routes) == 0 {
			t.Fatal(m, err)
		}
		return m.Routes[len(m.Routes)-1].Resources.Cost
	}
	if old, now := cost(13), cost(14); old-now != 35+130-9-19 {
		t.Errorf("cost %d in AVM 13 and %d in AVM 14", old, now)
	}
}

// AVM 13 needs neither the checks of legacyuint nor additions that only drop
// zeros, unless somebody can see them. AVM 14 keeps both.
func TestNativeMath(t *testing.T) {
	for _, c := range []struct {
		body                       string
		checks, sums, older, fewer int // len and b+ in the direct translation for 14 and 13
	}{
		{"n := LegacyBytes(data)\nLog(Magnitude(n * n))", 2, 0, 0, 0},
		{"n := LegacyBytes(data)\nAssert(Len(Magnitude(n)) <= 64)\nLog(Magnitude(n * n))", 3, 0, 1, 0},
		{"n := LegacyBytes(data)\nn = n * n\nLog(Magnitude(n + LegacyBytes(\"\")))", 4, 1, 0, 1}, // traps for a long product
		{"Assert(Big(x) * Big(7) > Big(9))", 0, 3, 0, 0},
		{"Log(Magnitude(Big(x)))", 0, 1, 0, 1},
		{"n := Big(x)\nif on {\nLog(Magnitude(n))\n}\nAssert(n > Big(9))", 0, 2, 0, 1},
		{"Log(Encode(Narrow[uint256](Big(x) * Big(x))))", 0, 3, 0, 0},
		{"Log(Encode(Narrow[uint256](Big(x))))", 0, 2, 0, 1},
		{"n := Big(x)\nfor i := range 3 {\nn = Big(x) + Big(i)\n}\nLog(Magnitude(n))", 0, 4, 0, 2},
	} {
		for version, want := range map[int][2]int{14: {c.checks, c.sums}, 13: {c.older, c.fewer}} {
			a, err := BuildWith("contract.go", []byte(inBody(c.body)), Options{AVM: version, Plain: true})
			if err != nil {
				t.Error(c.body, err)
				continue
			}
			none, err := BuildWith("contract.go", []byte(inBody("")), Options{AVM: version, Plain: true})
			if err != nil {
				t.Fatal(err)
			}
			got := [2]int{}
			for i, op := range []string{"len", "b+"} {
				in := func(a *Artifact) int {
					n := 0
					for line := range strings.Lines(string(a.Files["approval.teal"])) {
						if strings.TrimSpace(line) == op {
							n++
						}
					}
					return n
				}
				got[i] = in(a) - in(none)
			}
			if got != want {
				t.Errorf("AVM %d, %s: %d of len and b+, want %d", version, c.body, got, want)
			}
		}
	}
}

// Both programs can call the same function. What the clear program sees or
// needs must not depend on what the approval program does with it.
func TestNativeShared(t *testing.T) {
	const src = `//tealgo:app
package p

func num(x uint64) biguint { return Big(x) }

func square(b bytes) legacyuint {
	n := LegacyBytes(b)
	return n * n
}

//tealgo:create
func Create() {}

//tealgo:method
func Run(a uint64, d bytes) {
	APPROVAL
}

//tealgo:clear
func Clear() bool {
	CLEAR
	return true
}
`
	build := func(approval, clear string) string {
		a, err := BuildWith("contract.go", []byte(strings.NewReplacer("APPROVAL", approval, "CLEAR", clear).Replace(src)), Options{AVM: 13, Plain: true})
		if err != nil {
			t.Fatal(approval, clear, err)
		}
		return string(a.Files["clear.teal"])
	}
	const shows, hides = "Log(Magnitude(num(global.Round)))", "Assert(num(global.Round) > Big(9))"
	if n := strings.Count(build("Assert(num(a) > Big(9))", shows), "b+"); n != 1 {
		t.Errorf("%d additions, but the log shows zeros without one", n)
	}
	if n := strings.Count(build("Log(Magnitude(num(a)))", hides), "b+"); n != 1 {
		t.Errorf("%d additions, want only that of num, whose zeros the approval program shows", n)
	}
	const square = "Assert(Len(Magnitude(square(%))) < 40)"
	build(strings.Replace(square, "%", "d", 1), strings.Replace(square, "%", "txn.ApplicationArgs[0]", 1))
}
