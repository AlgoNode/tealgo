package front

import (
	_ "embed"
	"go/ast"
	"go/token"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/ir"
)

// standardsText lists the methods and events of the ARCs that a contract can
// implement, in the order of their texts. They come from the JSON of
// https://github.com/algorandfoundation/ARCs at
// 9a42d07c6cd6dc4678e46bc336bb1fe450610f4a, which is CC0.
//
//go:embed standards.tsv
var standardsText string

type arcSpec struct {
	number  int
	needs   []string // other standards that its text demands
	members []member
}

// member is a method or an event of a standard.
type member struct{ kind, signature string } // method readonly event

var standards = func() map[string]*arcSpec {
	all := map[string]*arcSpec{}
	for line := range strings.Lines(standardsText) {
		f := strings.Split(strings.TrimSpace(line), "\t")
		s := all[f[0]]
		if s == nil {
			base, _, extension := strings.Cut(f[0], "-")
			n, err := strconv.Atoi(base[len("arc"):])
			if err != nil {
				panic(err)
			}
			s = &arcSpec{number: n}
			if extension {
				s.needs = []string{base}
			}
			all[f[0]] = s
		}
		s.members = append(s.members, member{f[1], f[2]})
	}
	all["arc72"].needs = []string{"arc73"}
	return all
}()

// StandardsOf returns the standards whose methods are all in the set of
// signatures. It says nothing about events or readonly methods.
func StandardsOf(methods map[string]bool) (out []string) {
	for _, name := range slices.Sorted(maps.Keys(standards)) {
		n := 0
		for _, m := range standards[name].members {
			if m.kind == "event" {
				continue
			}
			if n++; !methods[m.signature] {
				n = 0
				break
			}
		}
		if n > 0 {
			out = append(out, name)
		}
	}
	return out
}

func knownStandards() string { return strings.Join(slices.Sorted(maps.Keys(standards)), ", ") }

// implements reads //tealgo:implements arc73,arc200.
func (u *unit) implements(c *ast.Comment) {
	if u.implementsAt.IsValid() {
		u.fail(c.Pos(), "E_DIRECTIVE", "only one implements directive is allowed, separate the standards by commas")
	}
	u.implementsAt = c.Pos()
	list := strings.TrimPrefix(c.Text, prefix+"implements ")
	for _, name := range strings.Split(list, ",") {
		if standards[name] == nil {
			u.fail(c.Pos(), "E_DIRECTIVE", "%s is not a standard that the compiler knows, expected some of %s", strconv.Quote(name), knownStandards())
		}
		if slices.Contains(u.claims, name) {
			u.fail(c.Pos(), "E_DIRECTIVE", "%s is repeated", name)
		}
		u.claims = append(u.claims, name)
	}
}

// claimed returns the standards of the directive and those that they need.
func (u *unit) claimed() []string {
	list := slices.Clone(u.claims)
	for i := 0; i < len(list); i++ {
		for _, name := range standards[list[i]].needs {
			if !slices.Contains(list, name) {
				list = append(list, name)
			}
		}
	}
	return list
}

// conform compares the interface with the claimed standards. It says nothing
// about what the methods do.
func (u *unit) conform(app *App) {
	at := u.implementsAt
	name := func(signature string) string { return signature[:strings.IndexByte(signature, '(')] }
	for _, claim := range u.claimed() {
		for _, m := range standards[claim].members {
			if m.kind == "event" {
				if i := slices.IndexFunc(app.Events, func(e Event) bool { return e.Signature == m.signature }); i >= 0 {
					continue
				}
				found := "no reachable code logs it"
				if i := slices.IndexFunc(app.Events, func(e Event) bool { return e.Name == name(m.signature) }); i >= 0 {
					found = "the contract logs " + app.Events[i].Signature
				}
				u.report(at, "E_ABI", "%s wants event %s, %s", claim, m.signature, found)
				continue
			}
			i := slices.IndexFunc(app.Routes, func(r Route) bool { return r.Signature == m.signature })
			if i < 0 {
				found := "the contract has no such method"
				if i := slices.IndexFunc(app.Routes, func(r Route) bool { return strings.HasPrefix(r.Signature, name(m.signature)+"(") }); i >= 0 {
					found = "the contract has " + app.Routes[i].Signature
				}
				u.report(at, "E_ABI", "%s wants method %s, %s", claim, m.signature, found)
				continue
			}
			// A manual router has no place for the promise.
			if r := app.Routes[i]; m.kind == "readonly" && !r.Readonly && !app.Manual {
				u.report(at, "E_ABI", "%s wants %s to be readonly", claim, m.signature)
			} else if !slices.ContainsFunc(r.Bindings, func(b Binding) bool { return !b.Create }) {
				u.report(at, "E_ABI", "%s wants %s to accept calls after the creation", claim, m.signature)
			}
		}
	}
}

// numbers lists the ARCs of the interface: 22 for readonly methods, 28 for
// events and the claimed ones.
func (u *unit) numbers(app *App) []int {
	list := []int{}
	if slices.ContainsFunc(app.Routes, func(r Route) bool { return r.Readonly }) {
		list = append(list, 22)
	}
	if len(app.Events) > 0 {
		list = append(list, 28)
	}
	for _, name := range u.claimed() {
		list = append(list, standards[name].number)
	}
	slices.Sort(list)
	return slices.Compact(list)
}

// interfaceID evaluates InterfaceID of a standard in quotes or of a declared
// interface: the exclusive or of all selectors, by ARC-73. Events of a standard
// count. A declared interface has none.
func (b *body) interfaceID(e *ast.CallExpr) ir.Const {
	b.arity(e, "InterfaceID", 1)
	arg := ast.Unparen(e.Args[0])
	if id, ok := arg.(*ast.Ident); ok {
		if first, second := b.unit.settled(id).(*ast.Ident); second {
			id = first
		}
		if r := b.remotes[b.sym(id)]; r != nil {
			var list []string
			for _, m := range r {
				if m.bad {
					panic(bail{})
				}
				list = append(list, m.route.Selector)
			}
			return ir.Const{Type: ir.Bytes, Data: exclusive(list)}
		}
	}
	lit, ok := arg.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		b.fail(arg.Pos(), "E_TYPE", "InterfaceID needs a declared interface or a standard in quotes")
	}
	name, _ := strconv.Unquote(lit.Value)
	s := standards[name]
	if s == nil {
		b.fail(arg.Pos(), "E_ABI", "%s is not a standard that the compiler knows, expected one of %s", strconv.Quote(name), knownStandards())
	}
	return ir.Const{Type: ir.Bytes, Data: s.id()}
}

func (s *arcSpec) id() string {
	var list []string
	for _, m := range s.members {
		list = append(list, selector(m.signature))
	}
	return exclusive(list)
}

func exclusive(selectors []string) string {
	id := make([]byte, 4)
	for _, s := range selectors {
		for i := range id {
			id[i] ^= s[i]
		}
	}
	return string(id)
}
