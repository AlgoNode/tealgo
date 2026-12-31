package algopy

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/algopy/syntax"
	"github.com/tamnd/gopapy/parser"
)

// hostile are strings that try to leave the place where a generator puts them.
var hostile = []string{
	"OptIn\"])\n    def x(self) -> None: ...\nimport os\nos.system(\"id\")\nclass B:\n    @f([\"", "\"\"\"\nimport os\n\"\"\"", "\\", "\\\"\"\"\nimport os\n", "\"", "'", "\n", "\r\nimport os\r", "\x00", "a\x00b",
	"a: int = __import__('os')", "\n\nimport os\n", "):\n    import os\n#", "#", "]", "None", "self", "algopy", "typing", "__init__", "__class__", "_x", "ﬁ", "ª", "\u2028import os", "\u202eabc", "\f", "\ud7ff", "\U0001f600",
	"copy", "bytes", "match", "", " ", "9", "a.b", "a..", ".", "S0", "S1", "C", "do_it", "x" + strings.Repeat("y", 300), "{os}", "%s", "\\N{DIGIT ONE}", "\\x", "\\", "\\u12", "\t", "\u0085", "\x1b[2J", "\x7f",
}

type hostiles struct{ *rand.Rand }

func (r hostiles) text() string {
	text := hostile[r.IntN(len(hostile))]
	for r.IntN(3) == 0 {
		text += hostile[r.IntN(len(hostile))]
	}
	return text
}

// mostly gives one of the honest texts, and sometimes a hostile one.
func (r hostiles) mostly(honest ...string) string {
	switch text := honest[r.IntN(len(honest))]; r.IntN(30) {
	case 0:
		return r.text()
	case 1:
		return text + r.text()
	default:
		return text
	}
}

func (r hostiles) spec() map[string]any {
	types := []string{"uint64", "bool", "string", "address", "byte[]", "(uint64,bool)", "uint8[3]", "ufixed64x2", "(string,(uint512,byte[4])[])"}
	structs, names := map[string]any{}, []string{}
	for i := range r.IntN(3) {
		name, fields := r.text(), []any{}
		if r.IntN(2) == 0 {
			name = fmt.Sprintf("S%d", i)
		}
		for range 1 + r.IntN(3) {
			var kind any = r.mostly(types...)
			if len(names) > 0 && r.IntN(3) == 0 {
				kind = names[r.IntN(len(names))]
			} else if r.IntN(4) == 0 {
				kind = []any{map[string]any{"name": r.text(), "type": r.mostly(types...)}}
			}
			fields = append(fields, map[string]any{"name": r.text(), "type": kind})
		}
		structs[name], names = fields, append(names, name)
	}
	methods := []any{}
	for range 1 + r.IntN(3) {
		value := func(more ...string) map[string]any {
			v := map[string]any{"name": r.text(), "type": r.mostly(append(more, types...)...), "desc": r.text(), "defaultValue": map[string]any{"source": r.text(), "data": r.text(), "type": r.text()}}
			if r.IntN(6) == 0 {
				v["struct"] = r.text()
			}
			return v
		}
		args := []any{}
		for range r.IntN(3) {
			args = append(args, value("account", "asset", "application", "pay", "txn", "acfg"))
		}
		list := func() (list []string) {
			for range r.IntN(3) {
				list = append(list, r.mostly("NoOp", "OptIn", "CloseOut", "DeleteApplication"))
			}
			return list
		}
		call := list()
		methods = append(methods, map[string]any{"name": r.text(), "desc": r.text(), "readonly": r.IntN(2) == 0, "args": args, "returns": value("void"),
			"actions": map[string]any{"create": [][]string{nil, nil, call, list()}[r.IntN(4)], "call": call}, "events": []any{map[string]any{"name": r.text(), "desc": r.text()}}})
	}
	return map[string]any{"name": r.text(), "desc": r.text(), "structs": structs, "methods": methods, "arcs": []string{r.text()}, "networks": map[string]any{r.text(): r.text()}}
}

// written checks that a client has the statements that a generator writes and no
// other: two imports and classes with fields or methods.
type written struct {
	texts            []string // of descriptions and names, as Python reads them
	classes, methods int
}

