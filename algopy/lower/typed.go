package lower

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/AlgoNode/tealgo/algopy/check"
	"github.com/AlgoNode/tealgo/algopy/syntax"
	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/front"
	"github.com/AlgoNode/tealgo/compiler/ir"
	"github.com/tamnd/gopapy/parser"
)

// called runs a call that names a method, an event or a contract.
func (b *body) called(n *parser.Call, name string, t *check.Typed) value {
	switch name {
	case "algopy.arc4.emit":
		b.emit(t)
		return value{}
	case "algopy.arc4.arc4_signature":
		text := t.Signature
		if t.Method != nil {
			text = b.refers(t.Method)
		}
		return value{t: b.Types[n], v: b.Text(ir.Bytes, selector(text))}
	case "algopy.compile_contract":
		return b.compiled(n, t)
	case "algopy.compile_logicsig":
		return b.account(n, t)
	case "algopy.itxn.abi_call":
		return value{t: b.Types[n], set: b.remote(n, t)}
	}
	old := b.open
	b.open = n
	var sets []value
	for i, p := range t.Params { // the transactions of the arguments go first
		if p.Group() != nil {
			sets = append(sets, b.value(t.Args[i]))
		}
	}
	call := check.Type{Class: b.Sent}
	set := b.remote(n, t)
	b.open = old
	sent := b.send(append(sets, value{t: call, set: set}))[len(sets)]
	if t.Result.Class == nil {
		return sent
	}
	raw := b.member(sent.sent, sent.t, "last_log", nil, n).v
	return value{t: b.Types[n], parts: []value{b.returned(raw, t.Result), sent}}
}

// remote evaluates the parameters of a call: the fee, then the arguments, then
// the others in the order of the source.
func (b *body) remote(n *parser.Call, t *check.Typed) map[string]entries {
	set := map[string]entries{}
	field := func(f check.Field) { set[f.Param.Name] = b.entries(f.Value, f.Param) }
	for _, f := range t.Fields {
		if f.Param.Name == "fee" {
			field(f)
		}
	}
	if _, given := set["fee"]; !given {
		set["fee"] = entries{list: []*ir.Value{b.Word(ir.Uint, 0)}}
	}
	if t.Method == nil || t.Method.Title != "" {
		list := []*ir.Value{b.Text(ir.Bytes, selector(b.signs(n, t)))}
		set["app_args"] = entries{list: append(list, b.passed(n, t, set)...)}
	}
	if t.Action > 0 {
		set["on_completion"] = entries{list: []*ir.Value{b.Word(ir.Uint, uint64(t.Action))}}
	}
	if t.Of != nil {
		var k value
		if t.Compiled != nil {
			k = b.value(t.Compiled)
		} else {
			k = b.compiled(n, t)
		}
		page := func(i int) (all entries) {
			for _, p := range k.parts[i].parts {
				all.list = append(all.list, p.v)
			}
			return all
		}
		set["approval_program"], set["clear_state_program"] = page(0), page(1)
		if t.Action != 4 {
			for i, name := range []string{"extra_program_pages", "global_num_uint", "global_num_bytes", "local_num_uint", "local_num_bytes"} {
				set[name] = entries{list: []*ir.Value{k.parts[2+i].v}}
			}
		}
	}
	for _, f := range t.Fields {
		if f.Param.Name != "fee" {
			field(f)
		}
	}
	return set
}

// signs gives the signature of the method.
func (b *body) signs(n *parser.Call, t *check.Typed) string {
	if t.Method != nil {
		return b.refers(t.Method)
	}
	result := "void"
	if t.Result.Class != nil {
		result = b.named(t.Result)
	}
	if _, text, full := strings.Cut(t.Signature, "("); full {
		want := text[ending(text)+1:]
		if want == "" {
			return t.Signature + result
		}
		if t.Returns != nil && want != result {
			b.Fail(n.Args[0], "E_TYPE", "the method returns %s, not %s", want, result)
		}
		return t.Signature
	}
	var in []string
	for _, p := range t.Params {
		in = append(in, b.passes(p, true))
	}
	return t.Signature + "(" + strings.Join(in, ",") + ")" + result
}

