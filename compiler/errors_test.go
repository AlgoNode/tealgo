package compiler

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// texts lists the messages of a program with their counters, without the places in the source.
func texts(t *testing.T, a *Artifact, program string) (list []string) {
	t.Helper()
	var m struct{ Instructions []map[string]any }
	if err := json.Unmarshal(a.Files[program+".map.json"], &m); err != nil {
		t.Fatal(err)
	}
	for _, row := range m.Instructions {
		delete(row, "start")
		delete(row, "end")
		if row["argument"] != nil {
			row["argument"] = true // also a place
		}
		text, err := json.Marshal(row)
		if err != nil {
			t.Fatal(err)
		}
		list = append(list, string(text))
	}
	return list
}

// A declared error gives the program and the source map of its text.
func TestErrorsEqualText(t *testing.T) {
	const names = "const late = \"zu spät\"\nvar ErrPaused = errors.New(\"paused\")\nvar (\nErrLate = errors.New(late)\nErrAgain = errors.New(\"paused\")\n\n// Nothing uses this one.\nErrNever = errors.New(\"never\")\n)\n"
	for _, tc := range []struct{ name, top, body, longTop, long string }{
		{"assert", names, "Assert(on, ErrPaused)", "", "Assert(on, \"paused\")"},
		{"conjunction", names, "Assert(on && x > 5, ErrLate)\nAssert(y > 1, ErrAgain)", "", "Assert(on && x > 5, \"zu spät\")\nAssert(y > 1, \"paused\")"},
		{"panic", names, "if x > 3 { panic(ErrLate) }", "", "if x > 3 { panic(\"zu spät\") }"},
		{"qualified", names, "avm.Assert(on, ErrPaused)\navm.panic(ErrPaused)", "", "Assert(on, \"paused\")\npanic(\"paused\")"},
		{"helper", names + "func f(on bool) uint64 {\nif on { return 1 }\npanic(ErrPaused)\n}", "_ = f(on)", "func f(on bool) uint64 {\nif on { return 1 }\npanic(\"paused\")\n}", "_ = f(on)"},
		{"declared later", "func f(on bool) { Assert(on, ErrLast) }\nvar ErrLast = errors.New(last)\nconst last = \"last\"", "f(on)", "func f(on bool) { Assert(on, \"last\") }", "f(on)"},
		{"empty", "var ErrNone = errors.New(\"\")", "Assert(on, ErrNone)", "", "Assert(on, \"\")"},
	} {
		short, long := declared(tc.top, tc.body), declared(tc.longTop, tc.long)
		same(t, tc.name, short, long)
		for _, o := range levels {
			a, err := BuildWith("p.go", []byte(short), o)
			if err != nil {
				t.Fatal(err)
			}
			b, err := BuildWith("p.go", []byte(long), o)
			if err != nil {
				t.Fatal(err)
			}
			if x, y := texts(t, a, "approval"), texts(t, b, "approval"); !slices.Equal(x, y) {
				t.Errorf("%s: %q\n%q", tc.name, x, y)
			}
			if strings.Contains(string(b.Files["manifest.json"]), `"errors"`) {
				t.Errorf("%s: errors in a manifest without any", tc.name)
			}
		}
	}
}

// The manifest lists every declared error. A signature program has them too.
func TestErrorsInManifest(t *testing.T) {
	const lib = "//tealgo:package\npackage guard\nvar ErrOwner = errors.New(\"owner <only>\")\nvar errInner = errors.New(\"inner\")\nfunc Check(on bool) { Assert(on, errInner) }\n"
	const names = "import \"example.com/m/guard\"\nvar ErrB = errors.New(\"b\")\nvar ErrA = errors.New(\"b\")\nvar ErrOwner = errors.New(\"unused\")\n"
	const want = `[{"message":"b","name":"ErrA"},{"message":"b","name":"ErrB"},{"message":"unused","name":"ErrOwner"},{"message":"owner <only>","name":"ErrOwner","package":"example.com/m/guard"},{"message":"inner","name":"errInner","package":"example.com/m/guard"}]`
	const code = "Assert(x > 1, ErrB)\nguard.Check(x > 2)\nif x == 9 { panic(guard.ErrOwner) }\n"
	options := Options{Module: module("guard/guard.go", lib)}
	for program, src := range map[string]string{
		"approval": head + names + "//tealgo:method\nfunc Run(x uint64) {\n" + code + "}\n" + tail,
		"program":  "//tealgo:lsig\npackage p\n" + names + "//tealgo:sign pay allow=close,fee,group,rekey\nfunc Run(x uint64) bool {\n" + code + "return true\n}\n",
	} {
		a, err := BuildWith("p.go", []byte(src), options)
		if err != nil {
			t.Fatal(err)
		}
		sameJSON(t, member(t, a.Files["manifest.json"], "errors"), want)
		if all := strings.Join(texts(t, a, program), "\n"); !strings.Contains(all, `"message":"inner"`) || !strings.Contains(all, `"message":"b"`) || !strings.Contains(all, `"message":"owner \u003conly\u003e"`) {
			t.Error(all)
		}
		if program == "approval" {
			spec, err := ClientSpec(a.Files)
			if err != nil || !strings.Contains(string(spec), `"errorMessage":"inner"`) {
				t.Errorf("%v %s", err, spec)
			}
		}
	}
}

