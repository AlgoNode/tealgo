package tealtest_test

import (
	"bufio"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/tealtest"
	"github.com/google/go-dap"
)

// session drives the AVM debugger of the Algorand Foundation, version 1.0.2, as
// an editor does. That is the adapter inside version 1.1.7 of its extension.
type session struct {
	*testing.T
	in  io.Writer
	out *bufio.Reader
	seq int
}

// stop is where the debugger waits.
type stop struct {
	Reason string   // entry, step, breakpoint, exception or end
	Text   string   // of an exception
	Frames []string // the innermost first, as name file:line. Without a source only the name
}

func (s stop) String() string { return s.Reason + " " + strings.Join(s.Frames, " < ") }

// debug opens a trace below a folder with breakpoints at the given lines.
func debug(t *testing.T, folder, trace string, lines map[string][]int) (*session, []dap.Breakpoint) {
	t.Helper()
	bun, err := exec.LookPath("bun")
	if err != nil {
		t.Skip("NOT RUN: the debugger needs bun on the path")
	}
	const adapter = "@algorandfoundation/algokit-avm-debugger/dist/src/cli.js"
	modules := tools(t, "TEALGO_CLIENT_MODULES", "node_modules", adapter, "bun install --frozen-lockfile --ignore-scripts")
	cmd := exec.Command(bun, filepath.Join(modules, adapter))
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { in.Close(); cmd.Process.Kill(); cmd.Wait() })
	s := &session{T: t, in: in, out: bufio.NewReader(out)}
	s.ask("initialize", dap.InitializeRequestArguments{AdapterID: "avm", LinesStartAt1: true, ColumnsStartAt1: true, PathFormat: "path"})
	// Our extension prefers the registry of a trace too.
	sources := strings.TrimSuffix(trace, ".trace.avm.json") + ".sources.avm.json"
	if _, err := os.Stat(sources); err != nil {
		sources = filepath.Join(folder, ".algokit/sources/sources.avm.json")
	}
	s.send("launch", map[string]any{"simulateTraceFile": trace, "stopOnEntry": true, "programSourcesDescriptionFile": sources})
	s.event("initialized")
	var set []dap.Breakpoint
	for file, at := range lines {
		a := dap.SetBreakpointsArguments{Source: dap.Source{Path: file}}
		for _, line := range at {
			a.Breakpoints = append(a.Breakpoints, dap.SourceBreakpoint{Line: line})
		}
		set = append(set, s.ask("setBreakpoints", a).(*dap.SetBreakpointsResponse).Body.Breakpoints...)
	}
	s.ask("configurationDone", struct{}{})
	s.event("stopped")
	return s, set
}

func (s *session) send(command string, arguments any) int {
	s.Helper()
	s.seq++
	text, err := json.Marshal(map[string]any{"seq": s.seq, "type": "request", "command": command, "arguments": arguments})
	if err == nil {
		err = dap.WriteBaseMessage(s.in, text)
	}
	if err != nil {
		s.Fatal(err)
	}
	return s.seq
}

// next reads messages until one fits. A refusal of the adapter ends the test.
func (s *session) next(fits func(dap.Message) bool) dap.Message {
	s.Helper()
	for {
		m, err := dap.ReadProtocolMessage(s.out)
		if err != nil {
			s.Fatal(err)
		}
		switch m := m.(type) {
		case *dap.ErrorResponse:
			s.Fatalf("%s: %+v", m.Command, m.Body.Error)
		case *dap.OutputEvent:
			s.Fatal(m.Body.Output)
		}
		if fits(m) {
			return m
		}
	}
}

func (s *session) ask(command string, arguments any) dap.Message {
	s.Helper()
	seq := s.send(command, arguments)
	return s.next(func(m dap.Message) bool {
		r, ok := m.(dap.ResponseMessage)
		return ok && r.GetResponse().RequestSeq == seq
	})
}

func (s *session) event(names string) dap.Message {
	s.Helper()
	return s.next(func(m dap.Message) bool {
		e, ok := m.(dap.EventMessage)
		return ok && strings.Contains(names, e.GetEvent().Event)
	})
}

// step runs next, stepIn, stepOut, stepBack or continue and tells where that
// ends.
func (s *session) step(command string) stop {
	s.Helper()
	s.send(command, dap.NextArguments{ThreadId: 1})
	m, ok := s.event("stopped terminated").(*dap.StoppedEvent)
	if !ok {
		return stop{Reason: "end"}
	}
	at := stop{Reason: m.Body.Reason, Text: m.Body.Text}
	for _, f := range s.ask("stackTrace", dap.StackTraceArguments{ThreadId: 1}).(*dap.StackTraceResponse).Body.StackFrames {
		text := f.Name
		if f.Source != nil {
			text += fmt.Sprintf(" %s:%d", filepath.Base(f.Source.Path), f.Line)
		}
		at.Frames = append(at.Frames, text)
	}
	return at
}

