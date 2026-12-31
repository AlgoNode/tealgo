package front

import (
	"encoding/binary"
	"fmt"
	"go/ast"
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
	"github.com/AlgoNode/tealgo/internal/laters"
)

// Later is a value of a signature program that is filled in after the build,
// see avm.Hole. Nothing in the compiler knows more of it than its size.
type Later struct {
	Name  string
	Type  ir.Type
	Bytes int
	Data  string // for tests, see package laters
}

// Unfilled reports whether the program gets values after this build.
func (a *App) Unfilled() bool {
	return slices.ContainsFunc(a.Later, func(l Later) bool { return l.Data == "" })
}

const laterForm = `var customer = Later[uint64]("CUSTOMER")`

// laterCall returns the call of a declaration such as laterForm and its type.
func (u *unit) laterCall(e ast.Expr) (*ast.CallExpr, ast.Expr) {
	call, ok := e.(*ast.CallExpr)
	if !ok {
		return nil, nil
	}
	name, qualified, _ := builtinName(call.Fun)
	if name != "Later" || !qualified && u.owned(call.Fun) != "" {
		return nil, nil
	}
	if x, ok := call.Fun.(*ast.IndexExpr); ok {
		return call, x.Index
	}
	return call, nil
}

// later enters a value that is filled in after the build.
func (u *unit) later(s *ast.ValueSpec, call *ast.CallExpr, t ast.Expr) {
	delete(u.laters, u.sym(s.Names[0]))
	name, _ := u.text(call.Args, 0)
	if t == nil || len(call.Args) != 1 || !templateName.MatchString(name) {
		u.fail(call.Pos(), "E_SYNTAX", "Later takes a type and a name of capital letters, as in %s", laterForm)
	}
	if !u.signs && u.file != nil {
		u.fail(call.Pos(), "E_TARGET", "only a signature program can have a value that is filled in after the build: an application takes it as an argument of its creation and stores it")
	}
	l := &Later{Name: name, Type: u.typeOf(t)}
	if l.Bytes = u.laterBytes(l.Type); l.Bytes == 0 && base(l.Type) == ir.Bytes {
		u.fail(t.Pos(), "E_TYPE", "a value that is filled in after the build has a fixed length: write the number of bytes, as in Later[[32]byte](%q)", name)
	} else if l.Bytes == 0 {
		u.fail(t.Pos(), "E_TYPE", "a value that is filled in after the build cannot have type %s: it is a number with a fixed size, a bool, an address or bytes such as [32]byte", shown(l.Type))
	}
	if other := u.templates[name]; other != "" {
		u.fail(call.Pos(), "E_NAME", "%s is already used by %s", name, other)
	}
	u.templates[name] = u.sym(s.Names[0])
	if _, given := u.values[name]; given {
		u.wrong(name, call.Pos(), "E_NAME", "%s is filled in after the build, so a build takes no value for it", name)
	}
	u.laters[u.sym(s.Names[0])] = l
	delete(u.broken, u.sym(s.Names[0]))
}

// laterBytes returns the bytes that a value of type t has in a program, or zero if
// it cannot be filled in.
func (u *unit) laterBytes(t ir.Type) int {
	bits, _ := base(t).Number()
	switch l := u.layout(t); {
	case bits > 0:
		return int(bits / 8)
	case flags(t):
		return 1
	case base(t) == ir.Address:
		return 32
	case base(t) != ir.Bytes && l != nil && l.list && l.n > 0 && l.of == "byte":
		return int(l.n)
	}
	return 0
}

// hole reads a value that is filled in after the build. The instruction has no
// operand and always gives the same, as a field of the network does, so all
// passes know what they may do with it.
func (b *body) hole(l *Later) *ir.Value {
	imm := []string{avm.HoleOf(l.Name, l.Bytes)}
	if bits, _ := base(l.Type).Number(); !flags(l.Type) && (bits == 0 || bits > 64) {
		return b.op(avm.Hole, []ir.Type{l.Type}, imm)[0]
	}
	return b.one("btoi", l.Type, b.op(avm.Hole, []ir.Type{ir.Bytes}, imm)[0])
}

// unfilled stops at a value that is filled in after the build where only a
// constant can stand.
func (u *unit) unfilled(e ast.Expr) {
	ast.Inspect(e, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && u.laters[u.sym(id)] != nil {
			u.fail(id.Pos(), "E_TYPE", "%s is filled in after the build, so it is no constant and cannot stand here", id.Name)
		}
		_, selects := n.(*ast.SelectorExpr)
		return !selects
	})
}

// unset stops at an assignment to such a value.
func (b *body) unset(id *ast.Ident) {
	if _, local := b.find(id.Name); !local && b.laters[b.sym(id)] != nil {
		b.fail(id.Pos(), "E_TYPE", "%s is filled in after the build, and the program cannot change it", id.Name)
	}
}

// laterValues lists the values that are filled in after the build, by name.
func (u *unit) laterValues() (list []Later) {
	for _, l := range u.laters {
		list = append(list, *l)
		list[len(list)-1].Type = u.plainType(l.Type)
	}
	slices.SortFunc(list, func(a, b Later) int { return strings.Compare(a.Name, b.Name) })
	return list
}

// tested reads a named constant as a value that is filled in after the build,
// if a test asks for that. It returns nil otherwise.
func (b *body) tested(e ast.Expr, c ir.Const) *ir.Value {
	id, ok := e.(*ast.Ident)
	if !ok || !laters.Constants || b.trial {
		return nil
	}
	if _, local := b.find(id.Name); local || b.constants[b.sym(id)] == nil {
		return nil
	}
	l := &Later{Type: c.Type, Bytes: b.laterBytes(c.Type), Data: c.Data}
	if text(c.Type) {
		l.Bytes = len(c.Data)
	}
	if l.Bytes == 0 {
		return nil
	}
	if l.Data == "" {
		l.Data = string(binary.BigEndian.AppendUint64(nil, c.Word)[8-l.Bytes:])
	}
	// One name can have several types, by the place where it stands.
	l.Name = fmt.Sprintf("%X", b.sym(id)+"\x00"+string(l.Type)+"\x00"+l.Data)
	b.laters[l.Name] = l
	return b.hole(l)
}
