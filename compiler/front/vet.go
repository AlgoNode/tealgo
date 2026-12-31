package front

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"math/bits"
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// This file has the static checks of tealgo vet, see docs/VET.md. They follow
// the paths of each entry with explore. A place is an instruction that relies
// on something, such as the amount of a deposit. It is reported if a path goes
// through it to an approval and nothing on that path tests what its rule names.
// A test does not count if both of its ways do the same.

// Finding is one result of the static checks. Its ID is the name of the rule.
type Finding struct {
	Diagnostic
	Hint    bool // a question, not sure enough to act on
	Repair  string
	Methods []string // that lead there, by signature or name
	Style   bool     // about the form of the source and not about safety, always a hint
	Edits   []Edit   // that do what the repair of such a hint says, but for an import

	span avm.Span
}

// Level is finding or hint.
func (f Finding) Level() string {
	if f.Hint {
		return "hint"
	}
	return "finding"
}

func (f Finding) String() string {
	return fmt.Sprintf("%s:%d:%d: %s: %s: %s. Repair: %s", f.File, f.Line, f.Col, f.Level(), f.ID, f.Reason, f.Repair)
}

// Rules of the static checks.
const (
	groupReceiver  = "group-receiver"
	groupAsset     = "group-asset"
	groupPlace     = "group-place"
	openUpdate     = "open-update"
	openDelete     = "open-delete"
	openWrite      = "open-write"
	localAccount   = "local-account"
	payoutAddress  = "payout-address"
	openPayout     = "open-payout"
	closeAddress   = "close-address"
	feeChoice      = "fee-choice"
	innerFee       = "inner-fee"
	callerConstant = "caller-constant"
	divideFirst    = "divide-first"
	tooLarge       = "too-large"
)

// Limits for one run, as in mostStates and mostNodes. An entry with too many
// paths for the first ones is followed again with the second ones. What comes of
// that is no more than a hint, because one state then stands for many paths.
var vetLimits = []struct{ states, nodes int }{{8, 1 << 12}, {1, 1 << 14}}

// checked is one entry of an application as the checks need it.
type checked struct {
	name     string
	params   []*ir.Local
	from     *ir.Block
	fn       *ir.Func // that has the block
	at       avm.Span
	bindings []Binding // none for a router, a clear or a signature program
	router   bool
	signs    bool
	replaced map[*ir.Instr]bool // see unit
	gone     bool               // a clear program, which runs when the local state goes
}

// concern is where a path relies on something.
type concern struct {
	rule   string
	span   avm.Span
	member *term  // whose amount counts
	amount uint   // the risk of this amount, which has the span
	needs  uint   // a test of any of these settles it
	paid   bool   // and so does a test of what another member of the group does
	key    string // of a setting
}

// watch is what explore looks for on the paths of one entry.
type watch struct {
	entry  *checked
	action int       // the OnCompletion of this run, or negative if it can be any
	method *ir.Const // the first argument of this run, or nil if it can be any

	bits    map[string]uint // of what tests can depend on, by name
	inputs  uint            // those of arguments and references
	settles uint            // those of group members that a use settles
	paid    uint            // see concern
	amounts map[uint]*amount

	divisors map[string]bool // keys of global state that something is divided by
	numbers  map[string]bool // keys of global state that are read as the ID of an asset or application
	passing  map[string]bool // keys of state that get different values, see switches

	reads  map[*ir.Instr]bool // one field of the call or the group, and nothing else
	direct map[*term]bool     // terms with exactly the value of one
	given  map[*term]bool     // those of an argument that is no reference
	stale  bool               // state may have changed on this path
	lost   bool               // there are too many paths
}

// amount is what a member of the group pays.
type amount struct {
	member *term
	field  string
	span   avm.Span // of the first read
}

const (
	caller  uint = 1
	nothing uint = 1 << 63 // no test settles it

	mostBits = 62

	written = "written" // stands next to the scratch slots of a path
)

func newWatch(e *checked, action int, method *ir.Const) *watch {
	return &watch{entry: e, action: action, method: method, bits: map[string]uint{}, amounts: map[uint]*amount{},
		divisors: map[string]bool{}, numbers: map[string]bool{}, passing: map[string]bool{}, reads: map[*ir.Instr]bool{}, direct: map[*term]bool{}, given: map[*term]bool{}}
}

// bit returns the risk of a name, or none if there are too many.
func (w *watch) bit(name string, of ...*term) uint {
	for _, t := range of {
		name += fmt.Sprint(" ", t.id)
	}
	b, ok := w.bits[name]
	if !ok && len(w.bits) < mostBits {
		b = 2 << len(w.bits)
		w.bits[name] = b
	}
	return b
}

