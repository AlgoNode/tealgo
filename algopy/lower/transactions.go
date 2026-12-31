package lower

import (
	"slices"
	"strconv"
	"strings"

	"github.com/AlgoNode/tealgo/algopy/check"
	"github.com/AlgoNode/tealgo/algopy/syntax"
	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
	"github.com/tamnd/gopapy/parser"
)

// entries are the values of one parameter of an inner transaction. Without a
// count all of them are there.
type entries struct {
	list  []*ir.Value
	count *ir.Value
}

// sent is an inner transaction that ran.
type sent struct {
	at     int  // in its group
	last   bool // of its group. PuyaPy reads that one with itxn, where its index in the group is 0
	submit *ir.Instr
	saved  map[string]*ir.Value // members that a variable keeps
	of     *kept
}

// kept is a variable that holds an inner transaction, or its parameters.
type kept struct {
	count   map[string]*ir.Local // of parameters whose number of values can change
	list    map[string][]*ir.Local
	reads   map[string]*ir.Local
	at      int // of all transactions that the variable can hold, or -1
	last    bool
	submits []*ir.Instr
}

// read is the use of an array of the last inner transaction. No other one can
// have come before.
type read struct {
	block  *ir.Block
	in     *ir.Instr
	submit *ir.Instr // behind the value, or the variable that has it
	of     *kept
	node   any
}

func stackType(field string) ir.Type {
	if kind, _ := avm.Ops["itxn_field"].Field([]string{field}); kind == avm.Word {
		return ir.Uint
	}
	return ir.Bytes
}

// keep makes the locals of a variable with an inner transaction. The others
// that it is a copy of tell what it can hold too.
func (b *body) keep(name string, t check.Type) *kept {
	k := &kept{count: map[string]*ir.Local{}, list: map[string][]*ir.Local{}, reads: map[string]*ir.Local{}, at: -1}
	v := b.Inner[check.Var{Func: b.of, Name: name}]
	if v == nil {
		return k
	}
	if t.Set() {
		for _, p := range sorted(v.Sizes) {
			size := v.Sizes[p]
			if size.Least != size.Most {
				k.count[p] = b.NewLocal(name+"."+p, ir.Uint)
			}
			for range size.Most {
				k.list[p] = append(k.list[p], b.NewLocal(name+"."+p, stackType(check.Settable[p])))
			}
		}
		return k
	}
	for _, m := range sorted(v.Reads) {
		if m == "result" { // it is read later, like PuyaPy does it
			k.reads[m] = b.NewLocal(name+"."+m, ir.Bytes)
			continue
		}
		if f := t.Class.Members[m]; f == nil {
			if f = t.Up("algopy.itxn._Result").Class.Members[m]; f != nil && f[0].Property {
				k.reads[m] = b.NewLocal(name+"."+m, b.kind(f[0].Result, b.At))
			}
		} else if f[0].Property {
			k.reads[m] = b.NewLocal(name+"."+m, b.kind(f[0].Result, b.At))
		}
	}
	return k
}