// variables asks for the scopes of the innermost frame and what is in one.
func (s *session) variables(scope string, path ...string) map[string]string {
	s.Helper()
	at := 0
	for _, x := range s.ask("scopes", dap.ScopesArguments{}).(*dap.ScopesResponse).Body.Scopes {
		if strings.HasPrefix(x.Name, scope) {
			at = x.VariablesReference
		}
	}
	for {
		values := map[string]string{}
		next := 0
		for _, v := range s.ask("variables", dap.VariablesArguments{VariablesReference: at}).(*dap.VariablesResponse).Body.Variables {
			values[v.Name] = v.Value
			if len(path) > 0 && v.Name == path[0] {
				next = v.VariablesReference
			}
		}
		if len(path) == 0 {
			return values
		}
		if next == 0 {
			s.Fatalf("no %s in %v", path[0], values)
		}
		at, path = next, path[1:]
	}
}

// traced returns the traces below a folder in their order.
func traced(t *testing.T, folder string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(folder, "debug_traces", "*.trace.avm.json"))
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// lines cuts the innermost frames down to their lines, without repeats.
func lines(stops []stop) (list []string) {
	for _, s := range stops {
		at := s.Frames[0][strings.LastIndex(s.Frames[0], " ")+1:]
		if strings.Contains(at, ".go:") && (len(list) == 0 || list[len(list)-1] != at) {
			list = append(list, at)
		}
	}
	return list
}

func (s *session) walk(command string) (stops []stop) {
	s.Helper()
	for {
		at := s.step(command)
		if at.Reason == "end" {
			return stops
		}
		stops = append(stops, at)
		if at.Reason == "exception" {
			return stops
		}
		if len(stops) > 5000 {
			s.Fatal("no end")
		}
	}
}

