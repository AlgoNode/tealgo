package compiler

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
)

// named declares ErrA to ErrE, as logged errors or without a log.
func named(logged bool) (s string) {
	for i, code := range []string{"AmtZero", "TooLate", "NotOwner", "Closed", "Paused"} {
		if logged {
			s += fmt.Sprintf("var Err%c = errors.Logged(%q, \"text of %s\")\n", 'A'+i, code, code)
		} else {
			s += fmt.Sprintf("var Err%c = errors.New(\"text of %s\")\n", 'A'+i, code)
		}
	}
	return s
}

const (
	oneError   = "Assert(x > 0, ErrA)\nLog(Itob(x))"
	fiveErrors = "Assert(x > 0, ErrA)\nAssert(y > x, ErrB)\nAssert(who == txn.Sender, ErrC)\nAssert(on, ErrD)\nAssert(small == 3, ErrE)\nLog(Itob(x))"
	fivePlaces = "Assert(x > 0, ErrA)\nAssert(y > x, ErrA)\nAssert(who == txn.Sender, ErrA)\nAssert(on, ErrA)\nAssert(small == 3, ErrA)\nLog(Itob(x))"
)

type place struct {
	PC          []int
	Start, End  int
	Message     string
	Log         string
	Places      [][2]int
	Instruction string `json:"-"`
}

// mapped reads the source map of the approval program with the listing.
func mapped(t *testing.T, a *Artifact) (list []place) {
	t.Helper()
	var m struct {
		Instructions []struct {
			place
			Line int
		}
	}
	if err := json.Unmarshal(a.Files["approval.map.json"], &m); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(a.Files["approval.teal"]), "\n")
	for _, r := range m.Instructions {
		if r.Line > 0 {
			r.Instruction = lines[r.Line-1]
		}
		list = append(list, r.place)
	}
	return list
}

// Whoever finds the program counter of a failure gets the text of the error,
// at the log as well as at the err, and every place that can have led there.
func TestLoggedMap(t *testing.T) {
	const helper = "func check(on bool) uint64 {\nif !on { panic(ErrA) }\nreturn 1\n}\n"
	const body = "n := x * 2 + check(on)\nAssert(y > n, ErrB)\nAssert(on && small == 3, ErrA)\nfor i := range 3 { Assert(data[i] != 7, ErrB) }\nswitch y {\ncase 1: panic(ErrD)\ncase 2: Assert(x == 8, ErrC)\ncase 3: panic(ErrA)\ncase 4: panic(ErrA)\n}\nLog(Itob(check(x == 5)))"
	want := map[string][]string{
		"AmtZero":  {"panic(ErrA)", "Assert(on && small == 3, ErrA)", "panic(ErrA)", "panic(ErrA)"},
		"TooLate":  {"Assert(y > n, ErrB)", "Assert(data[i] != 7, ErrB)"},
		"NotOwner": {"Assert(x == 8, ErrC)"}, "Closed": {"panic(ErrD)"},
	}
	src := contest(named(true)+helper, body)
	for _, o := range levels {
		a, err := BuildWith("p.go", []byte(src), o)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string][]string{}
		for _, r := range mapped(t, a) {
			code, ok := strings.CutPrefix(r.Message, "text of ")
			if !ok {
				if strings.HasPrefix(r.Instruction, "log") && strings.HasPrefix(src[r.Start:r.End], "Assert") {
					t.Errorf("no text at %+v", r)
				}
				continue
			}
			places := r.Places
			if places == nil {
				places = [][2]int{{r.Start, r.End}}
			}
			if len(r.Places) == 1 || places[0] != [2]int{r.Start, r.End} {
				t.Errorf("places %+v", r)
			}
			var texts []string
			for _, p := range places {
				texts = append(texts, src[p[0]:p[1]])
			}
			if !slices.Equal(texts, want[code]) {
				t.Errorf("%s at %s: %q", code, r.Instruction, texts)
			}
			got[code] = append(got[code], r.Instruction)
		}
		for code := range want {
			if !slices.Equal(got[code], []string{"log", "err"}) {
				t.Errorf("%s: %q", code, got[code])
			}
		}
		// The jumps tell which place it was. One of them can be inside the block.
		var jumps []string
		for _, r := range mapped(t, a) {
			if r.Log != "" {
				jumps = append(jumps, r.Log+" "+src[r.Start:r.End])
			}
		}
		if n := len(jumps); n < 9 {
			t.Errorf("%d jumps: %q", n, jumps)
		}
		spec, err := ClientSpec(a.Files)
		if err != nil {
			t.Fatal(err)
		}
		for code := range want {
			if strings.Count(string(spec), `"errorMessage":"text of `+code+`"`) != 2 {
				t.Errorf("%s in %s", code, spec)
			}
		}
	}
}