func sorted[T any](m map[string]T) (names []string) {
	for name := range m {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// keepSet writes the parameters into a variable.
func (b *body) keepSet(k *kept, set map[string]entries) {
	for _, p := range sorted(k.list) {
		b.setEntries(k, p, set[p])
	}
}

func (b *body) setEntries(k *kept, p string, e entries) {
	for i, l := range k.list[p] {
		switch {
		case i < len(e.list):
			b.Set(l, e.list[i])
		case l.Type == ir.Uint:
			b.Set(l, b.Word(ir.Uint, 0))
		default:
			b.Set(l, b.Text(ir.Bytes, ""))
		}
	}
	if count := k.count[p]; count != nil && e.count != nil {
		b.Set(count, e.count)
	} else if count != nil {
		b.Set(count, b.Word(ir.Uint, uint64(len(e.list))))
	}
}

// keepSent notes an inner transaction, with the members that the function reads.
func (b *body) keepSent(k *kept, s *sent, t check.Type) {
	switch {
	case s.submit == nil || len(k.submits) > 0 && (k.at != s.at || k.last != s.last):
		k.at = -2 // it has several places
	case k.at != -2:
		k.at, k.last = s.at, s.last
	}
	k.submits = append(k.submits, s.submit)
	for _, m := range sorted(k.reads) {
		from := m
		if m == "result" {
			from = "last_log"
		}
		b.Set(k.reads[m], b.member(s, t, from, nil, nil).v)
	}
}

func (b *body) loadKept(k *kept, t check.Type) value {
	v := value{t: t}
	if !t.Set() {
		v.sent = &sent{saved: map[string]*ir.Value{}, of: k}
		for _, m := range sorted(k.reads) {
			v.sent.saved[m] = b.Get(k.reads[m])
		}
		return v
	}
	v.set = map[string]entries{}
	for _, p := range sorted(k.list) {
		var e entries
		for _, l := range k.list[p] {
			e.list = append(e.list, b.Get(l))
		}
		if k.count[p] != nil {
			e.count = b.Get(k.count[p])
		}
		v.set[p] = e
	}
	return v
}

// transaction runs a call that has to do with transactions.
func (b *body) transaction(n *parser.Call, f *check.Func, args []parser.Expr) (value, bool) {
	t := b.Types[n]
	a, _ := n.Func.(*parser.Attribute)
	on := check.Type{}
	if a != nil && f.Self {
		on = b.Types[a.Value]
	}
	switch {
	case f.Name == "algopy.itxn.submit_staged":
		b.staged = true
		b.itxn("itxn_submit", nil)
		return value{}, true
	case f.Name == "algopy.itxn.submit_txns":
		return value{t: t, parts: b.submit(n.Args)}, true
	case strings.HasSuffix(f.Name, ".__init__") && t.Set():
		return value{t: t, set: b.parameters(n, f, args, true)}, true
	case strings.HasSuffix(f.Name, ".__init__") && t.Group() != nil:
		if k, constant := b.Consts[args[0]]; constant && k.Known() && (k.Int.Sign() < 0 || !k.Int.IsInt64() || k.Int.Int64() >= check.MaxGroup) {
			b.Fail(args[0], "E_TYPE", "a group has %d places", check.MaxGroup)
		}
		return value{t: t, v: b.grouped(t, b.word(args[0], b.Word64))}, true
	case on.Group() != nil, on.Sent():
		return b.fieldOf(b.value(a.Value), f, args[0], n), true
	case on.Set():
		return b.changeSet(n, a, f, args), true
	}
	return value{}, false
}

// spot finds the locals behind a variable, or behind a part of it.
func (b *body) spot(e parser.Expr) place {
	path, _ := b.Origin(e)
	names := strings.Split(path, ".")
	p := b.locals[names[0]]
	for _, at := range names[1:] {
		i, _ := strconv.Atoi(at)
		p = p.parts[i]
	}
	return p
}

func (b *body) changeSet(n *parser.Call, a *parser.Attribute, f *check.Func, args []parser.Expr) value {
	switch a.Attr {
	case "set":
		set := b.parameters(n, f, args, false)
		k := b.spot(a.Value).kept
		for _, p := range sorted(set) {
			b.setEntries(k, p, set[p])
		}
		return value{}
	case "copy":
		return b.value(a.Value)
	case "submit":
		all := b.submit(append(b.escort(a.Value), a.Value))
		return all[len(all)-1]
	}
	// stage: whether a group begins is only known when the program runs.
	b.staged = true
	var begin *ir.Value // PuyaPy asks this first
	if _, constant := b.Consts[args[0]]; args[0] != nil && !constant {
		begin = b.truth(args[0])
	}
	v := b.begun(a.Value)
	if k, constant := b.Consts[args[0]]; args[0] == nil || constant && k.Known() {
		b.itxn(map[bool]string{true: "itxn_begin", false: "itxn_next"}[k.True()], nil)
	} else {
		first, more, next := &ir.Block{}, &ir.Block{}, &ir.Block{}
		b.Leave(ir.Branch, []*ir.Value{begin}, first, more)
		for i, at := range []*ir.Block{first, more} {
			b.Start(at)
			b.itxn([]string{"itxn_begin", "itxn_next"}[i], nil)
			b.Leave(ir.Jump, nil, next)
		}
		b.Start(next)
	}
	b.fields(v)
	return value{}
}

// grouped checks the type of a transaction in the group.
func (b *body) grouped(t check.Type, at *ir.Value) *ir.Value {
	if k := t.Group(); k.Number != 0 {
		got := b.Imm("gtxns", ir.Uint, []string{"TypeEnum"}, at)
		b.Do("assert", b.Op("==", ir.Bool, got, b.Word(ir.Uint, k.Number))).Message = "transaction type is " + k.Name
	}
	return at
}

// preceding finds a transaction that is an argument: one of those right before
// the call.
func (b *body) preceding(t check.Type, places int) *ir.Value {
	at := b.Op("-", ir.Uint, b.txn("GroupIndex", ir.Uint), b.Word(ir.Uint, uint64(places)))
	return b.grouped(t, at)
}

// parameters evaluates the arguments in the order of the source, but the fee
// of a new transaction first, like PuyaPy does it.
func (b *body) parameters(n *parser.Call, f *check.Func, args []parser.Expr, start bool) map[string]entries {
	order := written(n, args)
	fee := slices.IndexFunc(f.Params, func(p check.Param) bool { return p.Name == "fee" })
	if at := slices.Index(order, fee); start && at > 0 {
		order = slices.Insert(slices.Delete(order, at, at+1), 0, fee)
	}
	out := map[string]entries{}
	for _, i := range order {
		p := f.Params[i]
		out[p.Name] = b.entries(args[i], p)
	}
	if start && args[fee] == nil {
		out["fee"] = entries{list: []*ir.Value{b.Word(ir.Uint, 0)}}
	}
	return out
}

// entries evaluates the values of one parameter.
func (b *body) entries(x parser.Expr, p check.Param) (e entries) {
	defer b.here(x)()
	to := stackType(check.Settable[p.Name])
	add := func(v *ir.Value) {
		if v.Type != to {
			v = b.Op(ir.OpView, to, v)
		}
		e.list = append(e.list, v)
	}
	of := p.Type
	for of.Class == nil && len(of.Args) > 0 {
		of = of.Args[0]
	}
	switch k, constant := b.Consts[x]; {
	case of.Is("algopy.Account") && constant:
		add(b.texts(k, check.Type{Class: b.Bytes.Class}, func(text string) string { return b.address(x, text) }).v)
	case !b.Types[x].Tuple():
		add(b.word(x, of))
	case p.Name == "app_args":
		var all []*ir.Value
		for _, v := range b.value(x).parts {
			all = append(all, b.rawValue(v, x))
		}
		for _, v := range all {
			add(v)
		}
	default:
		of := b.Bytes
		if p.Type.Is("builtins.tuple") {
			of = p.Type.Args[0]
		}
		for _, v := range b.value(x).parts {
			add(b.as(v, of).v)
		}
	}
	return e
}

func (b *body) itxn(op string, imm []string, args ...*ir.Value) *ir.Instr {
	in := &ir.Instr{Op: op, Imm: imm, Args: args}
	b.nested(in)
	b.Add(in)
	return in
}

// escort gives the transactions that a call of a method takes. They go into
// its group, as they are now.
func (b *body) escort(x parser.Expr) (list []parser.Expr) {
	if call, made := x.(*parser.Call); made {
		if t := b.Typed[call]; t != nil {
			for i, p := range t.Params {
				if p.Group() != nil {
					list = append(list, t.Args[i])
				}
			}
		}
		return list
	}
	name, _ := b.Origin(x)
	if v := b.Inner[check.Var{Func: b.of, Name: name}]; v != nil {
		return slices.Clone(v.Group)
	}
	return nil
}

// begun evaluates the parameters of an inner transaction for a submission. PuyaPy
// begins it first, and its program then fails if they send another one.
func (b *body) begun(x parser.Expr) value {
	defer func(old parser.Expr) { b.open = old }(b.open)
	if _, made := x.(*parser.Call); made {
		b.open = x
	}
	return b.value(x)
}

// submit sends a group of inner transactions.
func (b *body) submit(list []parser.Expr) (out []value) {
	var sets []value
	for _, x := range list {
		sets = append(sets, b.begun(x))
	}
	return b.send(sets)
}

// result is the type of a transaction after its submission.
func result(t check.Type) check.Type {
	f := t.Class.Members["submit"]
	if f == nil {
		return t // of a call that names a method
	}
	out := f[0].Result
	if len(out.Args) > 0 {
		out.Args = t.Args
	}
	return out
}

func (b *body) send(sets []value) (out []value) {
	for i, s := range sets {
		if i == 0 {
			b.itxn("itxn_begin", nil)
		} else {
			b.itxn("itxn_next", nil)
		}
		b.fields(s)
	}
	in := b.itxn("itxn_submit", nil)
	for i, s := range sets {
		out = append(out, value{t: result(s.t), sent: &sent{at: i, last: i == len(sets)-1, submit: in}})
	}
	return out
}

func (b *body) fields(s value) {
	if k := s.t.Kind(); k.Number != 0 {
		b.itxn("itxn_field", []string{"TypeEnum"}, b.Word(ir.Uint, k.Number))
	}
	for _, p := range sorted(s.set) {
		e := s.set[p]
		for i, v := range e.list {
			field := []string{check.Settable[p]}
			if e.count == nil {
				b.itxn("itxn_field", field, v)
				continue
			}
			yes, next := &ir.Block{}, &ir.Block{}
			b.Leave(ir.Branch, []*ir.Value{b.Op(">", ir.Bool, e.count, b.Word(ir.Uint, uint64(i)))}, yes, next)
			b.Start(yes)
			b.itxn("itxn_field", field, v)
			b.Leave(ir.Jump, nil, next)
			b.Start(next)
		}
	}
}

// fieldOf reads a member of a transaction. An index is there for an array.
func (b *body) fieldOf(v value, f *check.Func, index parser.Expr, node any) value {
	if v.t.Group() == nil {
		return b.member(v.sent, v.t, f.Name[strings.LastIndex(f.Name, ".")+1:], index, node)
	}
	out := value{t: f.Result}
	switch {
	case f.Code == "GroupIndex":
		out.v = v.v
	case index == nil:
		out.v = b.Imm("gtxns", b.kind(f.Result, node), []string{f.Code}, v.v)
	default:
		at := b.word(index, b.Word64)
		out.v = b.Imm("gtxnsas", b.kind(f.Result, node), []string{f.Code}, v.v, at)
	}
	return out
}

// member reads a member of an inner transaction that ran.
func (b *body) member(s *sent, t check.Type, name string, index parser.Expr, node any) value {
	if name == "result" {
		raw := s.saved[name]
		if raw == nil {
			raw = b.member(s, t, "last_log", nil, node).v
		}
		return b.returned(raw, t.Args[0])
	}
	f := t.Class.Members[name]
	if f == nil {
		f = t.Up("algopy.itxn._Result").Class.Members[name]
	}
	out := value{t: f[0].Result}
	if s.saved != nil && f[0].Property {
		if out.v = s.saved[name]; out.v == nil {
			b.Fail(node, syntax.Unsupported, "this member of an inner transaction cannot be used here")
		}
		return out
	}
	kind, field := b.kind(out.t, b.At), f[0].Code
	at, last := s.at, s.last
	if s.of != nil {
		if s.of.at < 0 {
			b.Fail(node, syntax.Unsupported, "an array of this inner transaction is not known here, use the variable of its submission")
		}
		at, last = s.of.at, s.of.last
	}
	op, imm := "gitxn", []string{strconv.Itoa(at), field}
	if last {
		op, imm = "itxn", imm[1:]
	}
	if f[0].Property {
		out.v = b.Imm(op, kind, imm)
		return out
	}
	if k, constant := b.Consts[index]; constant && k.Known() && k.Int.IsInt64() && k.Int.Int64() >= 0 && k.Int.Int64() < 256 {
		out.v = b.Imm(op+"a", kind, append(imm, k.Int.String()))
	} else {
		out.v = b.Imm(op+"as", kind, imm, b.word(index, b.Word64))
	}
	b.reads = append(b.reads, read{b.Cur, b.Cur.Code[len(b.Cur.Code)-1], s.submit, s.of, node})
	return out
}

// nested notes what runs inside of the parameters of an inner transaction.
func (b *body) nested(in *ir.Instr) {
	if b.open != nil {
		b.inner = append(b.inner, inner{in, b.open})
	}
}

// inner is an operation that runs while PuyaPy has begun a transaction.
type inner struct {
	in *ir.Instr
	at parser.Expr
}

// refuse finds inner transactions in the parameters of others.
func (u *unit) refuse() {
	sends := map[*ir.Func]bool{}
	for again := true; again; {
		again = false
		for f := range u.functions() {
			for _, block := range f.Blocks {
				for _, in := range block.Code {
					if !sends[f] && (strings.HasPrefix(in.Op, "itxn_") || in.Op == ir.OpCall && sends[in.Callee]) {
						sends[f], again = true, true
					}
				}
			}
		}
	}
	for _, i := range u.inner {
		if i.in.Op != ir.OpCall || sends[i.in.Callee] {
			u.Guard(func() {
				u.Fail(i.at, "E_INNER", "the parameters of an inner transaction send another one, give them to a variable first")
			})
		}
	}
}

// stale refuses to read an array of an inner transaction where another one can
// have run since.
func (b *body) stale() {
	from, alive := map[*ir.Block][]*ir.Block{}, b.alive()
	for _, block := range b.Fn.Blocks {
		if !alive[block] {
			continue
		}
		for _, to := range block.To {
			from[to] = append(from[to], block)
		}
	}
	for _, r := range b.reads {
		submits, seen, ok := []*ir.Instr{r.submit}, map[*ir.Block]bool{}, true
		if r.of != nil { // all assignments are known now
			submits, ok = r.of.submits, r.of.at >= 0
		}
		var back func(block *ir.Block, code []*ir.Instr)
		back = func(block *ir.Block, code []*ir.Instr) {
			for _, in := range slices.Backward(code) {
				if in.Op == ir.OpCall || in.Op == "itxn_submit" {
					ok = ok && slices.Contains(submits, in)
					return
				}
			}
			for _, p := range from[block] {
				if !seen[p] {
					seen[p] = true
					back(p, p.Code)
				}
			}
		}
		back(r.block, r.block.Code[:slices.Index(r.block.Code, r.in)])
		if !ok {
			b.Guard(func() {
				b.Fail(r.node, "E_INNER", "another inner transaction or the call of a function can come before this, read the array earlier")
			})
		}
	}
}