// The same calls with every kind of build. The test knows the lines from the
// source alone.
func TestDebugger(t *testing.T) {
	for _, options := range []compiler.Options{{AVM: 13}, {AVM: 13, Plain: true}, {AVM: 14}, {AVM: 14, Plain: true}} {
		t.Run(fmt.Sprintf("%d %v", options.AVM, options.Plain), func(t *testing.T) {
			folder := t.TempDir()
			t.Setenv("TEALGO_TRACE_ALL", folder)
			node := tealtest.StartAVM(t, options.AVM)
			const file = "../docs/examples/testdata/oracle.go"
			oracle := tealtest.BuildWith(t, file, options)
			admin, other := node.Account(t, 10_000_000), node.Account(t, 10_000_000)
			app, err := node.Create(oracle, admin, "create", 100)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := app.Call(admin, "publish", 105); err != nil {
				t.Fatal(err)
			}
			_, err = app.Call(other, "publish", 106)
			if f := (*tealtest.Failure)(nil); !errors.As(err, &f) || f.Line != 18 {
				t.Fatal(err)
			}
			traces := traced(t, folder)
			if len(traces) != 3 || !strings.HasSuffix(traces[2], "-refused.trace.avm.json") {
				t.Fatal(traces) // payments run no program
			}
			full, err := filepath.Abs(file)
			if err != nil {
				t.Fatal(err)
			}

			// Breakpoints in a helper, at a call and at a comment.
			s, set := debug(t, folder, traces[1], map[string][]int{full: {18, 35, 40}})
			if len(set) != 3 || !set[0].Verified || !set[1].Verified || set[2].Verified {
				t.Errorf("%+v", set)
			}
			at := s.step("continue")
			name := fmt.Sprintf("app %d approval program", app.ID)
			if want := "breakpoint requireAdmin oracle.go:18 < " + name + " oracle.go:30 < transaction 0"; !strings.HasPrefix(at.String(), want) {
				t.Errorf("%s, want %s", at, want)
			}
			price := func() string {
				return s.variables("On-chain", "app", fmt.Sprint(app.ID), "global")["0x"+hex.EncodeToString([]byte("price"))]
			}
			if got := price(); got != "100" {
				t.Error("price", got)
			}
			if at = s.step("stepOut"); !strings.HasPrefix(at.String(), "step "+name+" oracle.go:3") {
				t.Error(at)
			}
			at = s.step("continue")
			if want := "breakpoint " + name + " oracle.go:35"; !strings.HasPrefix(at.String(), want) {
				t.Errorf("%s, want %s", at, want)
			}
			// Without the optimizer every variable has its slot, and the text of
			// the operation names it.
			state := s.variables("Program State")
			if state["pc"] == "" || state["op"] == "" || options.Plain && state["op"] != "load 0 // next" {
				t.Error(state)
			}
			if scratch := s.variables("Program State", "scratch"); options.Plain && (scratch["0"] != "105" || scratch["1"] != "100") {
				t.Error(scratch["0"], scratch["1"])
			}
			at = s.step("stepIn")
			if options.Plain {
				if want := "step distance oracle.go:22 < " + name + " oracle.go:35"; !strings.HasPrefix(at.String(), want) {
					t.Errorf("%s, want %s", at, want)
				}
				if stack := s.variables("Program State", "stack"); len(stack) != 0 {
					t.Error("stack", stack)
				}
			}
			s.ask("setBreakpoints", dap.SetBreakpointsArguments{Source: dap.Source{Path: full}, Breakpoints: []dap.SourceBreakpoint{{Line: 35}, {Line: 37}}})
			if at = s.step("continue"); !strings.Contains(at.Frames[0], "oracle.go:37") {
				t.Error("a breakpoint at a call stops once, not again behind it", at)
			}
			if got := price(); got != "105" {
				t.Error("price", got)
			}
			if at = s.step("continue"); at.Reason != "end" {
				t.Error(at)
			}

			// Every line in its order, at each stop as our own map has it.
			s, _ = debug(t, folder, traces[1], nil)
			got := strings.Join(lines(s.walk("stepIn")), " ")
			want := "oracle.go:2 oracle.go:30 oracle.go:18 oracle.go:19 oracle.go:31 oracle.go:32 oracle.go:33 oracle.go:34 oracle.go:35 oracle.go:22 oracle.go:23 oracle.go:35 oracle.go:36 oracle.go:37 oracle.go:38"
			if options.Plain && got != want {
				t.Errorf("%s\nwant %s", got, want)
			}
			if !options.Plain {
				// The optimizer puts the helpers in place of calls and drops
				// variables, but what the call does stays in its order.
				rest := got
				for _, line := range []string{"18", "31", "33", "34", "22", "35", "36", "37", "38"} {
					var ok bool
					if _, rest, ok = strings.Cut(rest+" ", "oracle.go:"+line+" "); !ok {
						t.Errorf("no line %s in its place: %s", line, got)
					}
				}
			}
			s, _ = debug(t, folder, traces[1], nil)
			for stops := s.walk("next"); len(stops) > 0; stops = stops[1:] {
				if len(stops[0].Frames) > 2 {
					t.Error("next goes into a call", stops[0])
				}
			}

			// The refused call ends at the assertion, and one can go back.
			s, _ = debug(t, folder, traces[2], nil)
			at = s.step("continue")
			if at.Reason != "exception" || !strings.Contains(at.Frames[0], "oracle.go:18") || !strings.Contains(at.Text, "assert failed") {
				t.Error(at, at.Text)
			}
			if op := s.variables("Program State")["op"]; op != "assert // admin required" {
				t.Error(op)
			}
			if at = s.step("stepBack"); at.Reason != "step" || !strings.Contains(at.Frames[0], "oracle.go:18") {
				t.Error(at)
			}
		})
	}
}