// Every code has one block, also for functions, packages and other names of it.
func TestLoggedShared(t *testing.T) {
	const lib = "//tealgo:package\npackage guard\nvar ErrPaused = errors.Logged(\"Paused\", \"text of Paused\")\nvar errInner = errors.Logged(\"Inner:not now\", \"inner\")\nfunc Check(on bool) { Assert(on, errInner) }\nfunc Same(on bool) { Assert(on, ErrPaused) }\n"
	src := head + "import \"example.com/m/guard\"\n" + named(true) + "var ErrAgain = errors.Logged(\"Paused\", \"text of Paused\")\nfunc two(x uint64) uint64 {\nAssert(x > 7, ErrE)\nfor i := range x { Log(Itob(i)); Assert(i < 3, ErrAgain) }\nreturn x + 1 }\n" +
		"//tealgo:method\nfunc Run(x uint64) uint64 {\nguard.Check(x > 1)\nguard.Same(x > 2)\nif x == 9 { panic(guard.ErrPaused) }\nguard.Check(x > 3)\nreturn two(x) * two(x + 1)\n}\n" + tail
	for _, o := range levels {
		o.Module = module("guard/guard.go", lib)
		a, err := BuildWith("p.go", []byte(src), o)
		if err != nil {
			t.Fatal(err)
		}
		teal := string(a.Files["approval.teal"])
		if n := strings.Count(teal, "\nlog\nerr\n"); n != 2 || !strings.Contains(teal, fmt.Sprintf("0x%x\n", "ERR:Inner:not now")) || !strings.Contains(teal, fmt.Sprintf("0x%x\n", "ERR:Paused")) {
			t.Errorf("%d blocks\n%s", n, teal)
		}
		const listed = `{"log":"ERR:Paused","message":"text of Paused","name":"ErrPaused","package":"example.com/m/guard"}`
		if m := string(member(t, a.Files["manifest.json"], "errors")); !strings.Contains(m, listed) || !strings.Contains(m, `{"log":"ERR:Inner:not now","message":"inner","name":"errInner"`) {
			t.Error(m)
		}
	}
}

// Many codes share their prefix. It never costs a call that succeeds anything.
func TestLoggedPrefix(t *testing.T) {
	size := func(n int) (int, bool) {
		names, body := "", ""
		for i := range n {
			names += fmt.Sprintf("var Err%d = errors.Logged(\"Code%02d\", \"text %d\")\n", i, i, i)
			body += fmt.Sprintf("Assert(x != %d, Err%d)\n", 200+i, i)
		}
		a, err := BuildWith("p.go", []byte(contest(names, body)), Options{AVM: 14})
		if err != nil {
			t.Fatal(err)
		}
		teal := string(a.Files["approval.teal"])
		return a.Size["approval"], strings.Contains(teal, "callsub err_\n") && strings.Contains(teal, "\nswap\nconcat\nretsub\n")
	}
	for n, want := range map[int]bool{1: false, 4: false, 5: true, 6: true, 30: true} {
		if bytes, shared := size(n); shared != want {
			t.Errorf("%d errors, %d bytes: shared %t", n, bytes, shared)
		}
	}
}