// dull tells whether a function only computes. Its result depends on all of its
// arguments, and nobody follows it there. A short one is followed.
func (x *explorer) dull(f *ir.Func) bool {
	if layoutCheck(f) {
		return true
	}
	for _, b := range f.Blocks {
		if b.Exit == ir.Trap {
			return false
		}
		for _, in := range b.Code {
			if in.Op == ir.OpCall && !x.harmless[in.Callee] || in.Op == "assert" || touches(in.Op) {
				return false
			}
		}
	}
	return len(f.Blocks) > 1
}

// touches tells whether an operation reads or changes more than its operands.
func touches(op string) bool {
	return op == ir.OpDefaultFee || changes(op) || slices.ContainsFunc([]string{"txn", "gtxn", "global", "block", "store", "gload", "gaid", "log", "arg",
		"ed25519", "ecdsa", "falcon"}, func(prefix string) bool { return strings.HasPrefix(op, prefix) })
}

// changes tells whether an operation can have another result after a write or an
// inner transaction, or makes one.
func changes(op string) bool {
	return slices.ContainsFunc([]string{"itxn", "gitxn", "app_", "box_", "asset_", "acct_", "voter_", "online_", "balance", "min_balance", "load"},
		func(prefix string) bool { return strings.HasPrefix(op, prefix) })
}

// known returns what an entry can take for granted.
func (w *watch) known(op string, in *ir.Instr) (ir.Const, bool) {
	switch {
	case op == "txn" && in.Imm[0] == "OnCompletion" && w.action >= 0:
		return ir.Const{Type: ir.Uint, Word: uint64(w.action)}, true
	case selects(op, in) && w.method != nil:
		return *w.method, true
	case op == "global" && in.Imm[0] == "ZeroAddress":
		return zeroAddress, true
	}
	return ir.Const{}, false
}

// selects tells whether an operation reads the first argument.
func selects(op string, in *ir.Instr) bool {
	return op == "txna" && in.Imm[0] == "ApplicationArgs" && in.Imm[1] == "0"
}

var zeroAddress = ir.Const{Type: ir.Address, Data: strings.Repeat("\x00", 32)}

var receiverOf = map[string]string{"Amount": "Receiver", "AssetAmount": "AssetReceiver"}

// source returns the risks of an instruction that reads the call or the group,
// and whether the result can differ from one time to the next.
func (w *watch) source(op string, in *ir.Instr, args []*term) (uint, bool) {
	if names(in) {
		w.reads[in] = in.Op != "global"
		return caller, false
	}
	list := ""
	if len(in.Imm) > 0 {
		list = in.Imm[0]
	}
	switch {
	case op == "ecdsa_pk_recover": // whose signature it is, like Sender
		return caller, false
	case strings.HasPrefix(op, "arg"), strings.HasPrefix(op, "txna") && slices.Contains([]string{"ApplicationArgs", "Accounts", "Applications", "Assets"}, list):
		b := w.bit(op+strings.Join(in.Imm, " "), args...)
		w.reads[in] = true
		w.inputs |= b
		return b, false
	case strings.HasPrefix(op, "gtxns"):
		b := w.bit(list, args[0])
		switch list {
		case "Receiver", "AssetReceiver", "ApplicationID":
			w.paid |= b
			w.settles |= b
		case "XferAsset":
			w.settles |= b
		case "Amount", "AssetAmount":
			if w.amounts[b] == nil && b != 0 {
				w.amounts[b] = &amount{args[0], list, avm.Span{Start: math.MaxInt}}
			}
		}
		w.reads[in] = true
		return b, false
	case op == "global" && list == "GroupSize":
		return w.bit(list), false
	}
	return 0, w.stale && changes(op)
}

// shown returns the innermost place on the path that an author wrote. Code of
// the compiler and of its library stands for the call.
func (p *route) shown(in *ir.Instr) avm.Span {
	span := in.Span
	for i := len(p.frames) - 1; i > 0; i-- {
		if f := p.frames[i].fn; !f.Library && !strings.HasPrefix(f.Name, ".") && !strings.HasPrefix(f.Name, "avm.") {
			break
		}
		span = p.frames[i-1].block.Code[p.frames[i-1].at-1].Span
	}
	return span
}

// read follows a value back to the input or field that it is a part of.
func (w *watch) read(t *term) *term {
	for !w.direct[t] {
		if len(t.args) == 0 || !slices.Contains([]string{"extract", "extract3", "substring", "substring3", "btoi", "itob", "extract_uint16", "extract_uint32", "extract_uint64"}, t.op) {
			return nil
		}
		t = t.args[0]
	}
	return t
}

