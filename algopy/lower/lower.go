// Package lower turns a checked Algorand Python contract into TGIR. It does
// what PuyaPy does at its default level, in other instructions.
package lower

import (
	"cmp"
	"slices"
	"strconv"

	"github.com/AlgoNode/tealgo/algopy/check"
	"github.com/AlgoNode/tealgo/algopy/syntax"
	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/front"
	"github.com/AlgoNode/tealgo/compiler/ir"
	"github.com/tamnd/gopapy/parser"
)

// Program is a contract or a signature program, with the values that the source
// of another program gives to its templates.
type Program struct {
	Contract  *check.Contract
	Signature *check.Signature
	Values    map[string]string // by their names with the prefix
	Room      *Room             // for arrays that can have two names, or nil
}

// Room tells which scratch slots such arrays can have: From and those behind it.
// Lower reports whether the program has any.
type Room struct {
	From int
	Used bool
}

// Build gives a finished program that another one holds. Its error is
// front.ErrCycle for one that is being built.
type Build func(Program) (*front.Child, error)

// Source gives the title, the place and the options.
func (p Program) Source() (title string, at any, options check.Options) {
	if p.Signature != nil {
		return p.Signature.Title, p.Signature.Def, p.Signature.Options
	}
	return p.Contract.Title, p.Contract.Def, p.Contract.Options
}

// Lower lowers the program. The values are those of all templates.
func (p Program) Lower(info *check.Info, target *avm.Target, values map[string]string, build Build) (*front.App, error) {
	room := p.Room
	if room == nil {
		room = &Room{From: slots / 2}
	}
	if p.Signature != nil {
		return signature(info, p.Signature, target, values, build, room)
	}
	return contract(info, p.Contract, target, values, build, room)
}

// contract lowers one contract of a module. The values are those of templates,
// by their names with the prefix.
func contract(info *check.Info, k *check.Contract, target *avm.Target, values map[string]string, build Build, room *Room) (*front.App, error) {
	u := newUnit(info, k.Options, target, values)
	u.place = room
	u.contract = k
	app := u.app
	for _, f := range info.Functions {
		if f.Signature == nil && u.member(f) && !f.Abstract {
			info.Guard(func() { u.function(f) })
		}
	}
	for _, m := range k.Methods {
		for _, d := range m.Defaults {
			if d.Of != nil {
				info.Guard(func() { u.defaults[d.Of] = u.computed(d) })
			}
		}
	}
	u.tidy()
	info.Guard(func() { u.schema(app) })
	info.Guard(func() {
		if k.Approval != nil {
			app.Approval, app.Manual = u.program("approval", k.Approval), k.Plain()
		} else {
			app.Approval = u.approval(app, false)
		}
	})
	if err := info.Failures(); err != nil {
		return nil, err
	}
	app.Clear = u.program("clear", k.Clear)
	if err := u.finish(avm.AppMode, build); err != nil {
		return nil, err
	}
	if !k.Plain() {
		info.Guard(func() { app.Interface = u.describe(app) })
	}
	return app, info.Failures()
}

func newUnit(info *check.Info, options check.Options, target *avm.Target, values map[string]string) *unit {
	u := &unit{Info: info, codec: front.NewCodec(target), done: map[*check.Func]*ir.Func{}, target: target, tied: map[*ir.Instr]bool{}, firm: map[*ir.Instr]bool{}, found: map[*ir.Instr]*ir.Value{}, placed: map[*ir.Value]bool{}, stays: map[*ir.Instr]bool{}, tested: map[*ir.Value]bool{}, sure: map[*ir.Block]*ir.Block{},
		app: &front.App{Fits: true, Language: "Algorand Python", Sources: sources(info)}, values: values, templates: map[*ir.Instr]*check.Template{}, defaults: map[*check.Func]string{}}
	for _, slot := range options.Keep {
		u.reserved = append(u.reserved, strconv.Itoa(slot))
	}
	return u
}

// tidy removes what PuyaPy leaves out too.
func (u *unit) tidy() {
	u.settle()
	u.refuse()
	u.forget()
	seen := map[*ir.Func]bool{}
	for f := range u.functions() {
		u.discard(f, seen)
	}
	for _, b := range u.bodies {
		b.unset()
	}
}