// ending finds the parenthesis that closes the parameters.
func ending(text string) int {
	depth := 0
	for i, r := range text {
		if r == ')' && depth == 0 {
			return i
		}
		depth += strings.Count("(", string(r)) - strings.Count(")", string(r))
	}
	return len(text) - 1
}

// passes names the type of an argument in the signature of a call.
func (b *body) passes(p check.Type, index bool) string {
	if k := p.Group(); k != nil {
		return k.Name
	}
	if index && check.Resources[p.Class.Name] != "" {
		return strings.ToLower(strings.TrimPrefix(p.Class.Name, "algopy."))
	}
	return b.named(p)
}

// passed encodes the arguments of a call.
func (b *body) passed(n *parser.Call, t *check.Typed, set map[string]entries) (list []*ir.Value) {
	count := 0
	for _, p := range t.Params {
		if p.Group() == nil {
			count++
		}
	}
	rest := check.Type{Class: b.Tuple()}
	var last []value
	for i, p := range t.Params {
		x := t.Args[i]
		if p.Group() != nil {
			continue
		}
		if to := check.Resources[p.Class.Name]; t.Index && to != "" {
			got := b.Types[x]
			like := map[string][]string{"accounts": {"algopy.Bytes", "algopy.arc4.Address"}, "assets": {"algopy.UInt64"}, "apps": {"algopy.UInt64"}}[to]
			if _, constant := b.Consts[x]; !constant && !got.Is(p.Class.Name) && !slices.ContainsFunc(like, got.Is) {
				b.Fail(x, "E_TYPE", "want %s, got %s", p, got)
			}
			e := set[to]
			at := len(e.list)
			if to != "assets" { // the first place is the sender or the application
				at++
			}
			e.list = append(e.list, b.entries(x, check.Param{Name: to, Type: p}).list...)
			set[to] = e
			index := string([]byte{byte(at)})
			if of, _ := b.ABI("byte"); count > maxArgs && len(list) >= maxArgs-1 {
				last, rest.Args = append(last, value{t: of, v: b.Text(b.kind(of, x), index)}), append(rest.Args, of)
				continue
			}
			list = append(list, b.Text(ir.Bytes, index))
			continue
		}
		v := b.converted(x, p)
		if count > maxArgs && len(list) >= maxArgs-1 {
			last, rest.Args = append(last, v), append(rest.Args, v.t)
			continue
		}
		list = append(list, b.encode(v))
	}
	if last != nil {
		list = append(list, b.encode(value{t: rest, parts: last}))
	}
	return list
}

// converted evaluates an argument for a parameter.
func (b *body) converted(x parser.Expr, p check.Type) value {
	defer b.here(x)()
	to, ok := b.ABI(b.named(p))
	if !ok {
		b.Fail(x, syntax.Unsupported, "an argument of type %s is not supported yet", p)
	}
	return b.convert(b.value(x), to, x)
}

// same compares the names of two ARC-4 types by what they encode.
func same(x, y string) bool {
	plain := func(s string) string {
		return strings.ReplaceAll(strings.ReplaceAll(s, "byte", "uint8"), "address", "uint8[32]")
	}
	return plain(x) == plain(y)
}

// python reports whether a tuple has constants, whose type is still open.
func python(t check.Type) bool {
	return t.Python() || t.Tuple() && slices.ContainsFunc(t.Parts(), python)
}

