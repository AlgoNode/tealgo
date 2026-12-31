package syntax

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/tamnd/gopapy/parser"
)

func TestPositions(t *testing.T) {
	const text = "\ufeffx = 'é' + y.b(1)[2] if a.b < 3 else (p or q).r\r\n\r\n    \n"
	f, err := Parse("x.py", []byte(text))
	if err != nil {
		t.Fatal(err)
	}
	value := f.Body[0].(*parser.Assign).Value.(*parser.IfExp)
	for node, want := range map[any]string{value: "'é'", value.Test: "a.b", value.OrElse: "p or", value.Body.(*parser.BinOp).Right: "y.b"} {
		if got := string(f.Text[f.Start(node):]); !strings.HasPrefix(got, want) {
			t.Errorf("%T starts at %q, want %q", node, got, want)
		}
	}
	if s := f.Span(value.Test); string(f.Text[s.Start:s.End]) != "a.b < 3 else (p or q).r" {
		t.Errorf("span %q", f.Text[s.Start:s.End])
	}
	if got := f.Line(f.lines[2]); got != 3 {
		t.Error("line", got)
	}
}

// TestKept checks that a tree does not change when another file is parsed.
func TestKept(t *testing.T) {
	a, err := Parse("a.py", []byte("def f(a: b) -> c:\n    return d + 70000000000000000000\n"))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := Parse("a.py", a.Text)
	for range 5 {
		if _, err := Parse("b.py", []byte("class X(Y):\n    z = w * 1\n")); err != nil {
			t.Fatal(err)
		}
	}
	if !reflect.DeepEqual(a.Body, b.Body) || a.Body[0].(*parser.FunctionDef).Returns.(*parser.Name).Id != "c" {
		t.Error("the tree changed")
	}
}

func TestRefused(t *testing.T) {
	for text, want := range map[string]string{
		"x = 1\ny = (2":                      "2:7",
		"x = a.if":                           "1:5: invalid syntax: if is a keyword",
		"def f(in): pass":                    "1:7: invalid syntax: in is a keyword",
		"import a.class":                     "1:8: invalid syntax: class is a keyword",
		"from x import y as def":             "1:15: invalid syntax: def is a keyword",
		"f(a=1, b)":                          "1:8: positional argument follows keyword argument",
		"def f(a=1, b): pass":                "1:12: parameter without a default follows parameter with a default",
		"x = b'a\nb'":                        "1:5: unterminated string literal",
		"class A(b=1, C): pass":              "1:14: positional argument follows",
		"x, y += 1":                          "1:1: this cannot be the target",
		"x, y: int = 1":                      "1:1",
		"  x = 1":                            "1:3",
		"# coding: latin-1\nx = 1":           "1:1: the source must be UTF-8, not latin-1",
		"#!/bin/x\n# -*- coding: cp1250 -*-": "2:1: the source must be UTF-8",
		"x = '\xff'":                         "1:1: the source is not UTF-8",
		"x = 1\ny = '\x00'":                  "2:6: the source has a zero byte",
	} {
		f, err := Parse("x.py", []byte(text))
		if err == nil {
			t.Errorf("%q was accepted", text)
			continue
		}
		at := Offset(err)
		line := f.Line(at)
		if got := fmt.Sprintf("%d:%d: %s", line, at-f.lines[line-1]+1, err); !strings.HasPrefix(got, want) {
			t.Errorf("%q: %s, want %s", text, got, want)
		}
	}
	for _, text := range []string{"# coding: UTF-8\nx = 1", "f(a=1, *b)", "x = 'a\\\nb'", "def f(a, b=1, *, c, d=2): pass", "from . import x", "match = case = type = 1"} {
		if _, err := Parse("x.py", []byte(text)); err != nil {
			t.Errorf("%q: %v", text, err)
		}
	}
}