// sized is what a comparison by size of an input depends on.
func (w *watch) sized(inputs uint) uint { return w.bit(fmt.Sprint("size ", inputs)) }

// ordered returns the risks of a value in a comparison by size. That one says
// nothing about an asset, or about an address in the same input.
func (w *watch) ordered(t *term) uint {
	if known := t.risks & (w.inputs | w.settles); w.read(t) != nil && known != 0 {
		return t.risks&^known | w.sized(known)
	}
	return t.risks
}

// weigh notes what a test with the ways yes and no depends on. A comparison of an
// input or a field itself says something only if unequal values are refused.
func (w *watch) weigh(n *test, t *term, yes, no int) {
	if w == nil {
		return
	}
	w.relies(n, t)
	n.risks |= w.compared(t) | w.placed(t)
	if m, known := t.missing(); known {
		n.clear = yes
		if m == 0 {
			n.clear = no
		}
		n.clear++
	}
	if n.odd = no; t.op == "not" {
		t, n.odd = t.args[0], yes
	}
	if t.op == "==" || t.op == "b==" {
		n.exact |= w.placed(t)
		for _, a := range t.args {
			if w.read(a) != nil {
				n.exact |= a.risks
			}
		}
	}
}

// relies notes the amounts that a value or a test depends on.
func (w *watch) relies(n *test, t *term) {
	for rest := t.risks; rest != 0; rest &= rest - 1 {
		b := uint(1) << bits.TrailingZeros(rest)
		if a := w.amounts[b]; a != nil {
			w.add(n, concern{rule: groupReceiver, member: a.member, amount: b, needs: w.bit(receiverOf[a.field], a.member)})
			if a.field == "AssetAmount" {
				w.add(n, concern{rule: groupAsset, member: a.member, amount: b, needs: w.bit("XferAsset", a.member)})
			}
			if place := w.placed(a.member); place != 0 { // two calls can name the same one
				w.add(n, concern{rule: groupPlace, member: a.member, amount: b,
					needs: place | w.bit("GroupSize") | w.bit("GroupIndex", a.member) | w.bit("TxID", a.member)})
			}
		}
	}
}

func (w *watch) add(n *test, p concern) {
	if p.needs != 0 && !slices.Contains(n.concerns, p) {
		n.concerns = append(n.concerns, p)
	}
}

// look inspects an instruction before it runs. It returns a value if the
// instruction can fail because of it.
func (w *watch) look(x *explorer, p *route, n *test, in *ir.Instr, args []*term) *term {
	w.stale = p.scratch[written] != nil
	what, key, op := writes.of(in), 0, in.Op // the operand that names the account or the box
	if strings.HasPrefix(op, "app_box_") {
		key = 1
	}
	note := func(rule string, needs uint) { w.add(n, concern{rule: rule, span: p.shown(in), needs: needs}) }
	if what != "" || op == "itxn_field" {
		for _, a := range args {
			w.relies(n, a)
			n.met |= a.risks & w.settles
		}
	}
	if op == "itxn_field" && (in.Imm[0] == "ApplicationArgs" || in.Imm[0] == "Accounts") {
		n.met |= args[0].risks & caller // the called application decides about him
	}
	w.ask(x, p, n, in, args)
	switch {
	case op == "gtxns" && receiverOf[in.Imm[0]] != "":
		_, _ = w.source(op, in, args)
		b := w.bit(in.Imm[0], args[0])
		if a := w.amounts[b]; a != nil && p.shown(in).Start < a.span.Start {
			a.span = p.shown(in)
		}
		n.pays |= b
	case op == "==" || op == "!=":
		for i, a := range args {
			if o := args[1-i]; a.risks&caller != 0 && w.read(a) != nil && o.word != nil && o.word.Data == zeroAddress.Data {
				note(callerConstant, caller)
			}
		}
	case op == "itxn_field" || op == ir.OpDefaultFee:
		w.field(in, args, note)
		if op == ir.OpDefaultFee {
			break
		}
		keep := func(name string, t *term) {
			if p.scratch == nil {
				p.scratch = map[any]*term{}
			}
			p.scratch[name] = t
		}
		switch name := strings.TrimPrefix(in.Imm[0], "Asset"); name {
		case "Receiver":
			keep("at", x.constant(ir.Const{Type: ir.Uint, Word: uint64(p.shown(in).Start)}))
			keep(name, args[0])
		case "Amount", "Sender": // a clawback counts as the sender
			keep(name, args[0])
		}
	case op == "itxn_next" || op == "itxn_submit":
		w.payout(p, n, p.shown(in))
	case op == "app_local_put" || op == "app_local_del":
		if a := w.read(args[0]); a != nil && a.risks&w.inputs != 0 && a.risks&caller == 0 {
			note(localAccount, caller|a.risks)
		}
	case op == "app_global_put" || op == "box_put" || op == "box_replace" || op == "app_box_put" || op == "app_box_replace":
		if v := w.read(args[len(args)-1]); v != nil && v.risks&w.inputs != 0 && args[key].word != nil {
			w.add(n, concern{rule: openWrite, span: p.shown(in), needs: caller, paid: true})
		}
	case (op == "*" || op == "b*" || op == "mulw") && in.Note == "":
		for i, a := range args {
			if d := quotient(a); d != nil && d.args[len(d.args)-1] != args[1-i] {
				note(divideFirst, nothing)
			}
		}
	}
	if what != "" || op == "itxn_submit" {
		if p.scratch == nil {
			p.scratch = map[any]*term{}
		}
		p.scratch[written] = x.flag(true)
	}
	switch op {
	case "-", "b-":
		return args[0].risky()
	case "box_extract", "box_replace", "box_splice", "box_resize", "app_box_extract", "app_box_replace", "app_box_splice", "app_box_resize":
		return args[key].risky()
	}
	return nil
}