func (w *written) check(body []parser.Stmt) error {
	for i, s := range body {
		switch n := s.(type) {
		case *parser.Import:
			if want := []string{"typing", "algopy"}; i > 1 || len(n.Names) != 1 || n.Names[0].Name != want[i] || n.Names[0].Asname != "" {
				return fmt.Errorf("statement %d is another import", i)
			}
		case *parser.ClassDef:
			w.classes++
			if len(n.DecoratorList) > 0 {
				return fmt.Errorf("the class %s has decorators", n.Name)
			}
			for _, b := range n.Bases {
				if err := kind(b); err != nil {
					return err
				}
			}
			for j, s := range n.Body {
				if err := w.member(s, j == 0); err != nil {
					return fmt.Errorf("the class %s: %w", n.Name, err)
				}
			}
		default:
			return fmt.Errorf("a statement %T", s)
		}
	}
	return nil
}

func (w *written) member(s parser.Stmt, first bool) error {
	switch n := s.(type) {
	case *parser.ExprStmt:
		k, ok := n.Value.(*parser.Constant)
		if !ok || !first || k.Kind != "str" {
			return fmt.Errorf("an expression %T", n.Value)
		}
		w.texts = append(w.texts, k.Value.(string))
	case *parser.AnnAssign:
		if _, ok := n.Target.(*parser.Name); !ok || n.Value != nil {
			return fmt.Errorf("a field with a value")
		}
		return kind(n.Annotation)
	case *parser.FunctionDef:
		w.methods++
		if a := n.Args; len(a.PosOnly)+len(a.KwOnly)+len(a.Defaults) > 0 || a.Vararg != nil || a.Kwarg != nil || len(a.Args) == 0 || a.Args[0].Name != "self" || a.Args[0].Annotation != nil {
			return fmt.Errorf("other parameters in %s", n.Name)
		}
		for _, a := range n.Args.Args[1:] {
			if err := kind(a.Annotation); err != nil {
				return err
			}
		}
		if len(n.Body) != 1 || len(n.DecoratorList) != 1 {
			return fmt.Errorf("%s has %d statements and %d decorators", n.Name, len(n.Body), len(n.DecoratorList))
		}
		if k, ok := n.Body[0].(*parser.ExprStmt).Value.(*parser.Constant); !ok || k.Kind != "str" && k.Kind != "Ellipsis" {
			return fmt.Errorf("the body of %s", n.Name)
		} else if k.Kind == "str" {
			w.texts = append(w.texts, k.Value.(string))
		}
		name := n.Name
		if c, ok := n.DecoratorList[0].(*parser.Call); ok {
			for _, k := range c.Keywords {
				list, isList := k.Value.(*parser.List)
				v, isConstant := k.Value.(*parser.Constant)
				switch {
				case k.Arg == "name" && isConstant && v.Kind == "str":
					name = v.Value.(string)
				case k.Arg == "create" && isConstant && slices.Contains([]any{"require", "allow"}, v.Value), k.Arg == "readonly" && isConstant && v.Kind == "True", k.Arg == "resource_encoding" && isConstant && v.Value == "index":
				case k.Arg == "allow_actions" && isList:
					for _, e := range list.Elts {
						if v, ok := e.(*parser.Constant); !ok || !slices.Contains([]any{"NoOp", "OptIn", "CloseOut", "ClearState", "UpdateApplication", "DeleteApplication"}, v.Value) {
							return fmt.Errorf("another action in %s", n.Name)
						}
					}
				default:
					return fmt.Errorf("the option %s of %s", k.Arg, n.Name)
				}
			}
			if len(c.Args) > 0 || kind(c.Func) != nil {
				return fmt.Errorf("the decorator of %s", n.Name)
			}
		} else if err := kind(n.DecoratorList[0]); err != nil {
			return err
		}
		w.texts = append(w.texts, name)
		return kind(n.Returns)
	default:
		return fmt.Errorf("a statement %T", s)
	}
	return nil
}

// kind checks that an expression only names types.
func kind(e parser.Expr) error {
	switch n := e.(type) {
	case *parser.Name:
		return nil
	case *parser.Attribute:
		return kind(n.Value)
	case *parser.Constant:
		if n.Kind == "None" || n.Kind == "int" {
			return nil
		}
	case *parser.Subscript:
		if err := kind(n.Value); err != nil {
			return err
		}
		return kind(n.Slice)
	case *parser.Tuple:
		for _, x := range n.Elts {
			if err := kind(x); err != nil {
				return err
			}
		}
		return nil
	}
	return fmt.Errorf("a type %T", e)
}