// TestCPython compares the parser with that of CPython on the files listed in
// ALGOPY_SOURCES, and on eight broken forms of each. It is no part of the
// default tests, because it needs Python 3.14.
func TestCPython(t *testing.T) {
	list, err := os.ReadFile(os.Getenv("ALGOPY_SOURCES"))
	if err != nil {
		t.Skip("ALGOPY_SOURCES names no list of files")
	}
	files := strings.Fields(string(list))
	sound := reference(t, files)
	var trees, refused, places int
	for _, r := range sound {
		text, _ := os.ReadFile(r.File)
		f, err := Parse(r.File, text)
		if err != nil || r.Err != nil {
			refused++
			t.Logf("%s: %v, CPython %v", r.File, err, r.Err)
			continue
		}
		if parser.ASTDump(&parser.Module{Body: f.Body}, 14) != r.Dump {
			t.Errorf("%s: another tree", r.File)
		}
		trees++
		places += f.compare(t, r)
	}
	t.Logf("%d files, %d equal trees with %d positions, %d refused", len(files), trees, places, refused)

	dir := t.TempDir()
	token := regexp.MustCompile(`[A-Za-z_]\w*|\d+|[^\s\w]|\n[ ]*`)
	extra := []string{"(", ")", ":", "=", ",", "if", "def", "]", "1", "'", "in", "*", "\n    ", "return", "class", "="}
	r := rand.New(rand.NewPCG(1, 2))
	var broken []string
	for i, name := range files {
		b, _ := os.ReadFile(name)
		text := string(b)
		at := token.FindAllStringIndex(text, -1)
		if len(at) < 3 {
			continue
		}
		for k := range 8 {
			x := at[r.IntN(len(at))]
			other := extra[r.IntN(len(extra))]
			made := []string{text[:x[0]] + text[x[1]:], text[:x[1]] + " " + text[x[0]:], text[:x[0]] + other + text[x[1]:], text[:x[0]] + " " + other + " " + text[x[0]:]}[k%4]
			file := filepath.Join(dir, fmt.Sprintf("%d_%d.py", i, k))
			if err := os.WriteFile(file, []byte(made), 0o600); err != nil {
				t.Fatal(err)
			}
			broken = append(broken, file)
		}
	}
	var bad, line, missed, strict int
	reasons := map[string]int{}
	for _, r := range reference(t, broken) {
		text, _ := os.ReadFile(r.File)
		f, err := Parse(r.File, text)
		switch {
		case r.Err != nil:
			bad++
			if err == nil {
				missed++
				reasons[fmt.Sprint(r.Err[2])]++
			} else if f.Line(Offset(err)) == int(r.Err[0].(float64)) {
				line++
			}
		case err != nil:
			strict++
			t.Logf("refused only here: %v, line %d: %.300q", err, f.Line(Offset(err)), f.Text[max(0, Offset(err)-100):])
		case parser.ASTDump(&parser.Module{Body: f.Body}, 14) != r.Dump:
			t.Errorf("%s: another tree", r.File)
		}
	}
	t.Logf("%d broken files, CPython refuses %d. Accepted here %d: %v. Same line of the error %d. Refused only here %d", len(broken), bad, missed, reasons, line, strict)
}

type answer struct {
	File, Dump string
	Err        []any
	Places     []string
}

// reference asks CPython for trees and positions.
func reference(t *testing.T, files []string) (list []answer) {
	t.Helper()
	const script = `
import ast, json, sys
for f in sys.stdin.read().split("\n"):
    if f:
        try:
            tree = ast.parse(open(f, "rb").read())
        except SyntaxError as e:
            print(json.dumps({"File": f, "Err": [e.lineno or 0, e.offset, e.msg]}))
            continue
        print(json.dumps({"File": f, "Dump": ast.dump(tree), "Places": sorted(
            "%s %d %d" % (type(n).__name__, n.lineno, n.col_offset) for n in ast.walk(tree) if isinstance(n, (ast.expr, ast.stmt)))}))
`
	cmd := exec.Command("python3", "-I", "-W", "ignore", "-c", script)
	cmd.Stdin = strings.NewReader(strings.Join(files, "\n"))
	cmd.Stderr = os.Stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewReader(out)
	d := json.NewDecoder(lines)
	for {
		var a answer
		if err := d.Decode(&a); err != nil {
			if !errors.Is(err, os.ErrClosed) && len(list) != len(files) {
				t.Fatalf("%d of %d answers: %v", len(list), len(files), err)
			}
			break
		}
		list = append(list, a)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	return list
}

// compare counts the nodes that start where CPython says. Nodes behind an open
// parenthesis start later here, and those inside of an f-string are left out.
func (f *File) compare(t *testing.T, r answer) (same int) {
	here := map[string]int{}
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.Interface:
			walk(v.Elem())
		case reflect.Slice:
			for i := range v.Len() {
				walk(v.Index(i))
			}
		case reflect.Pointer:
			if v.IsNil() || v.Elem().Kind() != reflect.Struct {
				return
			}
			_, expr := v.Interface().(parser.Expr)
			_, stmt := v.Interface().(parser.Stmt)
			name := v.Elem().Type().Name()
			if expr || stmt {
				at := f.Start(v.Interface())
				line := f.Line(at)
				if name == "ExprStmt" {
					name = "Expr"
				}
				here[fmt.Sprintf("%s %d %d", name, line, at-f.lines[line-1])]++
			}
			if name == "JoinedStr" {
				return
			}
			for i := range v.Elem().NumField() {
				walk(v.Elem().Field(i))
			}
		}
	}
	walk(reflect.ValueOf(f.Body))
	var other []string
	for _, p := range r.Places {
		if here[p] > 0 {
			here[p]--
			same++
		} else {
			other = append(other, p)
		}
	}
	slices.Sort(other)
	for _, p := range other {
		differ[strings.Fields(p)[0]]++
	}
	return same
}