func (t *term) risky() *term {
	if t.risks == 0 {
		return nil
	}
	return t
}

// payout looks at an inner transaction when it is complete. One of nothing, or
// from an account to itself, costs nobody.
func (w *watch) payout(p *route, n *test, span avm.Span) {
	to, amount := p.scratch["Receiver"], p.scratch["Amount"]
	if to != nil && amount != nil && !amount.is(0) && to != p.scratch["Sender"] {
		if at := p.scratch["at"]; at.word != nil { // otherwise several places give the same one
			span.Start = int(at.word.Word)
		}
		if to.op == "select" { // or zero, if there is none
			to = to.args[1]
		}
		switch { // the account of an application
		case to.op == "app_params_get":
			to = to.args[0]
		case to.op == "sha512_256" && to.args[0].op == "concat":
			to = to.args[0].args[1]
		}
		switch a := w.read(to); {
		case a == nil:
		case a.risks&w.inputs != 0:
			w.add(n, concern{rule: payoutAddress, span: span, needs: caller | a.risks, paid: true})
		case a.risks&caller != 0 && (w.input(amount) || amount.holds()):
			w.add(n, concern{rule: openPayout, span: span, needs: caller | amount.risks, paid: true})
		}
	}
	for _, name := range []string{"Receiver", "Amount", "Sender", "at"} {
		delete(p.scratch, name)
	}
}

// field looks at a field of an inner transaction.
func (w *watch) field(in *ir.Instr, args []*term, note func(string, uint)) {
	name := "Fee"
	if in.Op == "itxn_field" {
		name = in.Imm[0]
	}
	switch name {
	case "CloseRemainderTo", "AssetCloseTo", "RekeyTo":
		if a := w.read(args[0]); a != nil && a.risks&(w.inputs|caller) != 0 {
			note(closeAddress, caller|a.risks)
		}
	case "Fee":
		switch {
		case len(args) > 0 && args[0].is(0):
		case len(args) > 0 && args[0].risks&w.inputs != 0:
			note(feeChoice, caller)
		default:
			note(innerFee, caller)
		}
	}
}

// quotient returns the division that a value is the result of. The quotient of a
// product is left out, because something has to be divided before a third factor.
// So are halves and other shifts, and the pattern of the compiler for shorts.
func quotient(t *term) *term {
	for len(t.args) > 0 && (t.op == "itob" || t.op == "btoi" || t.op == "extract") {
		t = t.args[0]
	}
	if !slices.Contains([]string{"/", "b/", "divw", "divmodw"}, t.op) || slices.ContainsFunc(t.args[:len(t.args)-1], (*term).product) || t.args[0].op == "b~" {
		return nil
	}
	by := t.args[len(t.args)-1]
	for by.op == "itob" || by.op == "b+" && by.args[1].word != nil && by.args[1].word.Data == "" { // Big adds nothing, to drop the zeros
		by = by.args[0]
	}
	if by := by.word; by != nil {
		ones := bits.OnesCount64(by.Word)
		for _, c := range []byte(by.Data) {
			ones += bits.OnesCount8(c)
		}
		if ones == 1 {
			return nil
		}
	}
	return t
}

