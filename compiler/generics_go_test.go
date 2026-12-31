package compiler

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"regexp"
	"strings"
	"testing"
)

// goNames gives the type checker of Go the types that TealGo has and Go has
// not. A number needs its own name and no arithmetic of its width. Bytes are
// comparable here and take texts in quotes, so they are a type over string.
const goNames = "package p\ntype uint128 = uint\ntype uint256 = uintptr\ntype biguint = int64\ntype bytes string\ntype address [32]byte\n" +
	"func Itob(n uint64) bytes { return \"\" }\nfunc Big(n uint64) biguint { return 0 }\nfunc Zero() (a address) { return }\nfunc Assert(ok bool, why ...string) {}\n"

const goKinds = "type State uint64\ntype Small uint8\ntype Flag bool\ntype Name string\ntype Note bytes\ntype Who address\ntype Row [3]uint64\ntype Rows []uint64\n" +
	"type Pos struct { A uint64; B bool }\ntype Dot struct { A uint64; B bool }\n"

// A generic function builds here if the type checker of Go takes its
// declaration. That is tried for each kind of constraint with everything that
// can stand in a body.
func TestGenericsAsInGo(t *testing.T) {
	type kind struct{ limit, of string } // and the type that K stands for
	kinds := []kind{
		{"bool", "bool"}, {"Flag", "Flag"}, {"Flag", "bool"}, {"~bool", "bool"}, {"~bool", "Flag"}, {"bool | Flag", "bool"},
		{"uint64", "uint64"}, {"State", "State"}, {"State", "uint64"}, {"~uint64", "uint64"}, {"uint64 | State", "uint64"}, {"uint64 | uint8", "uint64"}, {"~uint64 | ~uint8", "uint64"},
		{"uint8", "uint8"}, {"byte", "uint8"}, {"Small", "uint8"}, {"uint16", "uint16"}, {"uint128", "uint128"}, {"uint256", "uint256"}, {"~uint256", "uint256"}, {"uint64 | uint256", "uint256"},
		{"string", "string"}, {"Name", "Name"}, {"Name", "string"}, {"~string", "string"}, {"string | Name", "string"},
		{"bytes", "bytes"}, {"Note", "Note"}, {"Note", "bytes"}, {"bytes | Note", "bytes"},
		{"address", "address"}, {"Who", "Who"}, {"Who", "address"}, {"address | Who", "address"},
		{"biguint", "biguint"}, {"uint64 | biguint", "uint64"}, {"uint64 | bool", "uint64"}, {"uint64 | bool", "bool"}, {"bool | string", "string"}, {"uint64 | address | bytes", "bytes"},
		{"[3]uint64", "[3]uint64"}, {"[3]uint64", "Row"}, {"Row", "Row"}, {"Row", "[3]uint64"}, {"Row | [3]uint64", "[3]uint64"}, {"[3]uint64 | [4]uint64", "[3]uint64"},
		{"[]uint64", "[]uint64"}, {"Rows", "Rows"}, {"Rows", "[]uint64"}, {"[]uint64 | [3]uint64", "[]uint64"}, {"[]State", "[]State"}, {"[2]Pos", "[2]Pos"}, {"uint64 | [3]uint64", "uint64"}, {"uint64 | [3]uint64", "[3]uint64"},
		{"Pos", "Pos"}, {"Pos", "Dot"}, {"Pos | Dot", "Pos"}, {"Pos | uint64", "Pos"}, {"Pos | [3]uint64", "Pos"},
		{"any", "uint64"}, {"any", "Pos"}, {"comparable", "uint64"}, {"comparable", "address"},
	}
	// T is the type parameter, U another one with the same constraint, K the type.
	bodies := []string{
		"K { return a }", "T { return k }", "U { return a }", "T { return T(k) }", "K { return K(a) }", "U { return U(a) }", "(T, K) { return a, k }", "(T, K) { return k, a }",
		"{ var x T = k; _ = x }", "{ var x K = a; _ = x }", "{ a = k }", "{ k = a }", "{ u = a }", "{ a, k = k, a }", "{ a = b; _ = a }", "{ x := a; x = k; _ = x }", "{ x := k; x = a; _ = x }",
		"bool { return a == b }", "bool { return a != k }", "bool { return k == a }", "bool { return a == u }", "T { return a == b }", "{ a = a == b }", "{ var x T = 1 == 2; _ = x }",
		"bool { return a < b }", "bool { return a < k }", "bool { return k >= a }", "T { return a + b }", "T { return a + k }", "T { return k + a }", "K { return a + b }", "T { return a - b }", "T { return a / b }",
		"T { return a & b }", "T { return a | k }", "T { return ^a }", "K { return ^a }", "T { return a << 1 }", "K { return a >> 1 }", "uint64 { return 1 << a }",
		"{ a += b }", "{ a += k }", "{ k += a }", "{ a |= k }", "{ a++ }", "{ a += 1 }", "T { return a + 1 }", "T { return 1 + a }", "T { return 3 }", "T { return 300 }", "{ var x T = 1; _ = x }", "bool { return a > 7 }", "bool { return 0 == a }",
		"T { return !a }", "K { return !a }", "T { return a && b }", "T { return a && k }", "K { return k || a }", "T { return a && true }", "T { return a || b == a }", "bool { return a || true }", "bool { return a && b }", "T { return true }", "{ a = false }",
		"{ if a { k = k } }", "{ if !a { } }", "{ if a && b { } }", "{ if a && k { } }", "{ for a { return } }", "{ if a == true { } }",
		"T { return \"ab\" }", "{ a = \"\" }", "T { return a + \"b\" }", "bool { return a == \"b\" }", "{ a += \"x\" }", "K { return a + \"b\" }",
		"uint64 { return uint64(len(a)) }", "uint64 { return a[0] }", "byte { return a[0] }", "T { return a[1:] }", "K { return a[1:] }", "{ a[0] = 1 }", "{ k[0] = 1; a = k }", "T { return append(a, 1) }", "K { return append(a, 1) }", "T { return append(a, a...) }", "T { return append(a, k...) }", "K { return append(k, a...) }",
		"{ for i := range a { _ = i } }", "{ for i, v := range a { _, _ = i, v } }", "{ for i := range a { a = i } }", "{ for i := range a { k = i } }", "{ for i := range k { a = i } }",
		"T { return T{1, 2, 3} }", "K { return T{1, 2, 3} }", "T { return K{1, 2, 3} }", "T { return T{} }", "T { return K{} }", "T { return T{A: 1} }", "T { return K{A: 1} }", "K { return T{A: 1} }", "uint64 { return a.A }", "{ a.A = 1 }",
		"{ switch a { case b: } }", "{ switch a { case k: } }", "{ switch k { case a: } }", "{ switch a { case 1, 2: } }", "{ switch a { case \"x\": } }", "{ switch { case a: } }",
		"T { return min(a, b) }", "T { return max(a, k) }", "K { return min(a, b) }", "T { return min(a, 1) }", "T { return max(1, a, b) }",
		"{ takes(a) }", "{ takes(K(a)) }", "T { return gives() }", "T { return T(gives()) }", "K { return same(a) }", "T { return same(a) }", "T { return same(k) }", "T { return same[T](k) }", "K { return same[K](a) }", "T { return like(a) }", "K { return like(a) }", "T { return first(a, k) }", "T { return first(a, b) }",
		"[2]K { return [2]K{a, k} }", "[2]T { return [2]T{a, k} }", "[2]K { return [2]T{a, b} }", "[2]T { return [2]T{a, b} }", "[]T { return append([]T{a}, k) }", "[]T { return []T{} }", "[]K { return []T{a} }", "{ var l [2]T; l[0] = k; _ = l }", "{ var l [2]T; k = l[0] }", "{ for _, v := range [2]T{a, b} { k = v } }",
		"Held { return Held{a} }", "Held { return Held{K(a)} }", "bool { return [2]T{a, b} == [2]T{b, a} }",
		"{ const c T = 1 }", "{ const c = T(1); a = c }", "{ var l [T(2)]uint64; _ = l }", "{ var l [len(a)]uint64; _ = l }", "{ switch { case a, !b: } }", "{ switch { case a == b, bool(a): } }", "{ const c = 5; a = c }", "{ const c K = 1; a = c }", "{ x, y := two(); a = x; _ = y }", "(K, K) { return pair(a) }", "(T, T) { return pair(a) }", "T { x := func() T { return a }; return x() }",
		"{ var x T; k = x }", "T { var x K; return x }", "(r T) { r = k; return }", "(r K) { r = a; return }", "K { return K(T(k)) }", "bool { return K(a) == k }", "bool { return a == T(k) }",
		"bytes { return Itob(a) }", "bytes { return Itob(uint64(a)) }", "uint64 { return uint64(a) }", "bytes { return bytes(a) }", "string { return string(a) }", "bool { return bool(a) }", "T { return T(1) }", "T { return T(true) }", "T { return T(\"a\") }", "T { return T(a) }", "State { return State(a) }", "Flag { return Flag(a) }", "Name { return Name(a) }", "Dot { return Dot(a) }", "Row { return Row(a) }",
	}
	whole := regexp.MustCompile(`\bK\b`)
	build := func(text string) error {
		_, err := BuildWith("p.go", []byte(head+text+"//tealgo:method\nfunc Run() {}\n"+tail), Options{Plain: true})
		return err
	}
	built, refused := 0, 0
	for _, c := range kinds {
		types := strings.Split(strings.ReplaceAll(c.limit, "~", ""), " | ")
		if c.limit == "any" || c.limit == "comparable" {
			types = []string{c.of}
		}
		top := goKinds + fmt.Sprintf("func takes(v %[1]s) {}\nfunc gives() (v %[1]s) { return }\nfunc two() (v, w %[1]s) { return }\n", c.of) +
			"func same[E any](v E) E { return v }\nfunc first[E any](v, w E) E { return v }\nfunc pair[E any](v E) (E, E) { return v, v }\n"
		for _, body := range bodies {
			body, top := whole.ReplaceAllLiteralString(body, c.of), top
			if strings.Contains(body, "Held") {
				top += "type Held struct { V " + c.of + " }\n"
			}
			like := fmt.Sprintf("func like[E %s](v E) E { return v }\n", c.limit)
			text := top + like + fmt.Sprintf("func f[T, U %s](a, b T, u U, k %s) %s\n", c.limit, c.of, body)
			inGo := checkedByGo(t, text)
			here := build(text)
			switch {
			case here == nil && inGo != nil:
				t.Errorf("[T, U %s](a, b T, u U, k %s) %s\nbuilds, and Go says: %v", c.limit, c.of, body, inGo)
			case here == nil: // so it has a form for each of its types
				built++
				results := "_ = "
				if strings.HasPrefix(body, "{") {
					results = ""
				} else if head, _, _ := strings.Cut(body, "{"); strings.Contains(head, ",") {
					results = "_, _ = "
				}
				for _, of := range types {
					if err := build(text + fmt.Sprintf("func calls(a, b %[1]s, k %[2]s) { %[3]sf[%[1]s, %[1]s](a, b, a, k) }\n", of, c.of, results)); err != nil {
						t.Errorf("[T, U %s](a, b T, u U, k %s) %s\nhas no form for %s: %v", c.limit, c.of, body, of, err)
					}
				}
			case inGo == nil: // then a declared type cannot do it here either
				less := c.limit == "comparable" && strings.Contains(body, "switch") // write == there
				for _, of := range types {
					for _, other := range types {
						less = less || build(top+"func like[E any](v E) E { return v }\n"+
							fmt.Sprintf("type T %s\ntype U %s\nfunc f(a, b T, u U, k %s) %s\n", of, other, c.of, body)) != nil
					}
				}
				if !less {
					t.Errorf("[T, U %s](a, b T, u U, k %s) %s\nbuilds in Go and for declared types, and here: %v", c.limit, c.of, body, here)
				}
				refused++
			default:
				refused++
			}
		}
	}
	if t.Logf("%d built, %d refused", built, refused); built < 1500 || refused < 3000 {
		t.Error("the cases do not say much")
	}
}