var differ = map[string]int{}

func TestMain(m *testing.M) {
	code := m.Run()
	if len(differ) > 0 {
		fmt.Println("other positions:", differ)
	}
	os.Exit(code)
}

// TestDeep gives the parser sources that nest. Without a limit some of them
// fill the stack, which ends the process.
func TestDeep(t *testing.T) {
	parts := map[string][3]string{
		"brackets": {"(", "1", ")"}, "lists": {"[", "1", "]"}, "calls": {"f(", "1", ")"}, "indices": {"a[", "1", "]"}, "minus": {"-", "1", ""}, "not": {"not ", "1", ""},
		"sums": {"1 + ", "1", ""}, "powers": {"1 ** ", "1", ""}, "choices": {"1 if 1 else ", "1", ""}, "lambdas": {"lambda: ", "1", ""}, "members": {"", "a", ".b"}, "sets": {"{", "1", "}"},
		"f-strings": {"f'{", "1", "}'"}, "f-strings and brackets": {"f'{(", "1", ")}'"}, "open": {"(", "1", ""}, "open strings": {"f'{", "1", ""},
	}
	for name, p := range parts {
		for _, n := range []int{300, 1100, 100_000, 400_000} {
			text := "a = 1\nx = " + strings.Repeat(p[0], n) + p[1] + strings.Repeat(p[2], n) + "\n"
			f, err := Parse("x.py", []byte(text))
			whole := !strings.HasPrefix(name, "open")
			switch {
			case n == 300 && whole && err != nil:
				t.Errorf("%s: %d: %v", name, n, err)
			case n > 300 && whole && len(text) <= Size && (err == nil || f.Line(Offset(err)) != 2 || !strings.Contains(err.Error(), "too complex")):
				t.Errorf("%s: %d: %.200v", name, n, err)
			case n > 300 && err == nil:
				t.Errorf("%s: %d: accepted", name, n)
			}
		}
	}
	blocks := func(n int) (text string) {
		for i := range n {
			text += strings.Repeat(" ", i) + "if a:\n"
		}
		return text + strings.Repeat(" ", n) + "a\n"
	}
	if _, err := Parse("x.py", []byte(blocks(90))); err != nil {
		t.Error(err)
	}
	if _, err := Parse("x.py", []byte(blocks(1100))); err == nil {
		t.Error("1100 blocks accepted")
	}
	if _, err := Parse("x.py", []byte(strings.Repeat("a = 1\n", Size/6+1))); err == nil || !strings.Contains(err.Error(), "too long") {
		t.Error("a long source:", err)
	}
	if _, err := Parse("x.py", []byte("a = ("+strings.Repeat("(1), ", 5000)+")\n")); err != nil {
		t.Error("brackets side by side:", err)
	}
}

// TestBytes has the bytes literals that Python refuses. The tree does not tell
// them from their escapes.
func TestBytes(t *testing.T) {
	for text, want := range map[string]string{
		"a = 1\nx = b'é'": "2:5", "x = b'a' b'é'": "1:10", "x = rb'é'": "1:5", "x = B\"\"\"\né\"\"\"": "1:5", "x = f'{b\"é\"!r}'": "1:",
		"x = b'\\xc3\\xa9'": "", "x = 'é'  # b'é'": "", "x = 'b\"é\"'": "", "x = f'é{b\"a\"!r}'": "", "é = b'a'": "",
	} {
		f, err := Parse("x.py", []byte(text+"\n"))
		if err != nil {
			line := f.Line(Offset(err))
			err = fmt.Errorf("%d:%d: %w", line, Offset(err)-f.lines[line-1]+1, err)
		}
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "ASCII")) {
			t.Errorf("%q: %v, want %q", text, err, want)
		}
	}
}