// finish puts in the programs that the application holds, checks the finished
// programs and tells what they use.
func (u *unit) finish(mode avm.Mode, build Build) error {
	app := u.app
	entries := []*ir.Func{app.Approval}
	if app.Clear != nil {
		entries = append(entries, app.Clear)
	}
	u.fill(build, entries...)
	kept := u.reserved
	if u.place.Used = u.room.make != nil; u.place.Used {
		kept = append(slices.Clone(kept), u.room.settle(u.place.From, u.reserved)...)
	}
	for _, f := range entries {
		f.Keep, f.Loose, f.Staged = kept, true, u.staged
	}
	app.Templates = u.reached(mode, entries)
	if err := cmp.Or(u.Failures(), u.Broken); err != nil {
		return err
	}
	for _, slot := range u.reserved {
		n, _ := strconv.Atoi(slot)
		app.Scratch = append(app.Scratch, n)
	}
	slices.Sort(app.Scratch)
	app.Scratch = slices.Compact(app.Scratch)
	all := append(slices.Collect(u.functions()), entries...)
	if u.router != nil {
		all = append(all, u.router)
	}
	for _, f := range all {
		if err := ir.Verify(f); err != nil {
			panic(err) // a mistake of this package
		}
	}
	return nil
}

func sources(info *check.Info) (all []front.Source) {
	for _, p := range info.File.Parts {
		all = append(all, front.Source{Name: p.Name, Text: p.Text, Start: p.Start})
	}
	return all
}

type unit struct {
	*check.Info
	codec    *front.Codec
	tied     map[*ir.Instr]bool      // see tie
	found    map[*ir.Instr]*ir.Value // what a check that a box exists is for
	stays    map[*ir.Instr]bool      // see discard
	tested   map[*ir.Value]bool      // choices whose last value has a branch too
	sure     map[*ir.Block]*ir.Block // where a branch on a constant goes
	placed   map[*ir.Value]bool      // that count as used
	firm     map[*ir.Instr]bool      // see change
	contract *check.Contract
	target   *avm.Target
	reserved []string // scratch slots that the source declares

	values    map[string]string // of templates
	templates map[*ir.Instr]*check.Template
	done      map[*check.Func]*ir.Func
	bodies    []*body
	app       *front.App
	room      room     // for shared arrays
	within    *ir.Func // see search
	place     *Room    // where that is
	staged    bool     // some groups of inner transactions grow while the program runs
	inner     []inner
	requests  []*request
	nested    bool                   // resources inside of other types go by their names, see refers
	defaults  map[*check.Func]string // of arguments, encoded
	busy      map[*ir.Func]bool      // by other functions than the router
	Broken    error                  // of a program that this one holds
	router    *ir.Func               // as a function, for an approval program of the source
	titles    map[string]string      // of records by their full names, for the interface
}

// functions lists all lowered functions in the order of the source.
func (u *unit) functions() func(func(*ir.Func) bool) {
	return func(yield func(*ir.Func) bool) {
		for _, f := range u.Functions {
			if fn := u.done[f]; fn != nil && !yield(fn) {
				return
			}
		}
	}
}

// loop gives the blocks behind continue and break.
type loop struct{ next, end *ir.Block }

type body struct {
	*unit
	*ir.Builder
	of       *check.Func
	locals   map[string]place
	straight bool // in a test that PuyaPy makes without a branch, see ready
	outs     []out
	loops    []loop
	reads    []read
	open     parser.Expr // the inner transaction whose parameters are evaluated
	ran      int         // calls of functions of the program so far
	sets     int         // how often a variable got a value
	failed   bool        // a statement has an error
}

// out is a parameter whose changes the caller sees. If the function gives the
// name to another value, the old one is kept from then on.
type out struct {
	name     string
	kept     place
	replaced *ir.Local // nil if that never happens
}

// place is a variable. One with a tuple has a local for each part.
type place struct {
	t     check.Type
	local *ir.Local
	parts []place
	kept  *kept // for an inner transaction
}

