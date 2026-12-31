package compiler

import (
	"bytes"
	"cmp"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"go/types"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// This file has the forms of Go that were added last to TealGo 0.9. The same text runs
// as Go and in the program of every build, so nobody has to translate it.

// goSide is what a program of Go needs to run a body that logs. Its numbers
// wrap around, so a body must stay in the range of its types.
const goSide = `package main

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strings"
)

type bytes = []byte
type address = [32]byte

var logs []string

func Log[T ~string | ~[]byte](b T) { logs = append(logs, hex.EncodeToString([]byte(b))) }
func Itob(n uint64) []byte         { return binary.BigEndian.AppendUint64(nil, n) }
func Zero() (a address)            { return }
func Address(s string) address     { return sha256.Sum256([]byte(s)) }
func Narrow[T uint8 | uint16 | uint32](n uint64) T {
	if uint64(T(n)) != n {
		panic("Narrow")
	}
	return T(n)
}
func Assert(ok bool, why ...any) {
	if !ok {
		panic("Assert")
	}
}

func run(name string, f func(i, j uint64), i, j uint64) {
	logs = nil
	defer func() {
		if recover() != nil {
			fmt.Println(name, "fail")
		} else {
			fmt.Println(name, strings.Join(logs, ","))
		}
	}()
	f(i, j)
}
`

const laterFile = "../m1/testdata/later.go"

// inGo runs the contract of the ledger test as Go. Each method gets every pair
// of numbers below 4. The result is what it logs, in hex, or "fail".
func inGo(t *testing.T, src string) map[string][]string {
	t.Helper()
	all := map[string][]string{}
	calls := ""
	for _, m := range regexp.MustCompile(`(?m)^func ([A-Z]\w*)\(i, j uint64\) \{`).FindAllStringSubmatch(src, -1) {
		calls += fmt.Sprintf("for i := range uint64(4) { for j := range uint64(4) { run(%q, %[1]s, i, j) } }\n", m[1])
		all[m[1]] = nil
	}
	file := filepath.Join(t.TempDir(), "main.go")
	src = goSide + strings.Replace(src, "\npackage later\n", "\n", 1) + "\nfunc main() {\n" + calls + "}\n"
	if err := os.WriteFile(file, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("go", "run", file).CombinedOutput()
	if err != nil {
		t.Fatalf("Go refuses it: %s", out)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		name, logs, _ := strings.Cut(line, " ")
		all[name] = append(all[name], logs)
	}
	for name, runs := range all {
		if len(runs) != 16 {
			t.Fatalf("%s ran %d times in Go", name, len(runs))
		}
	}
	return all
}

// The same text gives the same logs in Go and in the program of every build.
// later.json has those of Go for the test on the ledger. TEALGO_LATER=record
// writes it.
func TestLaterAsInGo(t *testing.T) {
	src, err := os.ReadFile(laterFile)
	if err != nil {
		t.Fatal(err)
	}
	all := inGo(t, string(src))
	now, err := json.MarshalIndent(all, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	now = append(now, '\n')
	file := strings.TrimSuffix(laterFile, "go") + "json"
	if os.Getenv("TEALGO_LATER") == "record" {
		if err := os.WriteFile(file, now, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if old, err := os.ReadFile(file); err != nil || !bytes.Equal(old, now) {
		t.Errorf("%s is not what Go does: write it with TEALGO_LATER=record (%v)", file, err)
	}
	for _, o := range levels {
		a, err := BuildWith("later.go", src, o)
		if err != nil {
			t.Fatalf("AVM %d, plain %v: %v", o.AVM, o.Plain, err)
		}
		m := assembled(t, a)
		for name, runs := range all {
			wire := strings.ToLower(name[:1]) + name[1:] + "(uint64,uint64)void"
			for k, want := range runs {
				i, j := uint64(k/4), uint64(k%4)
				logs, ok := m.call(selectorOf(wire), bigEndian(i), bigEndian(j))
				got := "fail"
				if ok {
					var hexes []string
					for _, log := range logs {
						hexes = append(hexes, hex.EncodeToString([]byte(log)))
					}
					got = strings.Join(hexes, ",")
				}
				if got != want {
					t.Errorf("%s(%d, %d), %+v:\n got %s\n  Go %s", name, i, j, o, got, want)
				}
			}
		}
	}
}

// A reason that is a sum of texts, or in parentheses, is the text that it stands
// for, in the program, the source map and the manifest.
func TestLaterReasons(t *testing.T) {
	build := func(top, body string) (out []string) {
		src := "//tealgo:app\npackage p\n" + top + "\n//tealgo:method\nfunc Run(x uint64) {\n" + body + "\n}\n//tealgo:clear\nfunc Clear() bool { return true }\n"
		for _, o := range levels {
			a, err := BuildWith("p.go", []byte(src), o)
			if err != nil {
				t.Fatalf("%v\n%s", err, src)
			}
			out = append(out, string(a.Files["approval.bin"]))
			for _, file := range []string{"approval.map.json", "manifest.json"} {
				out = append(out, strings.Join(regexp.MustCompile(`"(message|log)":\s*"[^"]*"`).FindAllString(string(a.Files[file]), -1), "\n"))
			}
		}
		return out
	}
	got := build(`var ErrLate = errors.New("the round " + late)
var ErrPaused = errors.Logged("Pau" + "sed", ("the app is " + state))
const late = "is " + "over"
const state string = "paused"`, `Assert(x != 1, "x is" + " one")
Assert(x != 2, ErrLate)
Assert(x != 3, ErrPaused)
if x == 4 { panic(("four: " + late) + ", " + state) }
if x == 5 { panic(late) }
const here = "a constant "
if x == 6 { panic((here + "of the function")) }
if x == 7 { panic(("sev\u00e9n")) }`)
	want := build(`var ErrLate = errors.New("the round is over")
var ErrPaused = errors.Logged("Paused", "the app is paused")`, `Assert(x != 1, "x is one")
Assert(x != 2, ErrLate)
Assert(x != 3, ErrPaused)
if x == 4 { panic("four: is over, paused") }
if x == 5 { panic("is over") }
if x == 6 { panic("a constant of the function") }
if x == 7 { panic("sev\u00e9n") }`)
	if !slices.Equal(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
	if all := strings.Join(got, "\n"); strings.Count(all, "four: is over, paused") < len(levels) || !strings.Contains(all, "ERR:Paused") {
		t.Errorf("the texts are missing: %q", got)
	}
}

// Random programs that use these forms do what the model of their generator
// says. TestM1Random runs others on the ledger. TEALGO_PROGRAMS sets their number.
func TestLaterRandom(t *testing.T) {
	dir := t.TempDir()
	if out, err := exec.Command("go", "run", "../m1/random", dir, cmp.Or(os.Getenv("TEALGO_PROGRAMS"), "20"), "forms", cmp.Or(os.Getenv("TEALGO_FIRST"), "50000")).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.go"))
	if len(files) < 20 {
		t.Fatal(len(files))
	}
	for _, name := range files {
		t.Run(filepath.Base(name), func(t *testing.T) {
			t.Parallel()
			src, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(strings.TrimSuffix(name, "go") + "json")
			if err != nil {
				t.Fatal(err)
			}
			var calls []struct {
				Args, Logs   []string
				Trap, Reject bool
			}
			if err := json.Unmarshal(data, &calls); err != nil {
				t.Fatal(err)
			}
			for _, o := range levels {
				a, err := BuildWith(name, src, o)
				if err != nil {
					t.Fatalf("AVM %d, plain %v: %v\n%s", o.AVM, o.Plain, err, src)
				}
				m := assembled(t, a)
				start := state{map[string]any{}, map[string]map[string]any{}, map[string]string{}}
				for i, c := range calls {
					args := []string{selectorOf("run(uint64,uint64,bool)(uint64,bool)")}
					for _, arg := range c.Args {
						data, _ := hex.DecodeString(arg)
						args = append(args, string(data))
					}
					m.state = start.clone()
					logs, ok := m.call(args...)
					got := []string{}
					for _, log := range logs {
						got = append(got, hex.EncodeToString([]byte(log)))
					}
					if want := !c.Trap && !c.Reject; ok != want || m.failed != c.Trap || ok && !slices.Equal(got, c.Logs) {
						t.Fatalf("call %d, %+v: %v, failed %v, logs %v, want %+v\n%s", i, o, ok, m.failed, got, c, src)
					}
				}
			}
		})
	}
}

// A new form gives the program of the longer one that existed before.
func TestLaterPairs(t *testing.T) {
	comparePairs(t, []pair{
		{"receiver without a name", "func (Position) one(n uint64) uint64 { return n }\nfunc (_ *State) none() {}", "x = p.one(y)\ns.none()",
			"func (q Position) one(n uint64) uint64 { return n }\nfunc (q *State) none() {}", "x = p.one(y)\ns.none()"},
		{"first statement that calls", "func f() { Log(\"f\") }\n" + add, "if f(); x > 1 {\nx = 2\n} else if p.Add(1); on {\nx = 3\n}\nswitch f(); y {\ncase 1:\nx = 4\n}",
			"func f() { Log(\"f\") }\n" + add, "f()\nif x > 1 {\nx = 2\n} else {\np.Add(1)\nif on {\nx = 3\n}\n}\nf()\nswitch y {\ncase 1:\nx = 4\n}"},
		{"range with two blanks", "", "for _, _ = range list { x++ }\nfor _, _ = range rows { y++ }", "", "for range list { x++ }\nfor range rows { y++ }"},
		{"bounds with a prefix", "", "for i := range 0x3 { x += i }\nfor range 0b1_0 { y++ }\nfor i := 0; i < 0o7; i++ { y ^= i }\nfor i := 0; i < 0XF; i++ { _ = next(i) }", "", "for i := range 3 { x += i }\nfor range 2 { y++ }\nfor i := 0; i < 7; i++ { y ^= i }\nfor i := 0; i < 15; i++ { _ = next(i) }"},
		{"bytes in the spelling of Go", "", "p.Data = []byte(p.Data) + []byte(\"a\")\nx = len([]byte(string(p.Data)))\nLog(([]byte)(rows[0].Legs[1].Tag))", "", "p.Data = bytes(p.Data) + bytes(\"a\")\nx = len(bytes(string(p.Data)))\nLog(bytes(rows[0].Legs[1].Tag))"},
		{"range over a small integer", "", "for i := range Narrow[Small](y % 9) { x += uint64(i) }\nfor range s { x++ }\nfor i := range s { s += i }", "", "for i := range uint64(Narrow[Small](y % 9)) { x += i }\nfor range uint64(s) { x++ }\nfor i := range uint64(s) { s += State(i) }"},
		{"switch on a bool", "", "switch on {\ncase true:\nx = 1\ncase y == 3:\nx = 2\ndefault:\nx = 3\n}", "", "if on == true {\nx = 1\n} else if on == (y == 3) {\nx = 2\n} else {\nx = 3\n}"},
		{"switch with other cases", "", "switch next(x) {\ncase next(y), 5:\ny = 1\ndefault:\ny = 2\ncase y * 2:\ny = 3\n}", "", "if v := next(x); v == next(y) || v == 5 {\ny = 1\n} else if v == y * 2 {\ny = 3\n} else {\ny = 2\n}"},
		{"switch on an address", "", "switch who {\ncase txn.Sender, app.Creator:\nx = 1\n}", "", "if who == txn.Sender || who == app.Creator {\nx = 1\n}"},
		{"switch with sums", "", "switch p.Legs[0].Tag {\ncase \"a\" + \"b\":\nx = 1\ncase (\"c\"), \"d\":\nx = 2\n}", "", "switch p.Legs[0].Tag {\ncase \"ab\":\nx = 1\ncase \"c\", \"d\":\nx = 2\n}"},
		{"loop with a variable from before it", "", "for x = next(y); x < 9; x += 2 { y++ }\nfor s = 2; s < 5; s++ { y++ }", "", "x = next(y)\nfor x < 9 { y++\nx += 2 }\ns = 2\nfor s < 5 { y++\ns++ }"},
		{"constants that are truths", "const a = 1 < 2\nconst b = !a || \"x\" == \"y\"\nconst c bool = a != b", "if a { x++ }\nif b || on { y++ }\nif on == c { x += 2 }", "", "if true { x++ }\nif false || on { y++ }\nif on == true { x += 2 }"},
		{"min of constants next to a small number", "", "u8 := Narrow[uint8](x)\nu8 = min(1+2, max(1, 2), u8)\nx = uint64(u8) + min(3, 4)\nvar w uint256 = max(1<<200, 7)\nLog(Encode(w))", "", "u8 := Narrow[uint8](x)\nu8 = min(3, 2, u8)\nx = uint64(u8) + min(3, 4)\nvar w uint256 = 1 << 200\nLog(Encode(w))"},
		{"list of T for byte in a generic function", "func ends[T any](xs []T) (T, uint64) { return xs[0], len(xs) }\nfunc twice[T any](x T) []T { return []T{x, x} }", "b, n := ends(Encode(who)[:4])\nLog(twice(b))\nx = n", "func ends(xs bytes) (byte, uint64) { return xs[0], len(xs) }\nfunc twice(x byte) bytes { return Encode([2]byte{x, x}) }", "b, n := ends(Encode(who)[:4])\nLog(twice(b))\nx = n"},
		// more pairs
	})
}

// What stays refused, with its reason.
func TestRejectLater(t *testing.T) {
	refusals(t, []struct{ at, body, reason string }{
		{"_.X", "func (_ Point) f() uint64 { return _.X }", "E_NAME: _ is not declared"},
		{"next(x);", "if next(x); on { x = 1 }", "E_TYPE: result is not used; assign it to _"},
		{"panic", "if panic(\"x\"); on { x = 1 }", "E_FLOW: the path ends here, so nothing behind this statement can run"},
		{"Trap()", "switch Trap(); x { case 1: x = 2 }", "E_FLOW: the path ends here, so nothing behind this statement can run"},
		{"x;", "if x; on { x = 1 }", "E_SYNTAX: expression is not a statement"},
		{"for", "for _, _ = range x {}", "E_TYPE: an integer range has one binding"},
		{"for", "for _, _ = range 3 {}", "E_TYPE: an integer range has one binding"},
		{"for x", "for x, _ = range list {}", "E_SYNTAX: range must introduce its bindings"},
		{"for _, x", "for _, x = range rows {}", "E_SYNTAX: range must introduce its bindings"},
		{"_, _", "for _, _ := range list {}", "E_SYNTAX: := declares nothing here: write for range x"},
		{"\"a\" +", "Assert(on, \"a\" + data)", "E_TYPE: the message must be a UTF-8 string literal or constant"},
		{"\"a\" +", "panic(\"a\" + 5)", "E_TYPE: the message must be a UTF-8 string literal or constant"},
		{"\"a\" +", "Assert(on, \"a\" + ErrNone)", "E_TYPE: the message must be a UTF-8 string literal or constant"},
		{"(5)", "panic((5))", "E_TYPE: the message must be a UTF-8 string literal or constant"},
		{"\"\\xff\" +", "panic(\"\\xff\" + \"a\")", "E_TYPE: the message must be a UTF-8 string literal or constant"},
		{"010", "for range 010 {}", "E_SYNTAX: write octal literals with the prefix 0o"},
		{"0x1_0000", "for range 0x1_0000_0000_0000_0000 {}", "E_TYPE: integer literal does not fit uint64"},
		{"0x1_0000", "for range (0x1_0000_0000_0000_0000) {}", "E_TYPE: integer literal does not fit uint64"},
		{"0x1_0000", "for i := 0; i < (0x1_0000_0000_0000_0000); i++ {}", "E_TYPE: literal does not fit uint64"},
		{"0x1.8p1", "for range 0x1.8p1 {}", "E_SYNTAX: write a decimal literal as digits, a point and digits"},
		{"x)", "data = []byte(x)", "E_TYPE: cannot convert uint64 to bytes, write Encode(x)"},
		{"who)", "data = []byte(who)", "E_TYPE: cannot convert address to bytes, write Encode(x)"},
		{"[]byte()", "data = []byte()", "E_TYPE: bytes takes 1 arguments, got 0"},
		{"[]byte(data", "data = []byte(data, data)", "E_TYPE: bytes takes 1 arguments, got 2"},
		{"[]uint8", "data = []uint8(text)", "E_SYNTAX: []uint8 is an array with a length in front of its elements: write bytes(x) or []byte(x) for the bytes of a string"},
		{"[]byte{", "b := []byte{1}\ndata = b", "E_TYPE: use bytes for a dynamic byte array"},
		{"[]byte", "if on { var b []byte; data = b }", "E_TYPE: use bytes for a dynamic byte array"},
		{"[]byte(\"a", "if on { const c = []byte(\"a\"); data = c }", "E_SYNTAX: a constant is a literal or an expression over other constants"},
		{"w {", "for i := range w { _ = i }", "E_TYPE: cannot range over uint256"},
		{"f {", "for range f {}", "E_TYPE: cannot range over ufixed64x2"},
		{"on {", "for range on {}", "E_TYPE: cannot range over bool"},
		{"wide {", "if on { const wide uint128 = 5; for range wide {} }", "E_TYPE: want a uint64 bound, got uint128"},
		{"for i, v", "for i, v := range u8 { _, _ = i, v }", "E_TYPE: an integer range has one binding"},
		{"== i", "for i := range u8 { on = x == i }", "E_TYPE: operator == on uint64 and uint8, convert the uint8 with uint64(...)"},
		{"i = 1", "for i := range u16 { i = 1 }", "E_TYPE: loop binding i cannot be assigned"},
		{"u8; i", "for i := 0; i < u8; i++ { x += i }", "E_TYPE: want uint64, got uint8, convert it with uint64(...)"},
		{"few; i", "if on { const few uint8 = 3; for i := 0; i < few; i++ { x += i } }", "E_TYPE: want a uint64 bound, got uint8"},
		{"n {", "func most[T uint64 | uint8](n T) { for range n {} }", "E_TYPE: cannot range over T: the types of its constraint are over different types, when T is uint64"},
		{"n {", "func most[T uint256 | uint512](n T) { for range n {} }", "E_TYPE: cannot range over T, when T is uint256"},
		{"5: x = 2", "switch x { case y, 5: x = 1; case 5: x = 2 }", "E_TYPE: case is repeated"},
		{"\"a\" +", "switch text { case \"ab\": x = 1; case \"a\" + \"b\": x = 2 }", "E_TYPE: case is repeated"},
		{"2 +", "switch x { case y, 5: x = 1; case 2 + 3: x = 2 }", "E_TYPE: case is repeated"},
		{"true: x = 2", "switch on { case true: x = 1; case true: x = 2 }", "E_TYPE: case is repeated"},
		{"u8", "switch x { case u8: x = 1 }", "E_TYPE: operator == on uint64 and uint8, convert the uint8 with uint64(...)"},
		{"u8", "switch 5 { case u8: x = 1 }", "E_TYPE: operator == on uint64 and uint8, convert the uint8 with uint64(...)"},
		{"1", "switch on { case 1: x = 1 }", "E_TYPE: want a bool case, got uint64, compare it as in x != 0"},
		{"x", "switch on { case x: x = 1 }", "E_TYPE: operator == on bool and uint64"},
		{"text", "switch who { case text: x = 1 }", "E_TYPE: operator == on address and string"},
		{"nope", "switch nope { case y: x = 1 }", "E_NAME: nope is not declared"},
		{"nope", "switch on { case nope: x = 1 }", "E_NAME: nope is not declared"},
		{"ErrNone", "switch x { case ErrNone: x = 1 }", "E_NAME: ErrNone is not declared"},
		{"string(\"ab\")", "switch text { case \"ab\": x = 1; case string(\"ab\"): x = 2 }", "E_TYPE: case is repeated"},
		{"x = 1", "for x = 0; x < 5; x++ { x = 1 }", "E_TYPE: loop binding x cannot be assigned"},
		{"x++ }", "for x = 0; x < 5; x++ { x++ }", "E_TYPE: loop binding x cannot be assigned"},
		{"x = 0; x < 2", "for x = 0; x < 5; x++ { for x = 0; x < 2; x++ {} }", "E_TYPE: loop binding x cannot be assigned"},
		{"u8 =", "for u8 = 0; u8 < 5; u8++ {}", "E_TYPE: a loop counts in uint64 or a type over it, not in uint8"},
		{"data =", "for data = 0; data < 5; data++ {}", "E_TYPE: a loop counts in uint64 or a type over it, not in bytes"},
		{"total =", "for total = 0; total < 5; total++ {}", "E_TYPE: total is not a variable of the function: a loop counts in one, or in a new one with :="},
		{"nope", "for nope = 0; nope < 5; nope++ {}", "E_NAME: nope is not declared: := declares a variable"},
		{"_ =", "for _ = 0; _ < 5; _++ {}", "E_NAME: a loop needs a named binding"},
		{"for p", "for p.X = 0; p.X < 5; p.X++ {}", "E_SYNTAX: a loop with an index has the form for i := start; i < bound; i += step"},
		{"for x", "for x = 0; y < 5; x++ {}", "E_SYNTAX: a loop with an index has the form for i := start; i < bound; i += step"},
		{"for x", "for x += 1; x < 5; x++ {}", "E_SYNTAX: a loop with an index has the form for i := start; i < bound; i += step"},
		{"x =", "for x = on; x < 5; x++ {}", "E_TYPE: x is uint64, not bool"},
		{"sum(pair", "func pairOf(n uint64) (uint64, uint64, bool) { return n, n, true }\nfunc sum(a, b uint64) uint64 { return a + b }\nfunc use() uint64 { return sum(pairOf(1)) }", "E_TYPE: sum takes 2 arguments, got a call with 3 results"},
		{"pairOf(1)) }", "func pairOf(n uint64) (uint64, bool) { return n, true }\nfunc sum(a, b uint64) uint64 { return a + b }\nfunc use() uint64 { return sum(pairOf(1)) }", "E_TYPE: want uint64, got bool"},
		{"sum(1, pair", "func pairOf(n uint64) (uint64, uint64) { return n, n }\nfunc sum(a, b, c uint64) uint64 { return a + b + c }\nfunc use() uint64 { return sum(1, pairOf(1)) }", "E_TYPE: sum takes 3 arguments, got 2"},
		{"sum(next", "func sum(a, b uint64) uint64 { return a + b }\nfunc use() uint64 { return sum(next(1)) }", "E_TYPE: sum takes 2 arguments, got 1"},
		{"pairOf(1)) }", "func pairOf(n uint64) (uint64, bool) { return n, true }\nfunc most[T uint64 | bool](a, b T) T { return a }\nfunc use() uint64 { return most(pairOf(1)) }", "E_TYPE: want uint64, got bool"},
		{"q.put", "func pairOf(n uint64) (uint64, uint64) { return n, n }\nfunc (p *Point) put(x, y uint64) { p.X, p.Y = x, y }\nfunc use(q Point) { q.put(pairOf(1)) }", "E_TYPE: Point.put takes 2 arguments, got 1"},
		{"5}", "a := [5]uint64{4: 1, 3: 2, 5}; _ = a", "E_TYPE: index 4 has two values"},
		{"0: 2", "a := []uint64{0: 1, 0: 2}; _ = a", "E_TYPE: index 0 has two values"},
		{"3: 1", "a := [3]uint64{3: 1, 0: 2}; _ = a", "E_TYPE: [3]uint64 literal holds 4 values, the last index is 2"},
		{"x:", "a := [3]uint64{x: 1, 0: 2}; _ = a", "E_TYPE: the index of a value in an array literal is a constant number"},
		{"> \"b", "const a = \"a\" > \"b\"", "E_TYPE: operator > is for numbers in a constant, not for bytes"},
		{"== \"b", "const a = 1 == \"b\"", "E_TYPE: operator == on number and bytes in a constant"},
		{"&& true", "const a = 1 && true", "E_TYPE: operator && on number and bool in a constant"},
		{"&& \"b", "const a = \"a\" && \"b\"", "E_TYPE: operator && on bytes and bytes in a constant"},
		{"1", "const a = !1", "E_TYPE: want bool, got uint64"},
		{"< true", "const a = false < true", "E_TYPE: operator < is for numbers in a constant, not for bool"},
		{"300", "const c uint8 = 3\nconst a = c < 300", "E_TYPE: the constant does not fit uint8"},
		{"> m", "const c uint8 = 3\nconst m uint16 = 3\nconst a = c > m", "E_TYPE: operator > on uint8 and uint16, convert it with uint8(...)"},
		{"1 <", "const a uint64 = 1 < 2", "E_TYPE: want a uint64 literal, got bool"},
		{"on &&", "if on { const a = on && true; _ = a }", "E_TYPE: on is a variable, and only constants can stand here"},
		{"min(300", "u8 = max(min(300, 400), u8)", "E_TYPE: the constant does not fit uint8"},
		{"u8)", "u8 = min(min(1, x), u8)", "E_TYPE: want uint64, got uint8, convert it with uint64(...)"},
		{"data", "data = min(1, 2)", "E_TYPE: data is bytes, not uint64, convert it with Itob(...)"},
		{"1.5", "u8 = min(min(1.5, 2), u8)", "E_TYPE: a decimal literal needs a place of a fixed-point type"},
		{"Shop{App", "func pairOf(n uint64) (uint64, uint64) { return n, n }\ntype Shop interface { Buy(a, b uint64) }\nfunc use() { Shop{ApplicationID: 7, Fee: 0}.Buy(pairOf(1)) }", "E_TYPE: Shop.Buy takes 2 arguments, got 1"},
		{"grow(data", "func grow[T any](xs []T, x T) []T { return append(xs, x) }\nfunc use(data bytes) bytes { return grow(data, 1) }", "E_TYPE: grow[byte] has no form for these types: p.go:10:51: append needs a dynamic array, got bytes: join bytes with +, or use []uint8, which is a list that grows"},
		{"cut(data", "func cut[T any](xs []T) T { _, x := Pop(xs)\nreturn x }\nfunc use(data bytes) byte { return cut(data) }", "E_TYPE: cut[byte] has no form for these types: p.go:10:41: Pop needs a dynamic array, got bytes: cut bytes with a slice, or use []uint8, which is a list that grows"},
		{"put(data", "func put[T any](xs []T, x T) []T { xs[0] = x\nreturn xs }\nfunc use(data bytes) bytes { return put(data, 1) }", "E_TYPE: put[byte] has no form for these types: p.go:10:36: bytes cannot be changed in place: use SetByte or Replace"},
		{"xs, x", "func grow[T byte | uint64](xs []T, x T) []T { return append(xs, x) }", "E_TYPE: append needs a dynamic array, got bytes: join bytes with +, or use []uint8, which is a list that grows, when T is byte"},
		{"xs[0]", "func put[T uint64 | byte](xs []T, x T) []T { xs[0] = x\nreturn xs }", "E_TYPE: bytes cannot be changed in place: use SetByte or Replace, when T is byte"},
		{"\"ab", "func size[T any](xs []T) uint64 { return len(xs) }\nfunc use() uint64 { return size(\"ab\") }", "E_TYPE: a text in quotes does not tell that T is byte: write bytes(...) around it, or size[byte](...)"},
		{"text)", "func size[T any](xs []T) uint64 { return len(xs) }\nfunc fine() uint64 { return size(bytes(\"ab\")) + size[byte](\"ab\") }\nfunc use(text string) uint64 { return size(text) }", "E_TYPE: string does not match the type of the parameter"},
		{"[]Tiny", "func size(xs []Tiny) uint64 { return len(xs) }\ntype Tiny byte", "E_TYPE: use bytes for a dynamic byte array"},
		{"size(Tiny", "func size[T any](x T) uint64 { return len([]T{x}) }\ntype Tiny byte\nfunc use() uint64 { return size(Tiny(1)) }", "E_TYPE: size[Tiny] has no form for these types: p.go:10:43: use bytes for a dynamic byte array"},
		{"[]byte", "func size(xs []byte) uint64 { return len(xs) }", "E_TYPE: use bytes for a dynamic byte array"},
		{"[]byte", "if on { data = []byte{1, 2} }", "E_TYPE: use bytes for a dynamic byte array"},
		{"[]byte{{", "func wrap[T any](x T) []T { return []T{x} }\nfunc use() { _ = [][]byte{{1}} }", "E_TYPE: use bytes for a dynamic byte array"},
		{"{1}", "func wrap[T any](x T) []bytes { return []bytes{{1}} }\nfunc use() []bytes { return wrap(byte(1)) }", "E_TYPE: bytes has no literal of this form"},
		{"+ x", "func add[T any](x []T) []T { return x + x }\nfunc use(b bytes) bytes { return add(b) }", "E_TYPE: operator + is not defined on []T"},
		// more refusals
	}, func(body string) string {
		if strings.HasPrefix(body, "func ") || strings.HasPrefix(body, "var ") || strings.HasPrefix(body, "const ") {
			return strings.Replace(strings.Replace(hinted, "%s", "", 1), "const limit", body+"\nconst limit", 1)
		}
		return strings.Replace(hinted, "%s", body, 1)
	})
}

// Each planted error in a copy of the front end is noticed.
func TestSeededLater(t *testing.T) {
	for _, c := range []struct{ name, file, old, new string }{
		{"receiver without a name that shifts the parameters", "methods.go", "\tif len(r.Names) == 0 {\n\t\treturn &ast.Ident{NamePos: r.Pos(), Name: \"_\"}", "\tif len(r.Names) == 0 {\n\t\tif len(d.Type.Params.List) > 0 && len(d.Type.Params.List[0].Names) > 0 {\n\t\t\treturn d.Type.Params.List[0].Names[0]\n\t\t}\n\t\treturn &ast.Ident{NamePos: r.Pos(), Name: \"_\"}"},
		{"receiver _ that conflicts", "unit.go", `blank := id.Name == "_"; blank`, `blank := id.Name == "_" && d.Recv == nil; blank`},
		{"first statement that runs behind the condition", "sugar.go", "\tb.push()\n\tknown := len(b.errs)\n\tb.do(s)\n", "\tb.push()\n\tknown := len(b.errs)\n\tif _, call := s.(*ast.ExprStmt); call {\n\t\treturn func() { b.do(s); b.pop() }\n\t}\n\tb.do(s)\n"},
		{"two blanks over an integer", "loop.go", "\t\tif s.Value != nil {\n\t\t\tb.fail(s.Pos(), \"E_TYPE\", \"an integer range", "\t\tif value != nil {\n\t\t\tb.fail(s.Pos(), \"E_TYPE\", \"an integer range"},
		{"sum of texts that loses its end", "decls.go", "b.sums(e, false) {\n\t\tc, _ = b.evaluate(e, \"\", -1)\n\t\tok = true\n", "b.sums(e, false) {\n\t\tif sum, more := ast.Unparen(e).(*ast.BinaryExpr); more {\n\t\t\te = sum.X\n\t\t}\n\t\tc, _ = b.evaluate(e, \"\", -1)\n\t\tok = true\n"},
		{"bound in parentheses that counts one more", "loop.go", "b.regions[loop].turns, b.regions[loop].sure = b.known(bound, t)", "b.regions[loop].turns, b.regions[loop].sure = b.known(bound, t)\n\t\t\tb.regions[loop].turns++"},
		{"bound in parentheses at run time", "innerflow.go", "\tif r.sure {", "\tif false {"},
		{"bytes in the spelling of Go with a length in front", "builtin.go", "b.reads(e, ir.Bytes)}", "b.convert(e, ir.Bytes)}"},
		{"index of a small range that is a uint64", "loop.go", "t, turns = xs.Type, most(xs.Type)", "turns = most(xs.Type)"},
		{"range over a mixed constraint", "generics.go", "return meant(under(other)) != meant(under(t)) && !u.alike(other, t)", "return false"},
		{"subject that is evaluated for each case", "sugar.go", "\t\tb.chain(s, arms, rest, v)\n", "\t\tif b.set(v, subject); true {\n\t\t\tb.chain(s, arms, rest, v)\n\t\t}\n\t\tb.expr(s.Tag)\n"},
		{"case that is unlike the subject", "sugar.go", "OpPos: e.Pos(), Op: token.EQL, Y: e}", "OpPos: e.Pos(), Op: token.NEQ, Y: e}"},
		{"repeated sum in a switch", "decls.go", "\tif !ok && b.sums(e, true) {\n\t\tc, _ = b.evaluate(e, \"\", -1)\n\t\tok = true\n\t}\n\tif ok && (flags(t)", "\tif ok && (flags(t)"},
		{"variable of a loop that the body can change", "loop.go", "held.fixed = true", "held.fixed = false"},
		{"variable of a loop that stays unset", "loop.go", "\t\tif b.do(s.Init); len(b.errs) == errs && known {", "\t\tif len(b.errs) == errs && known {"},
		{"results in the wrong order", "builtin.go", "args = append(args, b.fits(v, params[i].Type, e.Args[0]))", "args = append(args, b.fits(vs[len(vs)-1-i], params[i].Type, e.Args[0]))\n\t\t\t_ = v"},
		{"results of a generic call in the wrong order", "generics.go", "v = results[i]", "v = results[len(results)-1-i]"},
		{"indexes that are evaluated by place", "literal.go", "\tif !slices.IsSorted(at) {", "\tif slices.SortFunc(order, func(i, j int) int { return cmp.Compare(at[i], at[j]) }); false {"},
		{"constants that are not less when equal", "decls.go", "return sign <= 0", "return sign < 0"},
		{"or of constants that is and", "decls.go", "truth(x.Word|y.Word == 1", "truth(x.Word&y.Word == 1"},
		{"max of constants that is min", "arith.go", "\"max\": 1}[name]", "\"max\": -1}[name]"},
		{"name of a creation that is lost", "directive.go", "text = \"method create NoOp \" + options", "text = \"method create NoOp\""},
		{"list of T for byte that is a list", "types.go", "\t\treturn ir.Bytes // []T for T = byte", "\t\treturn u.listOf(of) // []T for T = byte"},
		{"literal of such a list that loses its places", "literal.go", "\t_, n := b.spots(e)\n\tif n == 0", "\tn := uint64(len(e.Elts))\n\tif n == 0"},
		{"append to a T that may be byte", "grow.go", "b.behind(l.of) == \"byte\"", "b.behind(l.of) == \"\""},
		// more seeds
	} {
		t.Run(c.name, func(t *testing.T) {
			planted(t, c.file, c.old, c.new, "LaterAsInGo|LaterPairs|LaterReasons|RejectLater|AcceptedInner|RejectInner|ShortDirectives")
		})
	}
}

// Truths over random constants are what the Go compiler makes of them.
func TestLaterConstants(t *testing.T) {
	for seed := range 6 {
		m := rand.New(rand.NewSource(int64(seed)))
		pick := func(list ...string) string { return list[m.Intn(len(list))] }
		var number, words, truth func(depth int) string
		number = func(depth int) string {
			if depth == 0 || m.Intn(3) == 0 {
				return pick("0", "1", "3", "7", "0x10", "1<<70", "five", "wide", "'a'")
			}
			return "(" + number(depth-1) + pick(" + ", " * ", " | ", " ^ ", " - ") + number(depth-1) + ")"
		}
		words = func(depth int) string {
			if depth == 0 || m.Intn(3) == 0 {
				return pick(`""`, `"a"`, `"ab"`, "name")
			}
			return "(" + words(depth-1) + " + " + words(depth-1) + ")"
		}
		truth = func(depth int) string {
			if depth == 0 {
				return pick("true", "false", "yes")
			}
			switch m.Intn(6) {
			case 0:
				return "!(" + truth(depth-1) + ")"
			case 1:
				return "(" + words(2) + pick(" == ", " != ") + words(2) + ")"
			case 2:
				return "(" + truth(depth-1) + pick(" && ", " || ", " == ", " != ") + truth(depth-1) + ")"
			}
			return "(" + number(2) + pick(" == ", " != ", " < ", " <= ", " > ", " >= ") + number(2) + ")"
		}
		top := "const five = 5\nconst wide = 1 << 100\nconst name = \"ab\"\nconst yes = five > 4\n"
		body, long := "", ""
		for i := range 60 {
			top += fmt.Sprintf("const t%d = %s\n", i, truth(3))
			body += fmt.Sprintf("if t%d == on { y += %d }\n", i, i+1)
		}
		files := token.NewFileSet()
		file, err := parser.ParseFile(files, "c.go", "package c\n"+top, 0)
		if err != nil {
			t.Fatal(err)
		}
		pkg, err := new(types.Config).Check("c", files, []*ast.File{file}, nil)
		if err != nil {
			t.Fatal(err)
		}
		on := 0
		for i := range 60 {
			v := constant.BoolVal(pkg.Scope().Lookup(fmt.Sprintf("t%d", i)).(*types.Const).Val())
			long += fmt.Sprintf("if %t == on { y += %d }\n", v, i+1)
			if v {
				on++
			}
		}
		if on < 10 || on > 50 {
			t.Fatalf("%d of 60 are true", on)
		}
		same(t, fmt.Sprintf("constants of seed %d", seed), methodic(top, body), methodic("", long))
	}
}