// A declaration of the source with the name errors wins.
func TestErrorsNameIsFree(t *testing.T) {
	for _, src := range []string{
		head + "type errors struct { New uint64 }\n//tealgo:method\nfunc Run() uint64 { return errors{New: 5}.New }\n" + tail,
		head + "func errors() uint64 { return 5 }\n//tealgo:method\nfunc Run() uint64 { return errors() }\n" + tail,
		head + "type Row struct { New uint64 }\n//tealgo:method\nfunc Run(errors Row) uint64 { return errors.New }\n" + tail,
		head + "var ErrA = errors.New(\"a\")\n//tealgo:method\nfunc Run() {\nerrors := true\nAssert(errors, ErrA)\n}\n" + tail,
		head + "const errors uint64 = 5\n//tealgo:method\nfunc Run() uint64 { return errors }\n" + tail,
	} {
		mustBuild(t, src)
	}
	own := head + "func errors() uint64 { return 5 }\nvar ErrA = errors.New(\"a\")\n" + route + tail
	want(t, "E_SYNTAX", "errors.New", own, 0)
	want(t, "E_SYNTAX", "errors.New", strings.Replace(own, "var ErrA = errors.New(\"a\")", "var (\nErrA = errors.New(\"a\")\n)", 1), 0)
	// So does a package that is called errors.
	options := Options{Module: module("errors/errors.go", "//tealgo:package\npackage errors\nfunc New(n uint64) uint64 { return n + 1 }\n")}
	src := head + "import \"example.com/m/errors\"\n//tealgo:method\nfunc Run(x uint64) uint64 { return errors.New(x) }\n" + tail
	if a, err := BuildWith("p.go", []byte(src), options); err != nil || strings.Contains(string(a.Files["manifest.json"]), `"errors":`) {
		t.Error(err)
	}
}