// The way to a failure counts in the reports, and an assertion that jumps does
// not hide what follows it.
func TestLoggedResources(t *testing.T) {
	type bounds struct{ Cost, Logs, LogBytes json.RawMessage }
	report := func(logged bool, top, body string) (b bounds) {
		t.Helper()
		a := mustBuild(t, contest(named(logged)+top, body))
		var m struct {
			Routes []struct {
				Signature string
				Resources bounds
			}
		}
		if err := json.Unmarshal(a.Files["manifest.json"], &m); err != nil {
			t.Fatal(err)
		}
		for _, r := range m.Routes {
			if strings.HasPrefix(r.Signature, "run(") {
				b = r.Resources
			}
		}
		return b
	}
	if b := report(true, "", "Assert(on, ErrA)"); string(b.Logs) != "1" || string(b.LogBytes) != "11" {
		t.Errorf("%s", b)
	}
	if b := report(false, "", "Assert(on, ErrA)"); b.Logs != nil {
		t.Errorf("%s", b)
	}
	// 32 logs are allowed, and the error behind them is one more.
	if b := report(true, "", "for i := range 32 { Log(Itob(i)) }\nAssert(on, ErrA)"); string(b.Logs) != "33" || string(b.LogBytes) != "267" {
		t.Errorf("%s", b)
	}
	// The error of a round comes after the logs of all rounds before.
	if b := report(true, "", "for i := range 5 { Assert(x != i, ErrA)\nLog(Itob(i)) }"); string(b.Logs) != "5" || string(b.LogBytes) != "43" {
		t.Errorf("%s", b)
	}
	// This assertion is below a limit of its own, which is not that of the loop.
	const most = "func most(x uint64, y uint64) uint64 { Assert(y < 3, ErrA); return min(x, 40) }\n"
	const loop = "s := 0\nfor i := range most(x, y) { s += i }\nfor i := 0; i < most(x, y); i++ { s += i }\nLog(Itob(s))"
	cost := func(b bounds) (n int) {
		if err := json.Unmarshal(b.Cost, &n); err != nil {
			t.Fatalf("%s", b.Cost)
		}
		return n
	}
	if a, b := cost(report(false, most, loop)), cost(report(true, most, loop)); b < a {
		t.Errorf("the bound falls from %d to %d", a, b)
	}
}

// A dispatcher of the source can answer a miss with a logged error. The faster
// lookups must not fail in another way for a short selector.
func TestLoggedMiss(t *testing.T) {
	wires, cases := "", ""
	for i := range 30 {
		wires += fmt.Sprintf("//tealgo:wire call NoOp m%d()void\n", i)
		cases += fmt.Sprintf("case Selector(\"m%d()void\"):\nLog(Itob(%d))\n", i, i)
	}
	src := "//tealgo:app\npackage c\nvar ErrNone = errors.Logged(\"None\", \"no such method\")\n//tealgo:router\n" + wires + "func Approve() bool {\nif txn.ApplicationID == 0 {\nreturn true\n}\nswitch txn.ApplicationArgs[0] {\n" +
		cases + "default:\npanic(ErrNone)\n}\nreturn true\n}\n//tealgo:clear\nfunc Clear() bool { return true }\n"
	for _, how := range Lookups {
		if _, err := BuildWith("p.go", []byte(src), Options{Lookup: how}); err != nil {
			t.Errorf("%s: %v\n%s", how, err, src)
		}
	}
}