// function lowers a function once. It is known before its body, which can
// call it.
func (u *unit) function(f *check.Func) *ir.Func {
	if fn := u.done[f]; fn != nil {
		return fn
	}
	fn := &ir.Func{Name: f.Name, Results: u.kinds(f.Result, f.Def)}
	u.done[f] = fn
	for _, i := range f.Outs {
		fn.Results = append(fn.Results, u.kinds(f.Params[i].Type, f.Def)...)
	}
	b := &body{unit: u, Builder: ir.NewBuilder(fn), of: f, locals: map[string]place{}}
	u.bodies = append(u.bodies, b)
	list := u.Locals[f]
	for _, l := range list[:len(f.Params)] {
		b.locals[l.Name] = b.place(l.Name, l.Type)
		b.each(b.locals[l.Name], func(x *ir.Local) { fn.Params = append(fn.Params, x) })
	}
	for _, l := range list[len(f.Params):] {
		b.locals[l.Name] = b.place(l.Name, l.Type)
	}
	b.At = u.File.Span(f.Def)
	for _, i := range f.Outs {
		o := out{name: f.Params[i].Name}
		if u.Replaced[f][o.name] {
			o.kept, o.replaced = b.place(o.name, f.Params[i].Type), b.NewLocal(o.name+" is replaced", ir.Bool)
			b.Set(o.replaced, b.Word(ir.Bool, 0))
		}
		b.outs = append(b.outs, o)
	}
	b.stmts(f.Def.Body)
	if b.Cur != nil && !b.alive()[b.Cur] {
		b.Leave(ir.Trap, nil)
	}
	if b.Cur != nil {
		if f.Result.Class != nil && !b.failed {
			u.Fail(f.Def, "E_FLOW", "%s can end without a result", f.Def.Name)
		}
		b.leave(nil)
	}
	b.stale()
	return fn
}

// alive has the blocks that a program can reach if constants decide.
func (b *body) alive() map[*ir.Block]bool {
	seen := map[*ir.Block]bool{}
	var visit func(at *ir.Block)
	visit = func(at *ir.Block) {
		if seen[at] {
			return
		}
		seen[at] = true
		if to := b.sure[at]; to != nil {
			visit(to)
			return
		}
		for _, to := range at.To {
			visit(to)
		}
	}
	visit(b.Fn.Blocks[0])
	return seen
}

// leave returns from a function, with the parameters that it changed.
func (b *body) leave(list []*ir.Value) {
	for _, o := range b.outs {
		now := func() value { return b.get(b.locals[o.name]) }
		v := now
		if o.replaced != nil {
			v = func() value {
				yes, no := &ir.Block{}, &ir.Block{}
				b.Leave(ir.Branch, []*ir.Value{b.Get(o.replaced)}, yes, no)
				return b.choose(o.kept.t, yes, no, func() value { return b.get(o.kept) }, now)
			}
		}
		v().leaves(&list)
	}
	b.Leave(ir.Return, list)
}

// replace keeps the value of a parameter before its name gets another one.
func (b *body) replace(name string) {
	for _, o := range b.outs {
		if o.name == name && o.replaced != nil {
			first, next := &ir.Block{}, &ir.Block{}
			b.Leave(ir.Branch, []*ir.Value{b.Get(o.replaced)}, next, first)
			b.Start(first)
			b.set(o.kept, b.get(b.locals[name]))
			b.Set(o.replaced, b.Word(ir.Bool, 1))
			b.Leave(ir.Jump, nil, next)
			b.Start(next)
		}
	}
}

// place makes the locals of a variable.
func (b *body) place(name string, t check.Type) place {
	p := place{t: t}
	if t.Set() || !t.Tuple() && t.Sent() {
		p.kept = b.keep(name, t)
		return p
	}
	if !t.Tuple() {
		p.local = b.NewLocal(name, b.kind(t, b.of.Def))
		return p
	}
	for i, x := range t.Parts() {
		part := name
		if x.Flows() {
			part += "." + strconv.Itoa(i)
		}
		p.parts = append(p.parts, b.place(part, x))
	}
	return p
}

func (b *body) each(p place, f func(*ir.Local)) {
	if p.local != nil {
		f(p.local)
	}
	for _, x := range p.parts {
		b.each(x, f)
	}
}