func TestRejectErrors(t *testing.T) {
	const names = "var ErrPaused = errors.New(\"paused\")\nvar count = Global[uint64](\"c\")\nvar notes = Global[bytes](\"n\")\n"
	for _, tc := range []struct{ id, at, top, body, hint string }{
		{"E_TYPE", "ErrPaused", "", "x = ErrPaused", "a failure undoes the whole transaction group"},
		{"E_TYPE", "ErrPaused", "", "err := ErrPaused\n_ = err", "Use it in Assert or panic"},
		{"E_TYPE", "ErrPaused", "", "x = next(ErrPaused)", "no error can be returned"},
		{"E_TYPE", "ErrPaused", "", "on = ErrPaused == ErrPaused", "no value"},
		{"E_TYPE", "ErrPaused", "", "if ErrPaused != nil {}", "no value"},
		{"E_TYPE", "ErrPaused", "", "count.Set(ErrPaused)", "no value"},
		{"E_TYPE", "ErrPaused", "", "notes = ErrPaused", "no value"},
		{"E_TYPE", "ErrPaused", "", "Log(ErrPaused)", "no value"},
		{"E_TYPE", "ErrPaused", "", "data = Encode(ErrPaused)", "no value"},
		{"E_TYPE", "ErrPaused", "", "data = ErrPaused.Error()", "no value"},
		{"E_TYPE", "ErrPaused", "", "Assert(ErrPaused)", "no value"},
		{"E_TYPE", "ErrPaused", "", "ErrPaused = x", "no value"},
		{"E_TYPE", "ErrPaused", "", "x, ErrPaused = 1, 2", "no value"},
		{"E_TYPE", "ErrPaused", "", "switch x {\ncase ErrPaused:\n}", "no value"},
		{"E_NAME", "ErrPaused :=", "", "ErrPaused := x", "conflicts"},
		{"E_TYPE", "ErrPaused }", "func f() uint64 { return ErrPaused }", "", "no value"},
		{"E_TYPE", "ErrPaused }", "func f() (uint64, uint64) { return 0, ErrPaused }", "", "no value"},
		{"E_NAME", "error {", "func f() error { return ErrPaused }", "", "no error can be returned"},
		{"E_NAME", "error) {", "func f() (uint64, error) { return 1, nil }", "", "no error can be returned"},
		{"E_NAME", "error }", "type R struct { Why error }", "", "no error can be returned or stored"},
		{"E_TYPE", "errors", "", "panic(errors.New(\"x\"))", "belongs to a package declaration"},
		{"E_TYPE", "errors", "", "Assert(on, errors.New(\"x\"))", "belongs to a package declaration"},
		{"E_TYPE", "errors", "", "err := errors.New(\"x\")\n_ = err", "belongs to a package declaration"},
		{"E_TYPE", "errors", "", "on = errors.Is(x, y)", "belongs to a package declaration"},
		{"E_TYPE", "(ErrPaused)", "", "panic((ErrPaused))", ""},
		{"E_NAME", "Newf", "var ErrA = errors.Newf(\"a\")", "", "only New"},
		{"E_TYPE", "errors.New()", "var ErrA = errors.New()", "", "takes one message"},
		{"E_TYPE", "errors.New(\"a\", 1)", "var ErrA = errors.New(\"a\", 1)", "", "takes one message"},
		{"E_TYPE", "5)", "var ErrA = errors.New(5)", "", "UTF-8 string literal or constant"},
		{"E_TYPE", "\"\\xff\"", "var ErrA = errors.New(\"\\xff\")", "", "UTF-8"},
		{"E_TYPE", "ErrPaused)", "var ErrA = errors.New(ErrPaused)", "", "literal or constant"},
		{"E_TYPE", "ErrA", "var ErrA = errors.New(ErrZ)\nvar ErrZ = errors.New(\"z\")", "", "a literal or a constant"},
		{"E_NAME", "nope", "var ErrA = errors.New(nope)", "", "not declared"},
		{"E_NAME", "ErrPaused = errors.New(\"again\")", "var ErrPaused = errors.New(\"again\")", "", "already declared"},
		{"E_NAME", "ErrA = errors.New(\"b\")", "var (\nErrA = errors.New(\"a\")\nErrA = errors.New(\"b\")\n)", "", "already declared"},
		{"E_SYNTAX", "ErrA, more", "var (\nErrA, more = errors.New(\"a\"), Global[uint64](\"m\")\n)", "", "one name with one value"},
		{"E_SYNTAX", "var ()", "var ()", "", ""},
		{"E_SYNTAX", "ErrA, ErrB", "var ErrA, ErrB = errors.New(\"a\"), errors.New(\"b\")", "", "one name with one value"},
		{"E_SYNTAX", "ErrA, ErrB", "var (\nErrA, ErrB = errors.New(\"a\"), errors.New(\"b\")\n)", "", "one name with one value"},
		{"E_SYNTAX", "ErrA error", "var ErrA error = errors.New(\"a\")", "", ""},
		{"E_SYNTAX", "const ErrA", "const ErrA = errors.New(\"a\")", "", ""},
	} {
		src := declared(names+tc.top, tc.body)
		from := strings.LastIndex(src, tc.top)
		if tc.body != "" {
			from = strings.LastIndex(src, tc.body)
		}
		at := tc.at
		if at == "const ErrA" {
			at = "errors.New"
		}
		want(t, tc.id, at, src, from)
		if _, err := Build("p.go", []byte(src)); strings.Count(reasons(err), "\n") != 1 || !strings.Contains(reasons(err), tc.hint) {
			t.Errorf("want one error with %q, got %v", tc.hint, err)
		}
	}
	src := head + "import \"errors\"\nvar ErrA = errors.New(\"a\")\n" + route + tail
	want(t, "E_INPUT", "\"errors\"", src, 0)
	says(t, src, "remove this import: errors.New is built in, like txn")
	want(t, "E_INPUT", "e \"errors\"", strings.Replace(src, "import ", "import e ", 1), 0)
	want(t, "E_TYPE", "errors.New", inBody("x = errors.New(\"a\")"), 0)
}