func TestRejectLogged(t *testing.T) {
	long := strings.Repeat("a", 1021)
	for _, tc := range []struct{ id, at, top, hint string }{
		{"E_TYPE", "\"\"", "var ErrA = errors.Logged(\"\", \"a\")", "needs a code"},
		{"E_TYPE", "\":a\"", "var ErrA = errors.Logged(\":a\", \"a\")", "needs a code"},
		{"E_TYPE", "\"A:\"", "var ErrA = errors.Logged(\"A:\", \"a\")", "a colon stands only between"},
		{"E_TYPE", "\"A:b:c\"", "var ErrA = errors.Logged(\"A:b:c\", \"a\")", "a colon stands only between"},
		{"E_TYPE", "\"A b\"", "var ErrA = errors.Logged(\"A b\", \"a\")", "only the letters"},
		{"E_TYPE", "\"A-b\"", "var ErrA = errors.Logged(\"A-b\", \"a\")", "only the letters"},
		{"E_TYPE", "\"é\"", "var ErrA = errors.Logged(\"é\", \"a\")", "only the letters"},
		{"E_TYPE", "\"A\\n\"", "var ErrA = errors.Logged(\"A\\n\", \"a\")", "only the letters"},
		{"E_TYPE", "\"A:\\xff\"", "var ErrA = errors.Logged(\"A:\\xff\", \"a\")", "UTF-8"},
		{"E_TYPE", "\"" + long + "\"", "var ErrA = errors.Logged(\"" + long + "\", \"a\")", "1025 bytes with ERR:"},
		{"E_TYPE", "errors.Logged(\"A\")", "var ErrA = errors.Logged(\"A\")", "takes a code and a message"},
		{"E_TYPE", "5)", "var ErrA = errors.Logged(\"A\", 5)", "UTF-8 string"},
		{"E_NAME", "\"Zero\"", "var ErrZero = errors.Logged(\"Zero\", \"zero\")\nvar ErrA = errors.Logged(\"Zero\", \"none\")", "ErrZero has the code Zero with another text"},
		{"E_NAME", "\"Zero:b\"", "var ErrZero = errors.Logged(\"Zero:a\", \"zero\")\nvar ErrA = errors.Logged(\"Zero:b\", \"zero\")", "ErrZero has the code Zero with another text"},
		{"E_NAME", "\"Zero\"", "var ErrZero = errors.Logged(\"Zero:a\", \"zero\")\nvar ErrA = errors.Logged(\"Zero\", \"zero\")", "another text"},
		{"E_NAME", "Log(", "var ErrA = errors.Log(\"a\")", "only New and Logged"},
	} {
		src := declared(tc.top, "")
		want(t, tc.id, tc.at, src, strings.LastIndex(src, "var ErrA"))
		if _, err := Build("p.go", []byte(src)); strings.Count(reasons(err), "\n") != 1 || !strings.Contains(reasons(err), tc.hint) {
			t.Errorf("want one error with %q, got %v", tc.hint, err)
		}
	}
	mustBuild(t, declared("var ErrA = errors.Logged(\""+long[1:]+"\", \"a\")\nvar Err_b = errors.Logged(\"0_a:Zu spät, ok?\", \"\")", "Assert(on, ErrA)\npanic(Err_b)"))
	// As for other errors, it is no value and belongs to a declaration.
	const logged = "var ErrPaused = errors.Logged(\"Paused\", \"paused\")\n"
	want(t, "E_TYPE", "ErrPaused", declared(logged, "x = ErrPaused"), len(declared(logged, ""))-len(tail)-3)
	src := declared("", "panic(errors.Logged(\"A\", \"a\"))")
	want(t, "E_TYPE", "errors", src, strings.Index(src, "panic("))
	// The two packages know nothing of each other.
	options := Options{Module: module("guard/guard.go", "//tealgo:package\npackage guard\nvar ErrA = errors.Logged(\"Paused\", \"stopped\")\nfunc Check() { panic(ErrA) }\n")}
	src = head + "import \"example.com/m/guard\"\n" + logged + "//tealgo:method\nfunc Run() { guard.Check() }\n" + tail
	if _, err := BuildWith("p.go", []byte(src), options); err == nil || !strings.Contains(err.Error(), "E_NAME") || !strings.Contains(err.Error(), "the code Paused with another text") {
		t.Error(err)
	}
}

// Nobody sees the log of a clear program that fails, and a signature has none.
func TestRejectLoggedPrograms(t *testing.T) {
	const logged = "var ErrPaused = errors.Logged(\"Paused\", \"paused\")\nfunc check(on bool) { Assert(on, ErrPaused) }\nfunc stop() { panic(ErrPaused) }\nfunc deeper() { stop() }\n"
	start := head + logged + route
	for _, code := range []string{"Assert(global.Round > 5, ErrPaused)", "check(global.Round > 5)", "deeper()"} {
		src := start + "//tealgo:clear\nfunc Clear() bool {\n" + code + "\nreturn true\n}\n"
		want(t, "E_CLEAR", code, src, len(start))
		says(t, src, "fails with a logged error, and the log of a failed clear program is lost")
	}
	src := start + "//tealgo:clear\nfunc Clear() bool {\nif global.Round > 5 { panic(ErrPaused) }\nreturn true\n}\n"
	want(t, "E_CLEAR", "panic(ErrPaused)", src, len(start))
	const sign = "//tealgo:sign pay allow=close,fee,group,rekey\nfunc Run(x uint64) bool {\n"
	for _, code := range []string{"Assert(x > 5, ErrPaused)", "if x == 2 { panic(ErrPaused) }"} {
		src := "//tealgo:lsig\npackage p\nvar ErrPaused = errors.Logged(\"Paused\", \"paused\")\n" + sign + code + "\nreturn true\n}\n"
		want(t, "E_TARGET", "ErrPaused)", src, strings.Index(src, code))
		says(t, src, "a signature program has no log")
	}
	// A readonly method can log one.
	mustBuild(t, head+logged+"//tealgo:readonly\nfunc Look(x uint64) uint64 { check(x > 5); return x }\n"+tail)
}