func (t *term) product() bool {
	return t.within(func(t *term) bool {
		return slices.Contains([]string{"+", "-", "b+", "b-", "addw", "itob", "btoi", "extract", "concat"}, t.op)
	}, func(t *term) bool { return slices.Contains([]string{"*", "b*", "mulw", "exp", "expw"}, t.op) })
}

// reach returns the nodes that can lead to one of the goals without a good test
// of any of the risks. At such a test all ways must lead there, or the odd one if
// only that counts.
func reach(before map[*test][]*test, goals []*test, risk uint) map[*test]bool {
	bad, todo := map[*test]bool{}, []*test{}
	add := func(n *test) {
		if !bad[n] && n.met&risk == 0 {
			bad[n] = true
			todo = append(todo, n)
		}
	}
	for _, n := range goals {
		add(n)
	}
	for len(todo) > 0 {
		to := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		for _, n := range before[to] {
			switch {
			case n.risks&risk == 0:
				add(n)
			case n.risks&risk&^n.exact == 0:
				if bad[n.to[n.odd]] {
					add(n)
				}
			case !slices.ContainsFunc(n.to, func(o *test) bool { return !bad[o] }):
				add(n)
			}
		}
	}
	return bad
}

// checkable lists the entries for the static checks.
func (u *unit) checkable(app *App, entries []*entry) (list []checked) {
	if app.Signature != nil {
		return []checked{{fn: app.Approval, from: app.Approval.Blocks[0], signs: true}}
	}
	for _, e := range entries {
		c := checked{name: cmp.Or(e.route.Signature, e.fn.Name), params: e.fn.Params, from: e.blocks[0], fn: app.Approval,
			at: u.span(e.decl.Name.Pos(), e.decl.Name.End()), bindings: e.route.Bindings, router: e.router, replaced: u.replaced}
		if u.marks[e.decl][0].kind == "clear" {
			c.fn, c.gone = app.Clear, true
		}
		list = append(list, c)
	}
	return list
}

func within(nodes []*test, set map[*test]bool) []*test {
	return slices.DeleteFunc(slices.Clone(nodes), func(n *test) bool { return !set[n] })
}

// judge returns the places that some path reaches without what they need.
func (w *watch) judge(x *explorer) (found []concern) {
	before, seen := map[*test][]*test{}, map[*test]bool{x.entry: true}
	var accepting []*test
	at, reads := map[concern][]*test{}, map[uint][]*test{}
	for todo := []*test{x.entry}; len(todo) > 0; {
		n := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if n.accept != nil {
			accepting = append(accepting, n)
		}
		for _, p := range n.concerns {
			at[p] = append(at[p], n)
		}
		for rest := n.pays; rest != 0; rest &= rest - 1 {
			b := uint(1) << bits.TrailingZeros(rest)
			reads[b] = append(reads[b], n)
		}
		for _, to := range n.to {
			before[to] = append(before[to], n)
			if !seen[to] {
				seen[to] = true
				todo = append(todo, to)
			}
		}
	}
	after := map[uint]map[*test]bool{}
	for p, nodes := range at {
		risk := p.needs
		if p.paid {
			risk |= w.paid
		}
		if after[risk] == nil {
			after[risk] = reach(before, accepting, risk)
		}
		bad := reach(before, within(nodes, after[risk]), risk)
		if p.amount != 0 { // where several paths met, a value can stand for an amount that this one did not read
			bad = reach(before, within(reads[p.amount], bad), risk)
		}
		if bad[x.entry] {
			found = append(found, p)
		}
	}
	can := reach(before, accepting, 0)
	for n := range seen {
		if w.entry.gone {
			break
		}
		if n.clear > 0 && can[n.to[n.clear-1]] && !can[n.to[2-n.clear]] {
			found = append(found, concern{rule: clearedLocal, span: n.span})
		}
	}
	return once(slices.DeleteFunc(found, func(p concern) bool { return p.rule == openChange && w.passing[p.key] }))
}

// once keeps one open-change, and none if another rule says more about who
// calls. A method that sets five settings has one mistake.
func once(found []concern) []concern {
	first := -1
	for i, p := range found {
		switch {
		case p.rule == openChange && (first < 0 || p.span.Start < found[first].span.Start):
			first = i
		case p.rule != openChange && p.rule != growing && p.rule != zeroSetting && p.rule != smallID && p.needs&caller != 0 && p.needs != nothing:
			first = len(found)
		}
		if first == len(found) {
			break
		}
	}
	at, numbers := 0, map[uint]int{} // the first use of a number says it
	for _, p := range found {
		if at, seen := numbers[p.needs]; p.rule == smallID && p.key == "" && (!seen || p.span.Start < at) {
			numbers[p.needs] = p.span.Start
		}
	}
	return slices.DeleteFunc(found, func(p concern) bool {
		at++
		return p.rule == openChange && at-1 != first || p.rule == smallID && p.key == "" && p.span.Start != numbers[p.needs]
	})
}