// unset cares for variables that can be read before they have a value. With
// PuyaPy they then have one of the wrong kind, so that the first operation on
// it fails. Here the read does.
func (b *body) unset() {
	first := b.Fn.Blocks[0]
	live := b.Fn.Live()[first]
	locals := map[int]*ir.Local{}
	for _, block := range b.Fn.Blocks {
		for _, in := range block.Code {
			if in.Op == ir.OpGet {
				locals[in.Local.Slot] = in.Local
			}
		}
	}
	for _, in := range slices.Backward(first.Code) {
		switch in.Op {
		case ir.OpSet:
			delete(live, in.Local.Slot)
		case ir.OpGet:
			live[in.Local.Slot] = true
		}
	}
	for slot := len(b.Fn.Params); slot < b.Fn.Slots; slot++ {
		l := locals[slot]
		if l == nil || !live[slot] {
			continue
		}
		known := b.NewLocal(l.Name+" has a value", ir.Bool)
		for _, block := range b.Fn.Blocks {
			code := block.Code
			block.Code, b.Cur = nil, block
			for _, in := range code {
				if b.At = in.Span; in.Op == ir.OpGet && in.Local == l {
					b.Do("assert", b.Get(known)).Message = l.Name + " has no value"
				}
				if block.Code = append(block.Code, in); in.Op == ir.OpSet && in.Local == l {
					b.Set(known, b.Word(ir.Bool, 1))
				}
			}
		}
		code := first.Code
		first.Code, b.Cur, b.At = nil, first, b.File.Span(b.of.Def)
		b.Set(known, b.Word(ir.Bool, 0))
		if l.Type.Kind() == avm.Word {
			b.Set(l, b.Word(l.Type, 0))
		} else {
			b.Set(l, b.Text(l.Type, ""))
		}
		first.Code = append(first.Code, code...)
	}
	b.Cur = nil
}

// here gives the following operations their place in the source.
func (b *body) here(node any) func() {
	old := b.At
	b.At = b.File.Span(node)
	return func() { b.At = old }
}

func (b *body) stmts(list []parser.Stmt) {
	for _, s := range list {
		if b.Cur == nil {
			return // Python never gets here
		}
		done := b.here(s)
		if !b.Guard(func() { b.stmt(s) }) {
			b.failed = true
		}
		done()
	}
}

func (b *body) stmt(s parser.Stmt) {
	switch n := s.(type) {
	case *parser.Assign:
		b.store(n.Targets, n.Value)
	case *parser.AnnAssign:
		if n.Value != nil {
			b.store([]parser.Expr{n.Target}, n.Value)
		}
	case *parser.AugAssign:
		b.augment(n)
	case *parser.ExprStmt:
		_, constant := b.Consts[n.Value]
		if _, doc := n.Value.(*parser.Constant); !constant && !doc {
			b.value(n.Value)
		}
	case *parser.Return:
		for _, o := range b.outs {
			if o.replaced != nil { // Python and PuyaPy give the caller different values
				b.Fail(n, syntax.Unsupported, "a return is not supported in a function that changes %s and gives the name to another value", o.name)
			}
		}
		if n.Value == nil {
			b.leave(nil)
			return
		}
		var out []*ir.Value
		if v := b.want(n.Value, b.of.Result); b.Cur != nil {
			if v.leaves(&out); b.of.Result.Class == nil {
				out = nil
			}
			b.leave(out)
		}
	case *parser.Assert:
		message := ""
		if n.Msg != nil {
			message = b.Consts[n.Msg].Text
		}
		b.assert(n.Test, message)
	case *parser.If:
		yes, no, end := &ir.Block{}, &ir.Block{}, &ir.Block{}
		b.cond(n.Test, yes, no)
		b.branch(yes, end, n.Body)
		b.branch(no, end, n.Orelse)
		b.Start(end)
	case *parser.While:
		head := &ir.Block{Turns: avm.Unbounded, Loop: b.At}
		run, other, end := &ir.Block{}, &ir.Block{}, &ir.Block{}
		b.Leave(ir.Jump, nil, head)
		b.Start(head)
		b.cond(n.Test, run, other)
		b.loops = append(b.loops, loop{head, end})
		b.branch(run, head, n.Body)
		b.loops = b.loops[:len(b.loops)-1]
		b.branch(other, end, n.Orelse)
		b.Start(end)
	case *parser.For:
		b.over(n)
	case *parser.Match:
		b.match(n)
	case *parser.Break:
		b.Leave(ir.Jump, nil, b.loops[len(b.loops)-1].end)
	case *parser.Continue:
		b.Leave(ir.Jump, nil, b.loops[len(b.loops)-1].next)
	case *parser.Delete:
		for _, e := range n.Targets {
			b.del(b.slot(e))
		}
	}
}