// convert gives a value the type of a parameter, which is one of algopy.arc4.
func (b *body) convert(v value, to check.Type, at any) value {
	bad := func() { b.Fail(at, "E_TYPE", "%s does not fit %s", v.t, b.named(to)) }
	number := to.Up("algopy.arc4._Number").Class != nil || to.Is("algopy.arc4.UFixedNxM") || to.Is("algopy.arc4.BigUFixedNxM")
	of, size, array := to.Array()
	bytes := array && (same(b.named(of), "byte"))
	single := func(raw *ir.Value) value {
		if kind := b.kind(to, at); raw.Type != kind {
			raw = b.Op(ir.OpView, kind, raw)
		}
		return value{t: to, v: raw}
	}
	if v.k != nil && !v.k.Known() {
		for name, t := range map[string]check.Type{"builtins.int": b.Word64, "builtins.bytes": b.Bytes, "builtins.bool": {Class: b.Bool()}} {
			if v.t.Is(name) {
				v = b.literal(*v.k, t)
			}
		}
		if v.k != nil {
			if !to.Is("algopy.arc4.String") {
				bad()
			}
			return b.literal(*v.k, to)
		}
	}
	if k := v.k; k != nil {
		switch {
		case k.Type.Is("builtins.str"):
			if !to.Is("algopy.arc4.String") {
				bad()
			}
			return b.literal(*k, to)
		case k.Type.Is("builtins.bytes") && bytes && !to.Sized():
			return single(b.literal(*k, check.Type{Class: b.Dynamic}).v)
		case k.Type.Is("builtins.bytes") && bytes && uint64(len(k.Text)) == size:
			return single(b.Text(ir.Bytes, k.Text))
		case k.Type.Is("builtins.bool") && to.Is("algopy.arc4.Bool"):
			return b.literal(*k, to)
		case k.Int != nil && number:
			return single(b.whole(*k, to, at))
		}
		bad()
	}
	from := v.t
	switch {
	case !from.Tuple() && v.v != nil && v.v.Type.Kind() == avm.Word && number:
		return single(b.count(v.v, to))
	case from.Is("algopy.BigUInt") && to.Up("algopy.arc4._Number").Class != nil:
		return single(b.count(v.v, to))
	case from.Is("algopy.Bytes") && bytes && !to.Sized():
		return single(b.as(v, check.Type{Class: b.Dynamic}).v)
	case from.Is("algopy.Bytes") && bytes:
		b.long(v.v, size, "invalid size")
		return single(v.v)
	case from.Is("algopy.String") && to.Is("algopy.arc4.String"):
		return b.as(v, to)
	case from.Is("algopy.FixedBytes") && bytes && !to.Sized():
		return single(b.sized(b.Op(ir.OpView, ir.Bytes, v.v)))
	case !python(from) && same(b.named(from), b.named(to)):
		raw, wire := b.pack(v), b.wire(to, at)
		if raw.Type != wire {
			raw = b.Op(ir.OpView, wire, raw)
		}
		return b.unpack(to, raw)
	case from.Tuple() && (array || to.Is("algopy.arc4.Tuple") && len(to.Args) == len(from.Parts())):
		if to.Sized() && uint64(len(v.parts)) != size {
			bad()
		}
		out := value{t: check.Type{Class: b.Tuple()}}
		var parts []*ir.Value
		for i, p := range v.parts {
			if !array {
				of = to.Args[i]
			}
			p = b.convert(p, of, at)
			out.parts, parts = append(out.parts, p), append(parts, b.pack(p))
		}
		if array {
			return b.array(to, out)
		}
		return single(b.Op(ir.OpView, b.wire(to, at), b.codec.Join(b.Builder, "", parts)))
	}
	bad()
	return value{}
}

// returned reads what a method logged as its result.
func (b *body) returned(raw *ir.Value, t check.Type) value {
	b.Do("assert", b.Op("==", ir.Bool, b.Imm("extract", ir.Bytes, []string{"0", "4"}, raw), b.Text(ir.Bytes, returned))).Message = "application log value is not the result of an ABI return"
	raw = b.Imm("extract", ir.Bytes, []string{"4", "0"}, raw)
	b.checked(t, raw)
	return b.decode(t, raw)
}

// emit logs an event.
func (b *body) emit(t *check.Typed) {
	name, _, _ := b.event(t)
	var v value
	if t.Signature == "" {
		v = b.value(t.Args[0])
	} else {
		v.t.Class = b.Tuple()
		for i, p := range t.Params {
			x := b.converted(t.Args[i], p)
			v.parts, v.t.Args = append(v.parts, x), append(v.t.Args, x.t)
		}
	}
	b.Do("log", b.join(b.Text(ir.Bytes, selector(name)), b.encode(v)))
}