// Vet runs the static checks. It must come before a pass changes the programs.
func (a *App) Vet() []Finding {
	all := map[string]*Finding{}
	add := func(method string, w *watch, p concern, member string, coarse bool) {
		if p.amount != 0 {
			p.span = w.amounts[p.amount].span
		}
		key := fmt.Sprint(p.rule, " ", p.span.Start)
		f, text := all[key], texts[p.rule]
		if f == nil {
			f = &Finding{Hint: text.hint || coarse, Diagnostic: a.At(p.span.Start, p.rule, strings.ReplaceAll(text.reason, "MEMBER", member)),
				Repair: strings.ReplaceAll(text.repair, "MEMBER", member), span: p.span}
			all[key] = f
		}
		f.Hint = f.Hint && (text.hint || coarse)
		if method != "" && !slices.Contains(f.Methods, method) {
			f.Methods = append(f.Methods, method)
		}
	}
	facts := map[*ir.Func]*explorer{}
	divisors, numbers, grown, later := map[string]bool{}, map[string]bool{}, map[string]bool{}, []concern{}
	for i := range a.entries {
		e := &a.entries[i]
		if facts[e.fn] == nil {
			facts[e.fn] = newExplorer(e.fn, newWatch(e, -1, nil), false)
		}
		var known []ir.Const
		if e.router {
			known = a.selectors()
		}
		runs, method := e.runs(known), ""
		for n := 0; n < len(runs); n++ {
			run := runs[n]
			w := newWatch(e, run.action, run.method)
			x := facts[e.fn].again(w, run.coarse)
			p := &route{frames: []frame{{fn: e.fn, block: e.from, values: map[any]*term{}}}, truth: map[any]*term{}}
			if id := x.make("txn", "ApplicationID 0", 0, false); !run.creates && !e.signs {
				p.truth[id], p.truth[x.limit("==", id, x.constant(ir.Const{Type: ir.Uint}))] = x.flag(true), x.flag(false)
			}
			if e.router && run.method == nil && !run.only {
				first := x.term(&ir.Instr{Op: "txna", Imm: []string{"ApplicationArgs", "0"}, Res: []*ir.Value{{Type: ir.Bytes}}}, nil, 0)
				for _, c := range known {
					p.truth[x.limit("==", first, x.constant(c))] = x.flag(false)
				}
			}
			x.follow(p)
			if rule := map[int]string{4: openUpdate, 5: openDelete}[run.action]; rule != "" {
				x.entry.concerns = append(x.entry.concerns, concern{rule: rule, span: e.at, needs: caller})
			}
			method = cmp.Or(a.methodOf(run.method), e.name)
			if full := w.lost || len(w.bits) == mostBits; full && !run.coarse {
				run.coarse = true
				runs = append(runs, run)
				continue
			}
			maps.Copy(divisors, w.divisors)
			maps.Copy(numbers, w.numbers)
			for _, p := range w.judge(x) {
				switch p.rule {
				case growing:
					grown[p.key] = true
					continue
				case zeroSetting, storedLoop:
					later = append(later, p)
					continue
				case smallID:
					if p.key != "" && !run.creates {
						later = append(later, p)
						continue
					}
				}
				if (!run.only || p.rule == openUpdate || p.rule == openDelete) && (!run.creates || p.needs&caller == 0) {
					add(method, w, p, w.member(x, p.member), run.coarse)
				}
			}
			if w.lost {
				add(method, w, concern{rule: tooLarge, span: e.at}, "", false)
			}
		}
	}
	for _, p := range later {
		if p.rule == zeroSetting && divisors[p.key] || p.rule == storedLoop && grown[p.key] || p.rule == smallID && numbers[p.key] {
			add("", nil, p, "", false)
		}
	}
	// A division in a function that explore went past.
	for _, x := range facts {
		for f, dull := range x.harmless {
			if !dull || layoutCheck(f) {
				continue
			}
			e := &checked{fn: f}
			w := newWatch(e, -1, nil)
			y, values := x.again(w, true), map[any]*term{}
			for _, l := range f.Params {
				values[l.Slot] = y.make("parameter", l.Name, 0, false)
			}
			y.follow(&route{frames: []frame{{fn: f, block: f.Blocks[0], values: values}}})
			for _, p := range w.judge(y) {
				if p.rule == divideFirst {
					add("", w, p, "", false)
				}
			}
		}
	}
	for _, p := range a.openRepeats() {
		add("", nil, p, "", false)
	}
	for _, f := range slices.Concat(a.types, a.styles) {
		f := *f
		f.Diagnostic = a.At(f.span.Start, f.ID, f.Reason)
		all[fmt.Sprint(f.ID, " ", f.span.Start)] = &f
	}
	return a.accepted(slices.SortedFunc(maps.Values(all), func(x, y *Finding) int {
		return cmp.Or(x.span.Start-y.span.Start, cmp.Compare(x.ID, y.ID))
	}))
}