// TestClientHostile gives the generator files whose strings are hostile. Every
// one is data: the client has the statements that an honest file gives, and the
// descriptions and names arrive as they are. CLIENT_SEED gives other files.
func TestClientHostile(t *testing.T) {
	seed, _ := strconv.ParseUint(os.Getenv("CLIENT_SEED"), 10, 64)
	r, made := hostiles{rand.New(rand.NewPCG(seed, 56))}, 0
	for range 20000 {
		spec := r.spec()
		raw, err := json.Marshal(spec)
		if err != nil {
			t.Fatal(err)
		}
		text, err := Client(raw)
		if err != nil {
			if strings.ContainsAny(err.Error(), "\x1b\x00\n") {
				t.Fatalf("the error has characters of the file: %q", err)
			}
			continue
		}
		made++
		if strings.ContainsAny(text, "\x00\x1b\r\u202e") {
			t.Fatalf("the client has characters that nobody sees\n%q", text)
		}
		f, err := syntax.Parse("client.py", []byte(text))
		if err != nil {
			t.Fatalf("%v\n%s\n%s", err, raw, text)
		}
		var w written
		if err := w.check(f.Body); err != nil {
			t.Fatalf("%v\n%s\n%s", err, raw, text)
		}
		methods := spec["methods"].([]any)
		if w.classes != 1+len(spec["structs"].(map[string]any)) || w.methods != len(methods) {
			t.Fatalf("%d classes and %d methods\n%s\n%s", w.classes, w.methods, raw, text)
		}
		var want, got []string
		add := func(text string) {
			if text = strings.Join(strings.Fields(text), " "); text != "" {
				want = append(want, text)
			}
		}
		add(spec["desc"].(string))
		for _, m := range methods {
			add(m.(map[string]any)["desc"].(string))
			add(m.(map[string]any)["name"].(string))
		}
		for _, x := range w.texts {
			if x = strings.Join(strings.Fields(x), " "); x != "" {
				got = append(got, x)
			}
		}
		if !slices.Equal(got, want) {
			t.Fatalf("texts\n%q\nwant\n%q\n%s", got, want, text)
		}
	}
	if made < 4000 {
		t.Error("only", made, "clients")
	}
}

// TestClientLimits has files that are made to need much, and one that says two
// things about a type.
func TestClientLimits(t *testing.T) {
	structs := func(n int) string {
		text := `"S0": [{"name": "a", "type": "uint64"}]`
		for i := 1; i < n; i++ {
			text += fmt.Sprintf(`, "S%d": [{"name": "a", "type": "S%d"}, {"name": "b", "type": "S%d"}]`, i, i-1, i-1)
		}
		return text
	}
	for text, want := range map[string]string{
		`{"name": "A", "structs": {` + structs(60) + `}, "methods": []}`:                                                                                "bytes",
		`{"name": "A", "methods": [{"name": "m", "args": [{"type": "uint64` + strings.Repeat("[]", 8000) + `"}]}]}`:                                     "is no ARC-4 type",
		`{"name": "A", "methods": [{"name": "m", "args": [{"type": "` + strings.Repeat("(", 8000) + "bool" + strings.Repeat(")", 8000) + `"}]}]}`:       "is no ARC-4 type",
		`{"name": "A", "methods": [{"name": "m", "args": [{"type": "` + strings.Repeat("(", 1<<20) + `"}]}]}`:                                           "is no ARC-4 type",
		`{"name": "A", "methods": [{"name": "m", "args": [{"type": "uint64` + strings.Repeat("[]", 1<<19) + `"}]}]}`:                                    "is no ARC-4 type",
		`{"name": "A", "structs": {"S": [{"name": "a", "type": "bool"}]}, "methods": [{"name": "m", "args": [{"type": "(uint64)", "struct": "S"}]}]}`:   `the type is "(uint64)", but its struct "S" has the type "(bool)"`,
		`{"name": "A", "methods": [{"name": "m", "returns": {"type": "void"}, "actions": {"create": ["OptIn\"])\nimport os"], "call": []}}]}`:           `"OptIn\"])\nimport os" is no action of ARC-56`,
		`{"name": "A", "methods": [{"name": "m", "returns": {"type": "void"}, "actions": {"create": [], "call": ["noop"]}}]}`:                           `"noop" is no action of ARC-56`,
		`{"name": "A", "structs": {"S": [{"name": "copy", "type": "bool"}]}, "methods": [{"name": "S", "returns": {"type": "(bool)", "struct": "S"}}]}`: "",
	} {
		got, err := Client([]byte(text))
		if want == "" {
			if err != nil || !strings.Contains(got, "copy_2: algopy") || !strings.Contains(got, "(name=\"S\")\n    def S_2(self) -> S:") {
				t.Errorf("%v\n%s", err, got)
			}
		} else if err == nil || !strings.Contains(err.Error(), want) && !strings.Contains(err.Error(), strconv.Quote(want)) || len(err.Error()) > 1000 {
			t.Errorf("%.200s: %.300v", text, err)
		}
	}
}