// event gives the signature of an event, its name and the types of its values.
func (u *unit) event(t *check.Typed) (signature, name string, types []string) {
	if t.Signature == "" {
		name = t.Result.Class.Name[strings.LastIndex(t.Result.Class.Name, ".")+1:]
		for _, f := range t.Result.Class.Fields {
			types = append(types, u.named(f.Type))
		}
		return name + u.named(t.Result), name, types
	}
	for _, p := range t.Params {
		types = append(types, u.named(p))
	}
	name, _, full := strings.Cut(t.Signature, "(")
	if full {
		return t.Signature, name, types
	}
	return name + "(" + strings.Join(types, ",") + ")", name, types
}

// events describes what a method can log, in the order of the source.
func (u *unit) events(m *check.Method, structs object) (list []object) {
	seen, have := map[*check.Func]bool{}, map[string]bool{}
	var visit func(f *check.Func)
	visit = func(f *check.Func) {
		if f == nil || seen[f] || f.Def == nil {
			return
		}
		seen[f] = true
		syntax.Calls(f.Def.Body, func(n *parser.Call) {
			to := u.Calls[check.Op{Node: n}]
			if to == nil {
				return
			}
			if to.User {
				visit((&body{unit: u}).dispatch(n, to))
				return
			}
			if to.Name != "algopy.arc4.emit" {
				return
			}
			t := u.Typed[n]
			_, name, types := u.event(t)
			args := []object{}
			for i, text := range types {
				arg := object{"name": "field" + strconv.Itoa(i+1), "type": text}
				of := check.Type{}
				if t.Signature == "" {
					f := t.Result.Class.Fields[i]
					arg["name"], of = f.Name, f.Type
					if f.Text != nil {
						arg["desc"] = *f.Text
					}
				} else if !strings.Contains(t.Signature, "(") {
					of = t.Params[i]
				}
				if s := u.structure(of, structs); s != "" {
					arg["struct"] = s
				}
				args = append(args, arg)
			}
			row := object{"name": name, "args": args}
			if t.Signature == "" && t.Result.Class.Text != nil {
				row["desc"] = *t.Result.Class.Text
			}
			if key, _ := json.Marshal(row); !have[string(key)] {
				have[string(key)] = true
				list = append(list, row)
			}
		})
	}
	visit(m.Func)
	return list
}

// request is the place in a program for those of another contract.
type request struct {
	fn    *ir.Func
	at    any
	call  *check.Typed
	pages [2][4]*ir.Instr
	sizes [5]*ir.Instr // extra pages, then integers and bytes of the global and the local state

	account *ir.Instr   // of a signature program
	values  []*ir.Value // of the templates
	held    Program
}

// request notes a program that this one holds. Its templates get values that
// are constants of the function.
func (b *body) request(n *parser.Call, t *check.Typed) *request {
	r := &request{fn: b.Fn, at: n, call: t, held: Program{Contract: b.Embedded[t.Of], Signature: t.Signs, Values: map[string]string{}}}
	for _, g := range t.Values {
		r.values = append(r.values, b.word(g.Value, b.Types[g.Value]))
	}
	b.requests = append(b.requests, r)
	return r
}

// account gives the address of a signature program.
func (b *body) account(n *parser.Call, t *check.Typed) value {
	r := b.request(n, t)
	of := b.Types[n]
	v := value{t: of.Class.Fields[0].Type, v: b.Text(b.kind(of.Class.Fields[0].Type, n), strings.Repeat("\x00", 32))}
	r.account = b.Cur.Code[len(b.Cur.Code)-1]
	return value{t: of, parts: []value{v}}
}

// settle finds the constants behind the values of templates, before what
// nobody uses goes away.
func (u *unit) settle() {
	for _, r := range u.requests {
		for i, g := range r.call.Values {
			u.Guard(func() {
				c := u.settled(r.fn, r.values[i], 0)
				if c == nil {
					u.Fail(g.Value, syntax.Unsupported, "the value of a template must be a constant, or a variable that only has one")
				}
				if c.Type.Kind() == avm.Word {
					r.held.Values[g.Name] = strconv.FormatUint(c.Word, 10)
				} else {
					r.held.Values[g.Name] = "0x" + hex.EncodeToString([]byte(c.Data))
				}
			})
		}
	}
}