// branch runs statements in a block of their own and goes on in the next one.
func (b *body) branch(at, next *ir.Block, list []parser.Stmt) {
	b.Start(at)
	if b.stmts(list); b.Cur != nil {
		b.Leave(ir.Jump, nil, next)
	}
}

func (b *body) assert(e parser.Expr, message string) {
	if n, ok := e.(*parser.BoolOp); ok && n.Op == "And" { // stops at the first one anyway
		for _, x := range n.Values {
			if b.Cur != nil {
				b.assert(x, message)
			}
		}
		return
	}
	defer b.here(e)()
	k, constant := b.Consts[e]
	if constant = constant && k.Known(); constant && k.True() {
		// PuyaPy joins "True or x" for a variable x with ||, so x stays with its failures.
		if n, ok := e.(*parser.BoolOp); ok && len(n.Values) == 2 {
			if x, ok := n.Values[1].(*parser.Name); ok && b.Types[x].Is("builtins.bool") {
				b.placed[b.value(x).v] = true
			}
		}
		return
	}
	b.Do("assert", b.truth(e)).Message = message
	if constant {
		b.Leave(ir.Trap, nil)
	}
}

func (b *body) store(to []parser.Expr, value parser.Expr) {
	if s := b.field(to[0]); s != nil && s.Proxy { // a declaration
		if f := b.Calls[check.Op{Node: value}]; f.Params[0].Name == "initial_value" {
			v := b.want(b.Args[value.(*parser.Call)][0], s.Type)
			b.put(slot{scope: s.Scope, t: s.Type, key: b.Text(ir.Bytes, s.Key)}, v)
		}
		return
	}
	v := b.value(value)
	if t := v.t.Common(); len(to) > 1 && t.Shared { // one array, not one for each name
		v = b.as(v, t)
	}
	for _, e := range to {
		b.assign(e, v)
	}
}

func (b *body) assign(to parser.Expr, v value) {
	switch n := to.(type) {
	case *parser.Name:
		b.replace(n.Id)
		b.set(b.locals[n.Id], v)
	case *parser.Tuple:
		for i, e := range n.Elts {
			b.assign(e, v.parts[i])
		}
	default:
		b.target(to, false).update(func(func() value) value { return b.as(v, b.Types[to]) })
	}
}

// augment runs a statement such as x += y. Python reads x before y, and
// writes it to what y may have left.
func (b *body) augment(n *parser.AugAssign) {
	op := check.Op{Node: n}
	if name, ok := n.Target.(*parser.Name); ok {
		v := b.operate(op, b.value(n.Target), n.Value)
		if t := b.Types[n.Target]; t.Mutable() { // the caller sees it too
			b.set(b.locals[name.Id], v)
		} else {
			b.assign(name, v)
		}
		return
	}
	if f := b.Calls[op]; f != nil && f.Code == "join" && b.grows(n.Target) {
		p := b.path(n.Target)
		v := b.value(n.Value)
		p.walk().grow(v)
		return
	}
	p := b.target(n.Target, true)
	switch n.Value.(type) {
	case *parser.Constant, *parser.Name:
		p.update(func(old func() value) value { return b.as(b.operate(op, old(), n.Value), b.Types[n.Target]) })
	default:
		v := b.as(b.operate(op, p.read(), n.Value), b.Types[n.Target])
		p.update(func(func() value) value { return v })
	}
}

func (b *body) set(p place, v value) {
	b.sets++
	if v = b.as(v, p.t); v.set != nil {
		b.keepSet(p.kept, v.set)
	} else if v.sent != nil {
		b.keepSent(p.kept, v.sent, p.t)
	}
	if p.local != nil {
		b.Set(p.local, v.v)
	}
	for i, x := range p.parts {
		b.set(x, v.parts[i])
	}
}

func (b *body) get(p place) value {
	v := value{t: p.t}
	if p.kept != nil {
		return b.loadKept(p.kept, p.t)
	}
	if p.local != nil {
		v.v = b.Get(p.local)
	}
	for _, x := range p.parts {
		v.parts = append(v.parts, b.get(x))
	}
	return v
}