// Code in packages, of the module and of the compiler, and an error that
// several assertions log with the same instructions.
func TestDebuggerFiles(t *testing.T) {
	folder := t.TempDir()
	t.Setenv("TEALGO_TRACE_ALL", folder)
	node := tealtest.Start(t)
	user := node.Account(t, 100_000_000)
	create := must[*tealtest.App](t)
	ends := func(trace string) stop {
		t.Helper()
		s, _ := debug(t, folder, trace, nil)
		return s.step("continue")
	}

	vault := create(node.Create(tealtest.Build(t, contracts+"vault.go", nil), user, "create", 30))
	if _, err := vault.Call(node.Account(t, 1_000_000), "transfer_ownership", user.Address); err == nil {
		t.Fatal("not refused")
	}
	owner, err := filepath.Abs(contracts + "shared/owner/owner.go")
	if err != nil {
		t.Fatal(err)
	}
	s, set := debug(t, folder, traced(t, folder)[0], map[string][]int{owner: {10}})
	if at := s.step("continue"); !set[0].Verified || at.Reason != "breakpoint" || !strings.Contains(at.Frames[0], "owner.go:10") {
		t.Error(set, at)
	}
	if at := ends(traced(t, folder)[1]); at.Reason != "exception" || !strings.Contains(at.Frames[0], "owner.go:13") {
		t.Error(at)
	}

	// The file of a standard package is a copy below the folder.
	draws := create(node.Create(tealtest.Build(t, "testdata/debugged.go", nil), user, ""))
	if _, err := draws.Call(user, "third", 7); err != nil {
		t.Fatal(err)
	}
	files := traced(t, folder)
	s, _ = debug(t, folder, files[len(files)-1], nil)
	if got := strings.Join(lines(s.walk("stepIn")), " "); !strings.Contains(got, "math.go:") {
		t.Error(got)
	}

	logged := create(node.Create(tealtest.Build(t, contracts+"logged.go", nil), user, ""))
	text, err := os.ReadFile(contracts + "logged.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		method, line string
		args         []any
	}{
		{"take", "Assert(open, ErrShut)", []any{1, false}},
		{"take", "ErrZero", []any{0, true}},
		{"look", "Assert(total >= least, ErrZero)", []any{1 << 40}},
	} {
		if _, err := logged.Call(user, c.method, c.args...); err == nil {
			t.Fatal(c, "not refused")
		}
		files := traced(t, folder)
		at := ends(files[len(files)-1])
		source := string(text)
		if strings.Contains(at.Frames[0], "gate.go") {
			gate, err := os.ReadFile(contracts + "shared/gate/gate.go")
			if err != nil {
				t.Fatal(err)
			}
			source = string(gate)
		}
		var line int
		if _, err := fmt.Sscan(at.Frames[0][strings.LastIndex(at.Frames[0], ":")+1:], &line); err != nil || at.Reason != "exception" || !strings.Contains(strings.Split(source, "\n")[line-1], c.line) {
			t.Errorf("%s ends at %s, want %q: %v", c.method, at, c.line, err)
		}
	}
}

// failing is a test that fails or passes without the real one.
type failing struct {
	testing.TB
	failed bool
	last   []func()
	log    []string
}

func (f *failing) Failed() bool       { return f.failed }
func (f *failing) Cleanup(end func()) { f.last = append(f.last, end) }
func (f *failing) Logf(format string, args ...any) {
	f.log = append(f.log, fmt.Sprintf(format, args...))
}
func (f *failing) end() {
	for len(f.last) > 0 {
		end := f.last[len(f.last)-1]
		f.last = f.last[:len(f.last)-1]
		end()
	}
}

// Traces stay only for a test that fails, and nothing happens without the
// variable. Entries of other tools stay as well.
func TestTraceOfFailure(t *testing.T) {
	folder := t.TempDir()
	run := func(failed bool) *failing {
		t.Helper()
		f := &failing{TB: t, failed: failed}
		defer f.end()
		node := tealtest.Start(f)
		user := node.Account(t, 10_000_000)
		app := must[*tealtest.App](t)(node.Create(tealtest.Build(t, "../docs/examples/testdata/oracle.go", nil), user, "create", 100))
		if _, err := app.Call(user, "publish", 5); err == nil {
			t.Fatal("not refused")
		}
		return f
	}
	t.Setenv("TEALGO_TRACE_ALL", "")
	t.Setenv("TEALGO_TRACE", "")
	run(true)
	if files, _ := os.ReadDir(folder); len(files) > 0 {
		t.Fatal(files)
	}
	list := filepath.Join(folder, ".algokit/sources/sources.avm.json")
	if err := os.MkdirAll(filepath.Dir(list), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(list, []byte(`{"txn-group-sources":[{"sourcemap-location":"x.puya.map","hash":"h"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEALGO_TRACE", folder)
	if f := run(false); len(traced(t, folder)) != 0 || len(f.log) != 0 {
		t.Error(traced(t, folder), f.log)
	}
	stale := filepath.Join(folder, "debug_traces/tealtest-TestTraceOfFailure.009.trace.avm.json")
	for range 2 { // the second run replaces the files of the first
		if err := os.WriteFile(stale, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		f := run(true)
		files := traced(t, folder)
		if len(files) != 2 || len(f.log) != 1 || !strings.HasSuffix(f.log[0], files[1]) {
			t.Fatal(files, f.log)
		}
	}
	text, err := os.ReadFile(list)
	if err != nil || !strings.Contains(string(text), "x.puya.map") || strings.Count(string(text), "approval.tealgo.map") != 1 {
		t.Fatal(string(text), err)
	}
}