// again returns an explorer of the same program for another run.
func (x *explorer) again(w *watch, coarse bool) *explorer {
	limit := vetLimits[0]
	if coarse {
		limit = vetLimits[1]
	}
	y := *x
	y.watch, y.states, y.most = w, limit.states, limit.nodes
	y.terms, y.places, y.nodes, y.place, y.todo = map[string]*term{}, map[string]*spot{}, 0, nil, nil
	return &y
}

type vetRun struct {
	action  int
	only    bool // the rules for updates and deletions, because another run has the rest
	creates bool
	coarse  bool // see vetLimits
	method  *ir.Const
}

// selectors lists what a manual router compares with the first argument. It
// takes the constants of all functions that can, since others do no harm.
func (a *App) selectors() (list []ir.Const) {
	seen := map[*ir.Func]bool{}
	var visit func(f *ir.Func)
	visit = func(f *ir.Func) {
		if seen[f] {
			return
		}
		seen[f] = true
		reads := false
		constants := map[*ir.Value]ir.Const{}
		var found []ir.Const
		for _, b := range f.Blocks {
			found = append(found, b.Cases...)
			for _, in := range b.Code {
				switch {
				case in.Op == ir.OpCall:
					visit(in.Callee)
				case in.Op == ir.OpConst:
					constants[in.Res[0]] = in.Const
				case in.Op == "==":
					found = append(found, constants[in.Args[0]], constants[in.Args[1]])
				}
				reads = reads || selects(in.Op, in)
			}
		}
		for _, c := range found { // four bytes can be a selector that a caller handed on
			if reads || len(c.Data) == 4 {
				list = append(list, c)
			}
		}
	}
	visit(a.Approval)
	list = slices.DeleteFunc(list, func(c ir.Const) bool { return c.Data == "" })
	slices.SortFunc(list, func(x, y ir.Const) int { return strings.Compare(x.Data, y.Data) })
	return slices.CompactFunc(list, func(x, y ir.Const) bool { return x.Data == y.Data })
}

// methodOf names the method that a manual router finds with a first argument.
func (a *App) methodOf(c *ir.Const) string {
	if c == nil {
		return ""
	}
	for _, r := range a.Routes {
		if r.Selector == c.Data {
			return r.Signature
		}
	}
	return fmt.Sprintf("%q", c.Data)
}

func (e *checked) runs(methods []ir.Const) (list []vetRun) {
	calls := []int{}
	for _, b := range e.bindings {
		if !b.Create {
			calls = append(calls, b.Action)
		}
	}
	switch {
	case e.router:
		list = []vetRun{{action: -1}, {action: 4, only: true}, {action: 5, only: true}}
		for i := range methods {
			list = append(list, vetRun{action: -1, method: &methods[i]})
		}
		return list
	case len(calls) == 1:
		return []vetRun{{action: calls[0]}}
	}
	list = []vetRun{{action: -1, creates: len(calls) == 0 && len(e.bindings) > 0}}
	for _, action := range calls {
		if action > 3 {
			list = append(list, vetRun{action: action, only: true})
		}
	}
	return list
}

// member names a transaction of the group as the source does.
func (w *watch) member(x *explorer, t *term) string {
	if t != nil && t.op == "-" && t.args[0] == x.place && t.args[1].word != nil {
		var names []string
		for _, p := range w.entry.params {
			if p.Type == ir.Group {
				names = append(names, p.Name)
			}
		}
		if i := len(names) - int(t.args[1].word.Word); i >= 0 && i < len(names) {
			return names[i]
		}
	}
	return "member"
}

