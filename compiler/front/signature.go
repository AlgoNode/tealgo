package front

import (
	"go/ast"
	"go/token"
	"regexp"
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// Signature describes a signature program.
type Signature struct {
	Signs string   // transaction type or any
	Allow []string // risks that the source accepts
	Args  []Argument
}

// Argument is one signature argument. Without a wire type it holds the value
// itself, as bytes and string do.
type Argument struct {
	Name string
	Type ir.Type
	Wire string
}

// kinds holds the TypeEnum of each type of a signed or an inner transaction.
var kinds = map[string]uint64{"pay": 1, "keyreg": 2, "acfg": 3, "axfer": 4, "afrz": 5, "appl": 6}

// risks lists the fields that can cost a signer the account. The program must
// use each one or allow it. The node refuses a transaction with fields of
// another type, so kind limits a risk to the type that has the field.
var risks = []struct{ name, field, kind string }{
	{"rekey", "RekeyTo", ""},
	{"close", "CloseRemainderTo", "pay"},
	{"asset-close", "AssetCloseTo", "axfer"},
	{"fee", "Fee", ""},
	{"group", "GroupIndex", ""}, // only for a program that reads other members
}

var signForm = regexp.MustCompile(`^sign ([a-z]+)(?: allow=([a-z,-]+))?$`)

// sign reads the only directive of a function in a signature unit.
func (u *unit) sign(d directive, text string) directive {
	m := signForm.FindStringSubmatch(text)
	if m == nil || m[1] != "any" && kinds[m[1]] == 0 {
		u.fail(d.at.Pos(), "E_DIRECTIVE", "a signature program has one directive, sign with a transaction type or any and an optional allow list")
	}
	d.kind, d.name = "sign", m[1]
	if m[2] != "" {
		d.allow = strings.Split(m[2], ",")
	}
	seen := map[string]bool{}
	for _, name := range d.allow {
		known := false
		for _, r := range risks {
			known = known || r.name == name
		}
		if !known || seen[name] {
			u.fail(d.at.Pos(), "E_DIRECTIVE", "unknown or repeated risk %q", name)
		}
		seen[name] = true
	}
	return d
}

// signer checks the entry of a signature unit and lowers all functions.
func (u *unit) signer(app *App) {
	var entry *function
	found := false
	for _, d := range u.decls {
		f, ok := d.(*ast.FuncDecl)
		if !ok || len(u.marks[f]) == 0 || u.funcs[u.sym(f.Name)] == nil || u.funcs[u.sym(f.Name)].decl != f {
			continue
		}
		mark := u.marks[f][0]
		if found {
			u.report(mark.at.Pos(), "E_ROUTE", "only one sign function is allowed")
			continue
		}
		found = true
		fn := u.funcs[u.sym(f.Name)]
		if fn.bad {
			continue
		}
		if len(fn.fn.Results) != 1 || fn.fn.Results[0] != ir.Bool {
			u.report(f.Pos(), "E_ROUTE", "a sign function returns bool")
			continue
		}
		app.Signature = &Signature{Signs: mark.name, Allow: mark.allow}
		if u.guard(func() { u.arguments(app.Signature, fn) }) {
			entry = fn
		}
	}
	if !found {
		u.report(u.file.Package, "E_ROUTE", "exactly one //tealgo:sign function is required")
	}
	u.bodies()
	if entry != nil {
		app.Approval = &ir.Func{Name: "program", Entry: true, Signs: true}
		newBody(u, app.Approval).signature(app.Signature, entry)
	}
}

func (u *unit) arguments(s *Signature, f *function) {
	for _, field := range f.decl.Type.Params.List {
		for _, id := range field.Names {
			n := len(s.Args)
			a := Argument{id.Name, u.plainType(f.fn.Params[n].Type), f.wire[n]}
			if a.Wire == "" {
				u.fail(field.Type.Pos(), "E_ABI", "%s has no wire encoding", a.Type)
			}
			if a.Type == ir.Bytes || a.Type == ir.String {
				a.Wire = ""
			}
			if s.Args = append(s.Args, a); len(s.Args) > 255 {
				u.fail(id.Pos(), "E_ABI", "a signature carries at most 255 arguments")
			}
		}
	}
}

// signature checks the transaction type and reads every argument before the
// body runs. After consensus v43 the node refuses a signature with an argument
// that was not read, so the reads must stay even when the source ignores the
// value.
func (b *body) signature(s *Signature, f *function) {
	b.at, b.note = b.span(f.decl.Type.Pos(), f.decl.Type.End()), "decode"
	if s.Signs != "any" {
		got := b.op("txn", []ir.Type{ir.Uint}, []string{"TypeEnum"})[0]
		b.equal(got, b.num(kinds[s.Signs]))
	}
	for i, p := range f.fn.Params {
		b.fn.Slots = max(b.fn.Slots, p.Slot+1)
		op, imm := "arg", []string{itoa(i)}
		if i < 4 {
			op, imm = "arg_"+itoa(i), nil
		}
		v := b.op(op, []ir.Type{ir.Bytes}, imm)[0]
		switch {
		case s.Args[i].Wire != "":
			v = b.accept(p.Type, v)
		case p.Type != ir.Bytes:
			v = b.one(ir.OpView, p.Type, v)
		}
		b.set(p, v)
	}
	b.enter(&entry{function: f})
}

// approve ends the program with a condition. Each false operand of && gets its
// own rejecting path, so an accepting path has evaluated all of them.
func (b *body) approve(e ast.Expr) {
	x, ok := ast.Unparen(e).(*ast.BinaryExpr)
	if !ok || x.Op != token.LAND && x.Op != token.LOR {
		b.leave(ir.Finish, []*ir.Value{b.want(e, ir.Bool)})
		return
	}
	or := x.Op == token.LOR
	next, done := &ir.Block{}, &ir.Block{}
	b.nameless[x.X] = true
	if or {
		b.cond(x.X, done, next)
	} else {
		b.cond(x.X, next, done)
	}
	b.start(next)
	b.approve(x.Y)
	b.start(done)
	b.leave(ir.Finish, []*ir.Value{b.flag(or)})
}

// permitted rejects what the target lacks and what the node does not run for a
// signature.
func (b *body) permitted(in *ir.Instr) {
	op := avm.Ops[in.Op]
	if op == nil {
		return
	}
	name := strings.Join(append([]string{in.Op}, in.Imm...), " ")
	at := b.pos(b.at.Start)
	if !b.target.Has(in.Op, in.Imm) {
		b.report(at, "E_TARGET", "%s is not in AVM %d", name, b.target.Version)
	}
	if b.signs && !op.Allows(avm.SignatureMode, in.Imm) {
		b.report(at, "E_TARGET", "%s cannot run in a signature program", name)
	}
}

// decisions requires that every approval depends on each risky field of the
// signed transaction, unless the source allows the risk. It does not judge
// which values the program lets through.
func (u *unit) decisions(app *App) {
	s, x := app.Signature, explore(app.Approval)
	missing := map[*ir.Block]uint{}
	for i, r := range risks {
		if slices.Contains(s.Allow, r.name) || r.kind != "" && s.Signs != "any" && s.Signs != r.kind || r.name == "group" && !x.members {
			continue
		}
		risk := uint(1) << i
		if r.name == "group" && !x.far && len(x.paces) == 1 {
			risk |= paced // no other transaction reads the same member
		}
		for _, b := range x.loose(risk) {
			missing[b] |= 1 << i
		}
	}
	for _, b := range app.Approval.Blocks {
		var fields, names []string
		for i, r := range risks {
			if missing[b]>>i&1 != 0 {
				fields, names = append(fields, "txn."+r.field), append(names, r.name)
			}
		}
		if len(names) > 0 {
			why := ""
			if missing[b]&x.argued != 0 {
				why = ". A test against an argument or another field is none, because the sender chooses both. Let a key of the source sign txn.TxID, or pass one argument whose hash the source has and slice it"
			}
			u.report(u.pos(b.Span.Start), "E_FLOW", "this can accept without a check of %s; add it before or allow=%s%s", strings.Join(fields, ", "), strings.Join(names, ","), why)
		}
	}
}
