package front

import (
	"go/ast"
	"math/bits"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// programs builds the approval and clear entry functions.
func (u *unit) programs(app *App, entries []*entry) {
	app.Approval = &ir.Func{Name: "approval", Entry: true}
	b := newBody(u, app.Approval)
	b.note = "dispatch"
	b.at = u.span(u.file.Package, u.file.Name.End())
	var routed []*entry
	router := false
	for _, e := range entries {
		switch {
		case u.marks[e.decl][0].kind == "clear":
			c := newBody(u, app.Clear)
			c.enter(e)
			c.forbid(instructions(c.fn.Blocks), clearless, "E_CLEAR", "clear program")
		case e.router:
			b.enter(e)
			router = true
		default:
			routed = append(routed, e)
		}
	}
	if !router {
		b.dispatch(app, routed)
	}
}

// enter lowers one entry body in place. Entries are never callable, so their
// locals can share the slots of other entries.
func (b *body) enter(e *entry) {
	first := len(b.fn.Blocks) - 1
	skip := len(b.cur.Code)
	b.entry, b.slots = e, 0
	at, note := b.at, b.note
	if e.route.Signature != "" {
		b.decode(e)
	}
	b.note = ""
	b.run(e.function)
	b.at, b.note, b.entry = at, note, nil
	code := instructions(b.fn.Blocks[first:])[skip:]
	e.events = b.emitted(reachable(code))
	e.blocks = b.fn.Blocks[first:]
	if e.route.Readonly {
		b.forbid(code, writes, "E_READONLY", "readonly method")
	}
}

func (b *body) dispatch(app *App, entries []*entry) {
	var bare, methods []*entry
	for _, e := range entries {
		if e.bare {
			bare = append(bare, e)
		} else {
			methods = append(methods, e)
		}
	}
	if len(entries) == 0 {
		b.leave(ir.Trap, nil)
		return
	}
	miss := &ir.Block{}
	count := b.op("txn", []ir.Type{ir.Uint}, []string{"NumAppArgs"})[0]
	selected, zero := miss, miss
	if len(methods) > 0 {
		selected = &ir.Block{}
	}
	if len(bare) > 0 {
		zero = &ir.Block{}
	}
	b.branch(count, selected, zero)
	router := &ir.Router{Miss: miss}
	body := func(e *entry, slots int, start *ir.Block) {
		router.Routes = append(router.Routes, ir.Route{Selector: e.route.Selector, Args: slots, Allowed: e.masks(), Body: start})
		b.enter(e)
	}
	if len(methods) > 0 {
		b.start(selected)
		head := b.cur
		arg := b.op("txna", []ir.Type{ir.Bytes}, []string{"ApplicationArgs", "0"})[0]
		var to []*ir.Block
		var cases []ir.Const
		for _, e := range methods {
			cases = append(cases, ir.Const{Type: ir.Bytes, Data: e.route.Selector})
			to = append(to, &ir.Block{})
		}
		b.leave(ir.Match, []*ir.Value{arg}, append(append([]*ir.Block(nil), to...), miss)...)
		head.Cases = cases
		for i, e := range methods {
			b.start(to[i])
			b.permit(app, e)
			slots := b.supplied(e)
			start := &ir.Block{}
			b.leave(ir.Jump, nil, start)
			b.start(start)
			body(e, slots, start)
		}
	}
	if len(bare) > 0 {
		b.start(zero)
		for i, e := range bare {
			run, next := &ir.Block{}, miss
			if i+1 < len(bare) {
				next = &ir.Block{}
			}
			b.branch(b.allowed(e), run, next)
			b.start(run)
			body(e, 0, run)
			if next != miss {
				b.start(next)
			}
		}
	}
	b.start(miss)
	b.refuse(app.Miss)
	if (app.Miss == "reject") == (app.Action == "reject") {
		b.fn.Router = router
	}
}

func (b *body) refuse(policy string) {
	if policy == "reject" {
		b.leave(ir.Finish, []*ir.Value{b.flag(false)})
	} else {
		b.leave(ir.Trap, nil)
	}
}

// masks returns the bits of the allowed actions for a call and for a creation.
func (e *entry) masks() (masks [2]uint64) {
	for _, x := range e.route.Bindings {
		phase := 0
		if x.Create {
			phase = 1
		}
		masks[phase] |= 1 << x.Action
	}
	return masks
}

// allowed yields nonzero when the current phase and action match the route.
func (b *body) allowed(e *entry) *ir.Value {
	masks := e.masks()
	action := func() *ir.Value {
		return b.op("txn", []ir.Type{ir.Uint}, []string{"OnCompletion"})[0]
	}
	// ApplicationID is zero on creation.
	id := func() *ir.Value { return b.op("txn", []ir.Type{ir.Uint}, []string{"ApplicationID"})[0] }
	among := func(mask uint64) *ir.Value {
		if mask == 1 {
			return b.one("!", ir.Bool, action())
		}
		if mask&(mask-1) == 0 {
			return b.one("==", ir.Bool, action(), b.num(uint64(bits.TrailingZeros64(mask))))
		}
		return b.one("getbit", ir.Uint, b.num(mask), action())
	}
	switch {
	case masks[0] == masks[1]:
		return among(masks[0])
	case masks[1] == 0:
		return b.one("&&", ir.Bool, among(masks[0]), id())
	case masks[0] == 0:
		return b.one("&&", ir.Bool, among(masks[1]), b.one("!", ir.Bool, id()))
	}
	// select keeps its second operand when the condition is nonzero.
	mask := b.one("select", ir.Uint, b.num(masks[1]), b.num(masks[0]), id())
	return b.one("getbit", ir.Uint, mask, action())
}

func (b *body) permit(app *App, e *entry) {
	ok := b.allowed(e)
	if app.Action != "reject" {
		b.assert(ok, "")
		return
	}
	run, no := &ir.Block{}, &ir.Block{}
	b.branch(ok, run, no)
	b.start(no)
	b.refuse("reject")
	b.start(run)
}

// supplied checks the number of arguments, with the selector, and returns it. It
// is zero for a method that takes more.
func (b *body) supplied(e *entry) int {
	if e.route.Trailing {
		return 0
	}
	n := min(len(e.fn.Params)-e.transactions(), 15) + 1
	got := b.op("txn", []ir.Type{ir.Uint}, []string{"NumAppArgs"})[0]
	b.assert(b.one("==", ir.Bool, got, b.num(uint64(n))), "")
	return n
}

// bindings gives the source of each parameter, its name and its type.
func (u *unit) bindings(f *ast.FuncDecl) (all []avm.Span) {
	for _, field := range f.Type.Params.List {
		for _, id := range field.Names {
			all = append(all, u.span(id.Pos(), field.Type.End()))
		}
	}
	return all
}

// decode binds canonical values in order.
func (b *body) decode(e *entry) {
	before := e.transactions() // members still to bind
	slot := 0
	var tail *ir.Value
	places := b.bindings(e.decl)
	defer func() { b.arg = avm.Span{} }()
	for i, p := range e.fn.Params {
		b.arg = places[i]
		b.fn.Slots = max(b.fn.Slots, p.Slot+1)
		if p.Type == ir.Group {
			b.set(p, b.preceding(e.wire[i], before))
			before--
			continue
		}
		slot++
		if slot > 14 && e.tail != nil {
			if tail == nil {
				tail = b.op("txna", []ir.Type{ir.Bytes}, []string{"ApplicationArgs", "15"})[0]
				b.check(ir.Type(e.tail.wire), tail)
			}
			v := b.read(step{in: e.tail, field: slot - 15}, tail)
			if references[p.Type] != "" {
				v = b.resolve(p.Type, v)
			}
			b.set(p, v)
			continue
		}
		raw := b.op("txna", []ir.Type{ir.Bytes}, []string{"ApplicationArgs", itoa(slot)})[0]
		switch {
		case isRaw(p.Type):
			b.set(p, b.one(ir.OpView, p.Type, raw))
		case references[p.Type] != "":
			b.set(p, b.resolve(p.Type, b.accept("uint8", raw)))
		default:
			b.set(p, b.accept(p.Type, raw))
		}
	}
}
