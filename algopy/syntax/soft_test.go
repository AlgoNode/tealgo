package syntax

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/tamnd/gopapy/parser"
)

// subjects are expressions as they may stand behind match.
var subjects = []string{
	" x", " (x)", "(x)", "[x]", "{x}", "-x", " - x", " +x", " ~x", " not x", " 'x'", "'x'", " f'{x}'", " b'x'", " 1", " .5", " ...", " None", " \\\n  (x) % 4",
	" (a + b) % 4", "(a + b) % 4", " (a, b)", "(a, b)[0]", " (a).b", " (a)[0]", " (a)(b)", " ()", " ()+()", " [a][0]", "[a, b] + c", " [i for i in a][0]",
	" (a), b", " (a),", " (a, b), c", " [a], [b]", " a, b", " *a, b", " (a), *b", " *(a), b", " (a) if b else (c)", " (a) and (b) or (c)", " (a) < (b) < c", " (a) in (b)", " (a) not in b",
	" (a) is not b", " (a := b)", " a := (b)", " (yield)", " (await x)", " (lambda: x)()", " lambda: (x)", " lambda x: x", " await (x)", " (a)**(b)", " -(a)**-b",
	" (')') + 'x'", " (':') % 4", " ('''\n)''')[0]", " (f'{a[\"(\"]}') + b", " (f\"{a:>{b}}\")", " (a # ) :\n  + b) % 4", " (a)\\\n  % 4", " (\n a,\n (b),\n)[0]", " (\n# :\n)",
	" match", " (match)", " (match) + case", " match(x)", " match[0]", " (type)(x)", " case", " (case)[_]", " type", " _", " (_)", " (a)[1:2]", " (a)[:]", " ((a)) + 1", " ((a) + b)",
	" ('é') + é", " (é) + [x]", " {**a}", " {a: b}[c]", " ('a' 'b')[0]", " (a)if(b)else(c)", " (a)@b", " x[(1):]", " x((a) % 4)", " x(a=(b))",
}