func TestLoggedDocument(t *testing.T) {
	doc, err := os.ReadFile("../docs/TealGo.md")
	if err != nil {
		t.Fatal(err)
	}
	_, part, _ := strings.Cut(string(doc), "\n### Errors that log their code\n")
	_, part, _ = strings.Cut(part, "```go\n")
	part, _, _ = strings.Cut(part, "```")
	errors := string(member(t, mustBuild(t, head+part+tail).Files["manifest.json"], "errors"))
	for _, line := range strings.Split(part, "\n") {
		if _, log, ok := strings.Cut(line, "// logs ERR:"); ok && !strings.Contains(errors, `"log":"ERR:`+log+`"`) {
			t.Errorf("%s is not in %s", log, errors)
		}
	}
}

// Every place of a logged error is in the map, however the jumps to it are
// saved: the block can stand right behind an assertion or behind another panic.
func TestLoggedPlaces(t *testing.T) {
	bodies := []string{
		"if x == 1 { panic(ErrB) }\nif x > 5 { Log(Itob(x)); return }\nAssert(x == 2, ErrA)\npanic(ErrB)",
		"if x > 5 { Log(Itob(x)); return }\nif y > 9 { Log(Itob(y)); return }\nAssert(x == 2, ErrA)\npanic(ErrB)",
		"panic(ErrA)",
		"if on { panic(ErrA) }\npanic(ErrA)",
		"if on { panic(ErrA) } else { panic(ErrB) }",
		"switch y { case 1: panic(ErrA); case 2: panic(ErrA); default: panic(ErrB) }",
		"Assert(on, ErrA)\npanic(ErrA)",
	}
	r := rand.New(rand.NewPCG(26, 12))
	for range 60 {
		var block func(depth int) string
		block = func(depth int) (s string) {
			for range 1 + r.IntN(3) {
				err := "Err" + string(rune('A'+r.IntN(3)))
				switch k := r.IntN(8); {
				case k < 3:
					s += fmt.Sprintf("Assert(x != %d, %s)\n", r.IntN(1000), err)
				case k == 3:
					s += fmt.Sprintf("Log(Itob(x + %d))\n", r.IntN(1000))
				case depth == 0:
					s += fmt.Sprintf("if y == %d { panic(%s) }\n", r.IntN(1000), err)
				case k == 4:
					return s + fmt.Sprintf("panic(%s)\n", err)
				case k == 5:
					return s + "return\n"
				case k == 6:
					s += fmt.Sprintf("if x > %d {\n%s}\n", r.IntN(1000), block(depth-1))
				default:
					s += fmt.Sprintf("switch y {\ncase %d:\n%scase 2000:\n%s}\n", r.IntN(1000), block(depth-1), block(depth-1))
				}
			}
			return s
		}
		bodies = append(bodies, block(3))
	}
	const helper = "func deep(x uint64, y uint64, on bool) {\n"
	for i := range bodies { // also in a function of its own, which stands last
		bodies = append(bodies, helper+bodies[i]+"\n}")
	}
	for _, body := range bodies {
		src := contest(named(true), body)
		if strings.HasPrefix(body, helper) {
			src = contest(named(true)+body+"\n", "deep(x, y, on)\ndeep(y, x, on)\ndeep(x + y, x, !on)\ndeep(x, x, on)")
		}
		for _, o := range levels {
			a, err := BuildWith("p.go", []byte(src), o)
			if err != nil {
				t.Fatalf("%v\n%s", err, src)
			}
			got := map[string]bool{}
			for _, r := range mapped(t, a) {
				if strings.HasPrefix(r.Message, "text of ") && r.End == 0 {
					t.Errorf("%s has no place\n%s\n%s", r.Instruction, body, a.Files["approval.teal"])
				}
				if places := append(r.Places, [2]int{r.Start, r.End}); strings.HasPrefix(r.Message, "text of ") {
					for _, p := range places {
						got[src[p[0]:p[1]]] = true
					}
				}
			}
			for _, line := range strings.FieldsFunc(body, func(r rune) bool { return strings.ContainsRune("\n{};", r) }) {
				if line = strings.TrimSpace(line); (strings.HasPrefix(line, "Assert(") || strings.HasPrefix(line, "panic(")) && !got[line] {
					t.Errorf("%s is not in the map\n%s\n%s", line, body, a.Files["approval.teal"])
				}
			}
		}
	}
}