// settled follows a value to its constant through variables that are written
// once.
func (u *unit) settled(f *ir.Func, v *ir.Value, depth int) *ir.Const {
	var from *ir.Instr
	for _, block := range f.Blocks {
		for _, in := range block.Code {
			if slices.Contains(in.Res, v) {
				from = in
			}
		}
	}
	switch {
	case from == nil || depth > 100:
		return nil
	case from.Op == ir.OpConst && u.templates[from] == nil:
		return &from.Const
	case from.Op == ir.OpView:
		return u.settled(f, from.Args[0], depth+1)
	case from.Op != ir.OpGet || slices.Contains(f.Params, from.Local):
		return nil
	}
	var set *ir.Instr
	for _, block := range f.Blocks {
		for _, in := range block.Code {
			if in.Op == ir.OpSet && in.Local.Slot == from.Local.Slot {
				if set != nil {
					return nil
				}
				set = in
			}
		}
	}
	if set == nil {
		return nil
	}
	return u.settled(f, set.Args[0], depth+1)
}

// compiled gives the programs of a contract. They are only known at the end,
// because a function that this contract never calls can hold it too.
func (b *body) compiled(n *parser.Call, t *check.Typed) value {
	r := b.request(n, t)
	last := func() *ir.Instr { return b.Cur.Code[len(b.Cur.Code)-1] }
	out := value{t: check.Type{Class: b.Holds}}
	for i := range r.pages {
		all := value{t: b.Holds.Fields[i].Type}
		for j := range r.pages[i] {
			all.parts = append(all.parts, value{t: b.Bytes, v: b.Text(ir.Bytes, "")})
			r.pages[i][j] = last()
		}
		out.parts = append(out.parts, all)
	}
	for i := range r.sizes {
		out.parts = append(out.parts, value{t: b.Word64, v: b.Word(ir.Uint, 0)})
		r.sizes[i] = last()
	}
	if t.Fields != nil && b.Calls[check.Op{Node: n}].Name == "algopy.compile_contract" {
		for _, f := range t.Fields {
			i := slices.IndexFunc(b.Holds.Fields, func(p check.Param) bool { return p.Name == f.Param.Name })
			out.parts[i].v = b.word(f.Value, b.Word64)
		}
	}
	return out
}

// fill builds the contracts that the programs hold.
func (u *unit) fill(build Build, entries ...*ir.Func) {
	reached := map[*ir.Func]bool{}
	var reach func(f *ir.Func)
	reach = func(f *ir.Func) {
		if f == nil || reached[f] {
			return
		}
		reached[f] = true
		for _, block := range f.Blocks {
			for _, in := range block.Code {
				reach(in.Callee)
			}
		}
	}
	for _, f := range entries {
		reach(f)
	}
	for _, r := range u.requests {
		if reached[r.fn] {
			u.Guard(func() { u.hold(r, build) })
		}
	}
}

func (u *unit) hold(r *request, build Build) {
	child, err := build(r.held)
	if errors.Is(err, front.ErrCycle) {
		title, _, _ := r.held.Source()
		u.Fail(r.at, "E_CYCLE", "the programs of %s would contain themselves", title)
	} else if err != nil {
		u.Broken = err
		return
	}
	if !slices.Contains(u.app.Programs, child) {
		u.app.Programs = append(u.app.Programs, child)
	}
	if r.account != nil {
		r.account.Const.Data = string(child.Address[:])
		return
	}
	empty := map[*ir.Value]bool{}
	for i, pages := range r.pages {
		code := string(child.Programs[i])
		for _, in := range pages {
			n := min(len(code), avm.MaxValue)
			if in.Const.Data, code = code[:n], code[n:]; n == 0 {
				empty[in.Res[0]] = true
			}
		}
	}
	for i, n := range []int{child.App.Extra, child.App.Global.Reserved[0], child.App.Global.Reserved[1], child.App.Local.Reserved[0], child.App.Local.Reserved[1]} {
		r.sizes[i].Const.Word = uint64(n)
	}
	for _, block := range r.fn.Blocks { // a page without bytes adds nothing
		block.Code = slices.DeleteFunc(block.Code, func(in *ir.Instr) bool { return in.Op == "itxn_field" && empty[in.Args[0]] })
	}
}