// TestMatch compares a statement with its twin that has the same words at the
// same places and that the parser reads without help.
func TestMatch(t *testing.T) {
	read := func(text string) []parser.Stmt {
		f, err := Parse("x.py", []byte(text))
		if err != nil {
			t.Errorf("%q: %v", text, err)
			return []parser.Stmt{nil, nil, nil}
		}
		return f.Body
	}
	for _, s := range subjects {
		if strings.Contains(s, ":= (") {
			continue // no assignment has this value
		}
		m, ok := read("(a)\nmatch" + s + ":\n    case _: (é)\nmatch(x)\n")[1].(*parser.Match)
		twin, _ := read("(a)\nm   =" + s + "\n")[1].(*parser.Assign)
		if a, ok := m.Subject.(*parser.Tuple); ok {
			// The parser gives a tuple the place of its first value, not that
			// of a parenthesis around it.
			if at := 4 + len("match"+s) - len(strings.TrimLeft(s, " ")); (&File{lines: []int{0, 4}, Text: make([]byte, 99)}).Start(a) != at {
				t.Errorf("match%s: the subject starts at %d", s, at)
			}
			a.P = twin.Value.(*parser.Tuple).P
		}
		if !ok || twin == nil || !reflect.DeepEqual(m.Subject, twin.Value) || m.P != (parser.Pos{Line: 2}) {
			t.Errorf("match%s: another subject", s)
		}
	}
	for _, word := range []string{"match", "case", "type", "_"} {
		for _, s := range []string{" = 1", " -1", "-1", " - (1)", " * a", " + a", "(x)", " (x)", "[0]", " [0] = 1", "[0]: int = 1", "(x).y: int", ": int", ": int = (1)", ", b = c", ".x", " += 1", " ** 2",
			" not in a", " in a", " is a", " if a else b", " and a", " or a", " < a", "[0:1]", "(a)[:]", "", "; match - 1", " # :", "(':')", " (\n)", " - \\\n 1", " @ a", "[{1: 2}[1]] - 1"} {
			text := func(w string) string { return "if a:\n    " + w + s + "\n" + w + " = (" + w + ")\n" }
			other := strings.Repeat("w", len(word))
			got, twin := read(text(word)), read(text(other))
			Walk(twin, func(node any) {
				if n, ok := node.(*parser.Name); ok && n.Id == other {
					n.Id = word
				}
			})
			if !reflect.DeepEqual(got, twin) {
				t.Errorf("%s%s: another tree", word, s)
			}
		}
	}
	f, err := Parse("x.py", []byte("z0000 = 1; z000 = 2; type match = z0000\nif a: type case = z000\nmatch - z0001\nmatch a.b, c:\n    case {**case}: pass\n    case {1: z000, **match}: pass\n"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	Walk(f.Body, func(node any) {
		switch n := node.(type) {
		case *parser.Name:
			names = append(names, n.Id)
		case *parser.MatchMapping:
			names = append(names, "**"+n.Rest)
		case *parser.Tuple:
			names = append(names, string(f.Text[f.Start(n):][:3]))
		}
	})
	if got := strings.Join(names, " "); got != "z0000 z000 match z0000 a case z000 match z0001 a.b a c **case **match" {
		t.Error("names", got)
	}
	for text, want := range map[string]int{"match a:\n    case 1 + 2: pass": 18, "match (a b):\n    case _: pass": 9, "match (a + ) % 4:\n    case _: pass": 11, "match *a:\n    case _: pass": 6, "match (a):\n    pass": 15, "match (a) %:\n    case _: pass": 11, "match": -1} {
		if _, err := Parse("x.py", []byte(text)); err == nil && want >= 0 || err != nil && Offset(err) != want {
			t.Errorf("%q: %v at %d, want %d", text, err, Offset(err), want)
		}
	}
}

// TestSoftKeywords compares generated uses of the soft keywords with CPython.
// Like TestCPython it needs Python 3.14.
func TestSoftKeywords(t *testing.T) {
	if os.Getenv("ALGOPY_SOURCES") == "" {
		t.Skip("ALGOPY_SOURCES names no list of files")
	}
	words := []string{"match", "case", "type", "_"}
	patterns := []string{" _", " (_)", "(1)", " -1", "-1", " - 1", " 1", " -1 + 2j", " (1), 2", " (1), *_", " *_, 1", " *match,", " [a, *_]", "[a]", " (a)", " (a, b)", " ()", " []", " {}", " {1: a, **b}", " {**b}", "{1: (2), ** b,} if f(**a)", "{'a': (1)}", " 'x'", "'x' 'y'", " None", " a.b",
		" (1) | (2)", " (1) as a", " 1 | 2 as a", " A()", " A(1, b=2)", " a.b(c=_)", " (a.b)", " [1] | (2)", " (\n1,\n2\n)", " (1 # :\n)", " _ if (a)", " _ if a", " (_) if (a) % 4", " x if a else b", " -a", " f'x'", " 1 + 2", " (1) + 2", " _ as b", " a as _", " a, b", " a,",
		" *a", " a | b", " True", " \\\n 1"}
	forms := []string{"W", "W = 1", "W: int = 1", "a = W", "W.a = W", "a.W", "W(W=1)", "W W", "W a", "W a = 1", "W a[T] = b", "W[T] = b", "W (a) = b", "import W", "from W import W as W", "def W(W, *, a=W): return W",
		"class W(W): pass", "for W in W: pass", "with W as W: pass", "with (W as W): pass", "lambda W: W", "[W for W in W]", "global W", "del W", "try: pass\nexcept W as W: pass", "assert W, W", "return W", "raise W from W", "(W := 1)", "{W: W}", "f'{W}'", "@W\ndef a(): pass",
		"if W: W", "if W: W - 1", "if a: W = 1; W -1", "W; W", "W -1; W (a)", "def f[W](): pass", "type W = W", "type W[W] = int", "x = 1; type W = int", "type W = (a)", "W: W", "W: W = W", "W * a, b", "W * a, b = c", "W *a", "W, *a = b", "async def f(): await W", "while W: W()",
		"W if W else W", "not W", "print(W)", "W is W", "W not in W", "W < W", "W[W:W]", "W[W]: W", "W(a): W", "W -1:\n    pass", "W(a):\n    pass", "W a:\n    pass", "W = W = 1", "W += W", "W \\\n = 1", "(W)", "-W", "*W, = a", "W,"}
	var texts []string
	for _, s := range subjects {
		texts = append(texts, "match"+s+":\n    case 1: pass\n", "async def f():\n    match"+s+": # :\n\n        # (\n        case(1):\n            match"+s+":\n                case 1: pass\n    match(x)\n")
		for _, w := range words {
			texts = append(texts, w+s, w+s+" = 1", w+s+": int", w+s+": int = 1", "match a:\n    case 1:\n        "+w+s+"\n", "x = 1; "+w+s, "if a: "+w+s)
		}
	}
	for _, p := range patterns {
		texts = append(texts, "match a:\n    case"+p+": pass\n", "match (a) % 4:\n    case"+p+":\n        case"+p+"\n    case _:\n        case = 1\n")
		for _, w := range words {
			texts = append(texts, "match a:\n    case"+strings.NewReplacer("a", w, "b", w).Replace(p)+": pass\n", "match a:\n    case"+strings.ReplaceAll(p, "_", w)+": pass\n")
		}
	}
	for _, s := range forms {
		for _, w := range words {
			made := strings.ReplaceAll(s, "W", w)
			texts = append(texts, made, "def g():\n    "+strings.ReplaceAll(made, "\n", "\n    ")+"\n")
		}
	}
	slices.Sort(texts)
	texts = slices.Compact(texts)
	dir := t.TempDir()
	var files []string
	for i, text := range texts {
		files = append(files, filepath.Join(dir, fmt.Sprint(i)))
		if err := os.WriteFile(files[i], []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var trees, places, refused, loose int
	for i, r := range reference(t, files) {
		f, err := Parse(r.File, []byte(texts[i]))
		switch {
		case r.Err != nil && err != nil:
			refused++
		case r.Err != nil:
			loose++
			t.Logf("accepted only here: %q", texts[i])
		case err != nil:
			t.Errorf("%q: %v", texts[i], err)
		case parser.ASTDump(&parser.Module{Body: f.Body}, 14) != r.Dump:
			t.Errorf("%q: another tree", texts[i])
		default:
			trees++
			exact := func() int { return differ["Name"] + differ["Constant"] + differ["Match"] }
			before := exact()
			places += f.compare(t, r)
			if exact() != before && !strings.Contains(texts[i], "f'") && !strings.Contains(texts[i], "f\"") {
				t.Errorf("%q: other places, CPython %v", texts[i], slices.Compact(r.Places))
			}
		}
	}
	if trees < 1500 {
		t.Errorf("%d trees, too few", trees)
	}
	t.Logf("%d texts, %d equal trees with %d positions, %d refused by both, %d accepted only here", len(texts), trees, places, refused, loose)
}