// A condition of if, for, ! && || can have any type over bool, as in Go. An
// argument, a result and a case of a switch without a value cannot. Everything
// that has a truth stands at every place that takes one.
func TestTruthsAsInGo(t *testing.T) {
	const top = goKinds + "type Other bool\ntype Pair struct { F Flag; B bool }\nconst free = true\nconst plain bool = true\nconst named Flag = true\nconst sum = 1 < 2\n" +
		"func takes(v bool) {}\nfunc needs(v Flag) {}\nfunc says() bool { return true }\nfunc tells() Flag { return true }\nfunc (f Flag) Not() Flag { return !f }\n"
	values := []string{
		"b", "f", "g", "v", "w", "true", "false", "free", "plain", "named", "sum", "n == 1", "n < m", "b == true", "f == g2", "f != true", "!b", "!f", "!v", "!!f", "!(n == 1)", "(f)", "(b)", "bool(f)", "Flag(b)", "Flag(n == 1)", "bool(v)", "Flag(true)", "bool(true)",
		"b && b", "f && f", "f && true", "true || f", "f && n == 1", "n == 1 || n == 2", "f && b", "f || g", "v && v", "v && n == 1", "bool(f) && b", "f && bool(f)", "p.F", "p.B", "l[0]", "says()", "tells()", "tells().Not()", "min(n, m) == n",
		"n", "n + 1",
	}
	places := []string{
		"if V { }", "if !V { }", "if V { } else if V { }", "for V { return }", "for !(V) { return }", "if x := V; x { }", "x := V; for x { return }",
		"switch { case V: }", "switch { case b, V: }", "switch { case V, b: }", "switch { case n == 1, V: }", "switch { case V, n == 1: }", "switch { case f, V: }", "switch { case b: case V: default: }", "switch { case b, n == 1, V: default: }", "switch { case !V: }", "switch { case (V): }", "switch { case V == true: }", "switch { case bool(V): }", "switch x := V; { case x: }", "switch { default: case V: }",
		"switch V { case true: }", "switch V { case b: }", "switch V { case f: }", "switch V { case v: }", "switch V { case n == 1: }", "switch V { case b, f: }", "switch V { }", "switch b { case V: }", "switch f { case V: }", "switch v { case V: }", "switch true { case V: }", "switch n == 1 { case V: }", "switch f { case true, V: }", "switch free { case V: }", "switch named { case V: }",
		"Assert(V)", "Assert(!V)", "Assert(V, \"no\")", "Assert(V && b)", "Assert(b && V)", "Assert(V || n == 1)", "Assert(bool(V))", "Assert(n == 1 && (V))",
		"_ = V && b", "_ = f && V", "_ = V || n == 1", "_ = V || V", "_ = V == b", "_ = V == f", "_ = V != true", "_ = !V", "_ = bool(V)", "_ = Flag(V)",
		"b = V", "f = V", "v = V", "var x bool = V; _ = x", "var x Flag = V; _ = x", "p.F = V", "p.B = V", "l[0] = V", "takes(V)", "needs(V)", "_ = Pair{V, b}", "_ = [2]bool{V, b}", "_ = [2]Flag{V, f}",
		"bool: return V", "bool: return !V", "bool: return V && n == 1", "Flag: return V", "T: return V", "T: return n == 1 || V",
	}
	built, refused := 0, 0
	for _, place := range places {
		for _, value := range values {
			body := strings.ReplaceAll(place, "V", value)
			result, code, ok := strings.Cut(body, ": return ")
			if body = " { " + body; ok {
				body = " " + result + " { return " + code
			}
			for _, f := range []string{
				"type T Flag\nfunc asks(b bool, f, g2 Flag, g Other, v, w T, n, m uint64, p Pair, l [2]T)" + body + " }\n",
				"func asks[T bool | Flag](b bool, f, g2 Flag, g Other, v, w T, n, m uint64, p Pair, l [2]T)" + body + " }\n",
				"func asks[T ~bool](b bool, f, g2 Flag, g Other, v, w T, n, m uint64, p Pair, l [2]T)" + body + " }\n",
			} {
				inGo := checkedByGo(t, top+f)
				_, here := BuildWith("p.go", []byte(head+top+f+"//tealgo:method\nfunc Run() {}\n"+tail), Options{Plain: true})
				if here == nil {
					built++
				} else {
					refused++
				}
				if here != nil && strings.Contains(here.Error(), "E_TYPE: case is repeated") {
					continue // also for two truths, which Go lets pass
				}
				if (inGo == nil) != (here == nil) {
					t.Errorf("%sGo: %v\nhere: %v", f, inGo, here)
				}
			}
		}
	}
	// The result of a signature program is lowered on its own.
	for _, value := range values {
		for _, place := range []string{"V", "!V", "V && n == 1", "n == 1 || V", "V || b", "V || V", "n == 1 && (V || n == 2)", "!(V && true)"} {
			sign := top + "type T Flag\n//tealgo:sign appl allow=rekey,fee\nfunc Sign(b bool, f, g2 Flag, g Other, v, w T, n, m uint64, p Pair, l [2]T) bool { return " + strings.ReplaceAll(place, "V", value) + " }\n"
			inGo := checkedByGo(t, sign)
			if _, here := BuildWith("p.go", []byte("//tealgo:lsig\npackage p\n"+sign), Options{Plain: true}); (inGo == nil) != (here == nil) {
				t.Errorf("sign: %s of %s\nGo: %v\nhere: %v", place, value, inGo, here)
			}
		}
	}
	if t.Logf("%d built, %d refused", built, refused); built < 2000 || refused < 2000 {
		t.Error("the cases do not say much")
	}
}