// texts says for each rule what can happen and how to repair it.
var texts = map[string]struct {
	hint           bool
	reason, repair string
}{
	groupReceiver: {false, "the amount of MEMBER counts, but nothing checks who receives it, so a caller can pay himself",
		"Assert(MEMBER.Receiver == app.Address), AssetReceiver for an asset, or guard.Payment and guard.AssetTransfer of tealgo/guard"},
	groupAsset: {false, "the amount of MEMBER counts, but nothing checks which asset it is, so a caller can send a worthless one",
		"Assert(MEMBER.XferAsset == ...) with the expected asset, or guard.AssetTransfer of tealgo/guard"},
	groupPlace: {false, "the caller chooses which transaction of the group counts, so several calls of one group can count the same payment",
		"take the payment as a parameter of type pay or axfer, or read Group(txn.GroupIndex - 1)"},
	openUpdate: {false, "anybody can replace the program, and with it take all that the application holds",
		"Assert(txn.Sender == app.Creator), access.OnlyOwner of tealgo/access, or remove the action"},
	openDelete: {false, "anybody can delete the application, and what its account holds is lost",
		"Assert(txn.Sender == app.Creator), access.OnlyOwner of tealgo/access, or remove the action"},
	openWrite: {true, "anybody can store a value of his choice here",
		"check the caller, for example with access.OnlyOwner of tealgo/access, or keep the value under a key made from txn.Sender"},
	localAccount: {false, "this changes the local state of an account that the caller names, and nothing ties the two",
		"use txn.Sender as the account, or check the caller before"},
	payoutAddress: {false, "the caller names the receiver, and nothing on the way checks the caller or the address, so anybody can take the payout",
		"pay txn.Sender or an address from state, or check the caller before"},
	openPayout: {false, "the caller names what he gets, or gets all, and nothing on the way checks the caller or the amount, so anybody can empty the account",
		"check the caller, or subtract the amount from what he is owed, as in balances[txn.Sender] -= amount"},
	closeAddress: {false, "this account gets everything, the caller names it or is it, and nothing on the way checks the caller or the address",
		"leave the field out, use an address from state, or check the caller before"},
	feeChoice: {false, "the caller chooses the fee that the application pays, so anybody can burn its Algos",
		"Fee: 0, which leaves the fee to the group"},
	innerFee: {true, "the application can pay this fee and anybody can call, so repeated calls cost it Algos",
		"Fee: 0, which leaves the fee to the group, or check the caller"},
	callerConstant: {false, "this test of the caller always has the same result, because nobody can sign for the zero address",
		"compare txn.Sender with the account that may call"},
	divideFirst: {true, "the division drops its remainder before the multiplication",
		"multiply first, or use MulDiv(a, b, c)"},
	openChange: {true, "anybody can make this change, at any time that the method accepts",
		"check the caller, for example with access.OnlyOwner of tealgo/access"},
	staleRead: {true, "this was read before the inner call, which can have changed it",
		"read it again after the call"},
	sameAsset: {true, "the caller names both assets, and nothing checks that they differ, so he can be paid twice from one",
		"Assert(a != b), or compare both with the assets in state"},
	clearedLocal: {true, "an account without local state passes this test, and everybody can clear his own at any time",
		"keep the value in a box under txn.Sender"},
	anySignature: {true, "nothing in the signed message ties it to this application or to one use, so anybody can use it again",
		"sign app.ID and a number with it, and keep the used numbers in boxes"},
	anyAsset: {true, "anybody can make the application hold an asset of his choice, which locks 0.1 Algo of its balance each time",
		"check the caller or the asset, or take a payment for it"},
	openBoxDelete: {true, "anybody can delete the box under a key of his choice",
		"check the caller, or make the key from txn.Sender"},
	zeroSetting: {true, "zero is accepted here, and what divides by this value then always fails",
		"Assert that the value is not zero"},
	smallID: {true, "a number up to 255 is no ID here but a place in a list of the call, so what is stored can be another number than that of the asset or application",
		"Assert(id > 255), or take a parameter of type asset or application"},
	storedLoop: {true, "anybody can add to what this loop goes through, until it costs more than a call can pay",
		"do a part in each call, or limit the length"},
	openRepeat: {true, "anybody who has this program can send such transactions again and again, and the account pays each fee",
		"fix txn.Lease and the rounds, or txn.LastValid, or let the program close the account. If an account signs it, test global.GenesisHash too, or it counts on every network"},
	constantType: {hint: true}, // see constantTypes
	namedNumber:  {hint: true}, // see styles, as the next three
	lsigCheck:    {hint: true},
	shortLoop:    {hint: true},
	shorterForm:  {hint: true},
	tooLarge:     {true, "this entry has too many paths, so other mistakes in it can stay unseen", "split it, or review it by hand"},
}