func checkedByGo(t *testing.T, text string) error {
	files := token.NewFileSet()
	file, err := parser.ParseFile(files, "p.go", goNames+text, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("%s\n%v", text, err)
	}
	_, err = (&types.Config{GoVersion: "go1.27"}).Check("p", files, []*ast.File{file}, nil)
	return err
}

func TestSeededGenerics(t *testing.T) {
	for _, c := range []struct{ name, file, old, new string }{
		{"T is its type", "generics.go", "} else if t != \"\" {\n\t\t\tu.renames", "} else if t != \"\" && t == under(t) && !isInteger(t) {\n\t\t\treturn t\n\t\t} else if t != \"\" {\n\t\t\tu.renames"},
		{"a row is its type", "generics.go", "if l := u.layouts[t]; l != nil {\n\t\t\tout", "if l := u.layouts[t]; l != nil && l.list {\n\t\t\treturn t\n\t\t} else if l != nil {\n\t\t\tout"},
		{"fields of T", "generics.go", "field+\" \"", "field"},
		{"one form for all", "generics.go", "meant(under(other)) != meant(under(t)) && !u.alike(other, t)", "false"},
		{"T of a constant", "constants.go", "if len(u.bound) == 0 {", "if true {"},
		{"a case of T", "body.go", "b.nameless[e] && t != \"\" && t != ir.Bool", "false"},
		{"other names in append", "grow.go", "v.Type != xs.Type && b.alike(v.Type, xs.Type)", "false"},
	} {
		t.Run(c.name, func(t *testing.T) {
			planted(t, c.file, c.old, c.new, "RejectGenerics|GenericsAsInGo|GenericsEqualFunctions")
		})
	}
}

func TestSeededTruths(t *testing.T) {
	for _, c := range []struct{ name, file, old, new string }{
		{"any truth in a case", "sugar.go", "b.nameless[e] = true", "b.nameless[e] = false"},
		{"one case of a list", "sugar.go", "b.nameless[e] = true", "b.nameless[e] = len(c.List) == 1"},
		{"only type parameters", "body.go", "b.nameless[e] && t != \"\"", "b.nameless[e] && b.stands[t] != \"\""},
		{"a truth without a type", "body.go", "b.nameless[e] && t != \"\" && t != ir.Bool", "b.nameless[e] && t != ir.Bool"},
		{"any truth signs", "signature.go", "b.nameless[x.X] = true", "b.nameless[x.X] = false"},
	} {
		t.Run(c.name, func(t *testing.T) { planted(t, c.file, c.old, c.new, "TruthsAsInGo") })
	}
}
