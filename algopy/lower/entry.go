package lower

import (
	"crypto/sha512"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/AlgoNode/tealgo/algopy/check"
	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/front"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// returned is what ARC-4 puts in front of a logged result.
const returned = "\x15\x1f\x7c\x75"

// maxKeys is the number of keys that an application can reserve.
const maxKeys = 64

// maxLocal is the same for each account.
const maxLocal = 16

func (u *unit) schema(app *front.App) {
	for _, s := range u.contract.States {
		if s.Map || s.Scope == "box" {
			continue
		}
		t, bytes := u.kinds(s.Type, s.Def), 0
		if len(t) != 1 || t[0].Kind() == avm.Bytes {
			t, bytes = []ir.Type{ir.Bytes}, 1
		}
		if s.Scope == "local" {
			app.Local.Minimum[bytes]++
		} else {
			app.Global.Minimum[bytes]++
		}
		app.Slots = append(app.Slots, front.Slot{Name: s.Name, Scope: s.Scope, Key: s.Key, Type: t[0]})
	}
	app.Global.Reserved, app.Local.Reserved = app.Global.Minimum, app.Local.Minimum
	for i, n := range u.contract.Totals {
		if n != nil {
			[]*[2]int{&app.Global.Reserved, &app.Local.Reserved}[i/2][i%2] = *n
		}
	}
	if g := app.Global.Reserved; g[0]+g[1] > maxKeys {
		u.Fail(u.contract.Def, "E_SCHEMA", "the global state exceeds %d keys", maxKeys)
	}
	if l := app.Local.Reserved; l[0]+l[1] > maxLocal {
		u.Fail(u.contract.Def, "E_SCHEMA", "the local state exceeds %d keys", maxLocal)
	}
}

// bare lists the methods without a name. If no method creates the application,
// there is one more, which does nothing else.
func (u *unit) bare() []*check.Method {
	all := slices.DeleteFunc(slices.Clone(u.contract.Methods), func(m *check.Method) bool { return m.Title != "" })
	if !slices.ContainsFunc(u.contract.Methods, func(m *check.Method) bool { return m.Create != "disallow" }) {
		all = append(all, &check.Method{Create: "require", Actions: []int{0}})
	}
	return all
}

// approval builds the router. A new application runs __init__ first. Then the
// first argument selects the method, or the action a bare one.
// Inside of an approval program of the source it is a function.
func (u *unit) approval(app *front.App, inner bool) *ir.Func {
	fn := &ir.Func{Name: "approval", Entry: true, Results: []ir.Type{ir.Bool}}
	end := ir.Finish
	if inner {
		fn.Name, fn.Entry, end = "router", false, ir.Return
	}
	b := &body{unit: u, Builder: ir.NewBuilder(fn)}
	b.Note = "router"
	b.At = u.File.Span(u.contract.Def)
	if init := u.contract.Init; init != nil && !inner {
		b.create(init)
	}
	methods := slices.DeleteFunc(slices.Clone(u.contract.Methods), func(m *check.Method) bool { return m.Title == "" })
	bare := u.bare()
	miss := &ir.Block{}
	named := miss
	if len(methods) > 0 {
		named = &ir.Block{}
	}
	plain := &ir.Block{}
	b.Leave(ir.Branch, []*ir.Value{b.txn("NumAppArgs", ir.Uint)}, named, plain)

	b.Start(plain)
	at := make([]*ir.Block, len(bare))
	var cases []ir.Const
	var to []*ir.Block
	for i, m := range bare {
		at[i] = &ir.Block{}
		for _, a := range m.Actions {
			c := ir.Const{Type: ir.Uint, Word: uint64(a)}
			if slices.Contains(cases, c) && m.Func == nil {
				u.Fail(u.contract.Def, "E_ROUTE", "no method creates the application, and a bare one takes NoOp. Give one of them create=\"allow\" or \"require\"")
			} else if slices.Contains(cases, c) {
				u.Fail(m.Def, "E_ROUTE", "two bare methods handle the same action")
			}
			cases, to = append(cases, c), append(to, at[i])
		}
	}
	if len(cases) == 0 {
		b.Leave(ir.Jump, nil, miss)
	} else {
		b.Leave(ir.Match, []*ir.Value{b.txn("OnCompletion", ir.Uint)}, append(to, miss)...)
		b.Fn.Blocks[len(b.Fn.Blocks)-1].Cases = cases
	}
	for i, m := range bare {
		b.Start(at[i])
		b.phase(m)
		if m.Func != nil {
			b.At = u.File.Span(m.Def)
			b.Add(&ir.Instr{Op: ir.OpCall, Callee: b.function(m.Func)})
		}
		b.Leave(end, []*ir.Value{b.Word(ir.Bool, 1)})
		app.Routes = append(app.Routes, front.Route{Bindings: bindings(m), Trailing: true})
	}
	if len(methods) > 0 {
		b.Start(named)
		cases, to = nil, nil
		for _, m := range methods {
			s := u.signature(m)
			hash := sha512.Sum512_256([]byte(s))
			c := ir.Const{Type: ir.Bytes, Data: string(hash[:4])}
			if slices.Contains(cases, c) {
				u.Fail(m.Def, "E_ROUTE", "two methods have the selector of %s", s)
			}
			cases, to = append(cases, c), append(to, &ir.Block{})
			app.Routes = append(app.Routes, front.Route{Signature: s, Selector: c.Data, Bindings: bindings(m), Readonly: m.Readonly, Trailing: true})
		}
		b.Leave(ir.Match, []*ir.Value{b.Imm("txna", ir.Bytes, []string{"ApplicationArgs", "0"})}, append(to, miss)...)
		b.Fn.Blocks[len(b.Fn.Blocks)-1].Cases = cases
		for i, m := range methods {
			b.Start(to[i])
			b.At = u.File.Span(m.Def)
			b.route(m)
			b.Leave(end, []*ir.Value{b.Word(ir.Bool, 1)})
		}
	}
	if b.Start(miss); b.Cur != nil {
		b.Leave(ir.Trap, nil)
	}
	return fn
}

func (b *body) txn(field string, t ir.Type) *ir.Value { return b.Imm("txn", t, []string{field}) }

// phase checks that the application exists, or that it does not.
func (b *body) phase(m *check.Method) {
	if m.Create == "allow" {
		return
	}
	id := b.txn("ApplicationID", ir.Uint)
	if m.Create == "require" {
		id = b.Op("!", ir.Bool, id)
	}
	b.Do("assert", id)
}

func (b *body) route(m *check.Method) {
	allowed := uint64(0)
	for _, a := range m.Actions {
		allowed |= 1 << a
	}
	action := b.txn("OnCompletion", ir.Uint)
	if allowed == 1 {
		action = b.Op("!", ir.Bool, action)
	} else {
		action = b.Op("&", ir.Uint, b.Op("shl", ir.Uint, b.Word(ir.Uint, 1), action), b.Word(ir.Uint, allowed))
	}
	b.Do("assert", action)
	b.phase(m)
	in := &ir.Instr{Op: ir.OpCall, Callee: b.function(m.Func)}
	for _, v := range b.arguments(m) {
		v.leaves(&in.Args)
	}
	if r := b.Add(in, in.Callee.Results...); m.Result.Class != nil && !m.Result.Is("builtins.Never") {
		b.Do("log", b.join(b.Text(ir.Bytes, returned), b.encode(b.shape(m.Result, &r))))
	}
}

// maxArgs is the number of arguments that have a place of their own. Of more
// than that, the last one is a tuple with the rest.
const maxArgs = 15

// arguments checks and reads the arguments of a method.
func (b *body) arguments(m *check.Method) []value {
	var out []value
	raw := func(i int) *ir.Value { return b.Imm("txna", ir.Bytes, []string{"ApplicationArgs", strconv.Itoa(i)}) }
	var params []check.Param // that come as arguments of the call
	places := 0              // of the others, which are the transactions before it
	for _, p := range m.Params {
		if p.Type.Group() == nil {
			params = append(params, p)
		} else {
			places++
		}
	}
	unread := b.unread(m)
	first := len(params)
	if first > maxArgs {
		first = maxArgs - 1
	}
	var last []value // of the arguments that share one place
	i := 0
	for _, p := range m.Params {
		if p.Type.Group() != nil {
			out = append(out, value{t: p.Type, v: b.preceding(p.Type, places)})
			places--
			continue
		}
		if i++; i > first {
			if last == nil {
				last = b.shared(m, params[first:], raw(maxArgs))
			}
			out = append(out, last[i-first-1])
			continue
		}
		v := raw(i)
		if array := resources[m.Index][p.Type.Class.Name]; array != "" {
			b.Do("assert", b.Op("==", ir.Bool, b.Op("len", ir.Uint, v), b.Word(ir.Uint, 1))).Message = "invalid number of bytes for " + p.Name
			if unread(p) {
				out = append(out, b.none(p.Type))
				continue
			}
			at := b.Op("btoi", ir.Uint, v)
			out = append(out, value{t: p.Type, v: b.Imm("txnas", b.kind(p.Type, p), []string{array}, at)})
			continue
		}
		if !m.Unsafe {
			b.checked(p.Type, v)
		}
		if unread(p) {
			out = append(out, b.none(p.Type))
		} else {
			out = append(out, b.decode(p.Type, v))
		}
	}
	return out
}

// unread finds the parameters of a method that the program does without. PuyaPy
// drops the code behind the check of such an argument, unless the method is
// also called from elsewhere.
func (b *body) unread(m *check.Method) func(check.Param) bool {
	fn := b.done[m.Func]
	if fn == nil || b.busy[fn] {
		return func(check.Param) bool { return false }
	}
	read := map[int]bool{}
	for _, block := range fn.Blocks {
		for _, in := range block.Code {
			if in.Op == ir.OpGet {
				read[in.Local.Slot] = true
			}
		}
	}
	out, i := map[string]bool{}, 0
	for _, p := range m.Params {
		none := true
		for range b.kinds(p.Type, m.Def) {
			none = none && !read[fn.Params[i].Slot]
			i++
		}
		out[p.Name] = none
	}
	return func(p check.Param) bool { return out[p.Name] }
}

// none is a value that nobody reads.
func (b *body) none(t check.Type) value {
	var list []*ir.Value
	for _, kind := range b.kinds(t, b.At) {
		if kind.Kind() == avm.Word {
			list = append(list, b.Word(kind, 0))
		} else {
			list = append(list, b.Text(kind, ""))
		}
	}
	return b.shape(t, &list)
}

// shared reads the last arguments, which come as one tuple.
func (b *body) shared(m *check.Method, params []check.Param, v *ir.Value) []value {
	rest := check.Type{Class: b.Tuple()}
	for _, p := range params {
		if resources[m.Index][p.Type.Class.Name] != "" {
			p.Type, _ = b.ABI("byte") // its index
		}
		rest.Args = append(rest.Args, p.Type)
	}
	if !m.Unsafe {
		b.checked(rest, v)
	}
	parts := b.decode(rest, v).parts
	for i, p := range params {
		if array := resources[m.Index][p.Type.Class.Name]; array != "" {
			at := b.Op("btoi", ir.Uint, b.encode(parts[i]))
			parts[i] = value{t: p.Type, v: b.Imm("txnas", b.kind(p.Type, p), []string{array}, at)}
		}
	}
	return parts
}

// resources gives the array of the call that has an argument which comes as an
// index.
var resources = map[bool]map[string]string{true: {"algopy.Account": "Accounts", "algopy.Asset": "Assets", "algopy.Application": "Applications"}}

// program builds an entry of one function, or one that only approves.
func (u *unit) program(name string, f *check.Func) *ir.Func {
	b := &body{unit: u, Builder: ir.NewBuilder(&ir.Func{Name: name, Entry: true, Results: []ir.Type{ir.Bool}})}
	b.At = u.File.Span(u.contract.Def)
	if init := u.contract.Init; init != nil && f != nil && f == u.contract.Approval {
		b.create(init)
	}
	v := b.Word(ir.Bool, 1)
	if f != nil {
		in := &ir.Instr{Op: ir.OpCall, Callee: b.function(f)}
		if v = b.Add(in, in.Callee.Results...)[0]; v.Type != ir.Bool {
			v = b.Op("!=", ir.Bool, v, b.Word(ir.Uint, 0))
		}
	}
	b.Leave(ir.Finish, []*ir.Value{v})
	return b.Fn
}

// create runs __init__ in the call that creates the application.
func (b *body) create(init *check.Func) {
	create, next := &ir.Block{}, &ir.Block{}
	b.Leave(ir.Branch, []*ir.Value{b.txn("ApplicationID", ir.Uint)}, next, create)
	b.Start(create)
	b.Add(&ir.Instr{Op: ir.OpCall, Callee: b.function(init)})
	b.Leave(ir.Jump, nil, next)
	b.Start(next)
}

func (u *unit) signature(m *check.Method) string {
	var in []string
	for _, p := range m.Params {
		in = append(in, u.argument(m, p.Type))
	}
	return fmt.Sprintf("%s(%s)%s", m.Title, strings.Join(in, ","), u.result(m))
}

// argument gives the ARC-4 type of a parameter.
func (u *unit) argument(m *check.Method, t check.Type) string {
	if t.Proxy() || flat(t) {
		u.Fail(m.Def, "E_TYPE", "a method cannot take %s", t)
	}
	if resources[m.Index][t.Class.Name] != "" {
		return strings.ToLower(strings.TrimPrefix(t.Class.Name, "algopy."))
	}
	if k := t.Group(); k != nil {
		return k.Name
	}
	return u.named(t)
}

// refers is the signature of a method behind a reference to it. For the
// parameters with an index PuyaPy also writes the resources inside of other
// types by their names, which the method itself does not do. A call with it
// finds no method.
func (u *unit) refers(m *check.Method) string {
	u.nested = m.Index
	var in []string
	for _, p := range m.Params {
		in = append(in, u.argument(m, p.Type))
	}
	u.nested = false
	return fmt.Sprintf("%s(%s)%s", m.Title, strings.Join(in, ","), u.result(m))
}

func (u *unit) result(m *check.Method) string {
	switch t := m.Result; {
	case t.Class == nil || t.Is("builtins.Never"):
		return "void"
	case t.Proxy() || flat(t) || t.Group() != nil:
		u.Fail(m.Def, "E_TYPE", "a method cannot return %s", t)
	}
	return u.named(m.Result)
}

func bindings(m *check.Method) []front.Binding {
	var all []front.Binding
	for _, create := range []bool{true, false} {
		for _, a := range m.Actions {
			if m.Create == "allow" || create == (m.Create == "require") {
				all = append(all, front.Binding{Create: create, Action: a})
			}
		}
	}
	return all
}

type object = map[string]any

// describe builds the ARC-56 description. It has the entries that PuyaPy
// writes, but not the name of a compiler, see compiler.ClientSpec.
func (u *unit) interfaces(app *front.App) object {
	bare := []front.Binding{}
	for _, m := range u.bare() { // also if the program never calls the router
		bare = append(bare, bindings(m)...)
	}
	methods, structs := []object{}, object{}
	logged, known := []object{}, map[string]bool{}
	for _, m := range u.contract.Methods {
		if m.Title == "" {
			continue
		}
		args := []object{}
		for _, p := range m.Params {
			arg := object{"name": p.Name, "type": u.argument(m, p.Type)}
			if name := u.structure(p.Type, structs); name != "" {
				arg["struct"] = name
			}
			if m.Texts[p.Name] != "" {
				arg["desc"] = m.Texts[p.Name]
			}
			if d, ok := m.Defaults[p.Name]; ok {
				arg["defaultValue"] = u.fallback(d, p.Type, structs)
			}
			args = append(args, arg)
		}
		returns := object{"type": u.result(m)}
		if name := u.structure(m.Result, structs); name != "" {
			returns["struct"] = name
		}
		if m.Returns != "" {
			returns["desc"] = m.Returns
		}
		row := object{"name": m.Title, "args": args, "returns": returns, "actions": actionsOf(bindings(m)),
			"readonly": m.Readonly, "events": append([]object{}, u.events(m, structs)...), "recommendations": object{}}
		if m.Desc != "" {
			row["desc"] = m.Desc
		}
		for _, e := range row["events"].([]object) {
			if key, _ := json.Marshal(e); !known[string(key)] {
				known[string(key)], logged = true, append(logged, e)
			}
		}
		methods = append(methods, row)
	}
	keys, maps := object{}, object{}
	for _, scope := range []string{"global", "local", "box"} {
		keys[scope], maps[scope] = object{}, object{}
	}
	for _, s := range u.contract.States {
		key := base64.StdEncoding.EncodeToString([]byte(s.Key))
		row, to := object{"valueType": u.held(s.Type, s.Scope == "box", structs)}, keys
		if s.Map {
			row["prefix"], row["keyType"], to = key, u.held(s.KeyType, true, structs), maps
		} else if row["key"], row["keyType"] = key, "AVMBytes"; s.Text {
			row["keyType"] = "AVMString"
		}
		if s.Desc != "" {
			row["desc"] = s.Desc
		}
		to[s.Scope].(object)[s.Name] = row
	}
	count := func(r front.Reserve) object { return object{"ints": r.Reserved[0], "bytes": r.Reserved[1]} }
	templates := object{}
	for in, t := range u.templates {
		name, data := strings.TrimPrefix(t.Name, "TMPL_"), []byte(in.Const.Data)
		if in.Const.Type.Kind() == avm.Word {
			data = binary.BigEndian.AppendUint64(nil, in.Const.Word)
		}
		if slices.ContainsFunc(app.Templates, func(x front.Template) bool { return x.Name == name }) {
			templates[name] = object{"type": u.held(t.Type, false, structs), "value": base64.StdEncoding.EncodeToString(data)}
		}
	}
	c := object{
		"arcs": []int{22, 28}, "name": u.contract.Title, "networks": object{}, "structs": structs, "methods": methods,
		"bareActions": alphabetic(actionsOf(bare)), "events": logged, "templateVariables": templates,
		"state": object{"schema": object{"global": count(app.Global), "local": count(app.Local)}, "keys": keys, "maps": maps},
	}
	if u.contract.Desc != "" {
		c["desc"] = u.contract.Desc
	}
	return c
}

// fallback describes the default of an argument of type t.
func (u *unit) fallback(d check.Default, t check.Type, structs object) object {
	if d.Of != nil {
		return object{"source": "literal", "type": u.named(t), "data": base64.StdEncoding.EncodeToString([]byte(u.defaults[d.Of]))}
	}
	if d.Value != nil {
		return object{"source": "literal", "type": u.named(t), "data": base64.StdEncoding.EncodeToString([]byte(u.constant(d, t)))}
	}
	for _, s := range u.contract.States {
		if s.Name == d.Name && !s.Map {
			// The client reads the value and encodes it, for example Bytes for a
			// String. As in PuyaPy nobody checks that it can.
			name := "AVMBytes"
			if s.Text {
				name = "AVMString"
			}
			return object{"source": s.Scope, "data": base64.StdEncoding.EncodeToString([]byte(s.Key)), "type": name}
		}
	}
	for _, m := range u.contract.Methods {
		if m.Func.Name == d.Name || strings.HasSuffix(m.Func.Name, "."+d.Name) {
			if m.Title == "" || !m.Readonly || len(m.Params) > 0 || m.Result.Class == nil || u.named(m.Result) != u.named(t) {
				u.Fail(d.At, "E_TYPE", "want a readonly method without parameters and with a result of type %s", t)
			}
			return object{"source": "method", "data": u.signature(m)}
		}
	}
	u.Fail(d.At, "E_NAME", "%s is no member and no method", d.Name)
	return nil
}

// constant encodes a constant of type t.
func (u *unit) constant(d check.Default, t check.Type) string {
	k := d.Value
	switch size, fixed := u.codec.Size(u.wire(t, d.At)); {
	case t.Is("builtins.bool"), t.Is("algopy.arc4.Bool"):
		return map[bool]string{true: "\x80", false: "\x00"}[k.True()]
	case t.Is("algopy.Account"), t.Is("algopy.arc4.Address"):
		return u.address(d.At, k.Text)
	case k.Int == nil && !fixed:
		return prefix(k.Text)
	case k.Int != nil && fixed && k.Int.Sign() >= 0 && uint64(k.Int.BitLen()) <= 8*size:
		return string(k.Int.FillBytes(make([]byte, size)))
	}
	u.Fail(d.At, "E_TYPE", "this is no constant of type %s", t)
	return ""
}

// held gives the type of a value or of a key in the storage. Words are encoded
// but in the state.
func (u *unit) held(t check.Type, encoded bool, structs object) string {
	if name := u.structure(t, structs); name != "" {
		return name
	}
	switch {
	case t.Is("algopy.String"):
		return "AVMString"
	case t.Is("algopy.Bytes"), t.Is("algopy.BigUInt"), t.Is("algopy.FixedBytes"):
		return "AVMBytes"
	case !t.Tuple() && u.kind(t, u.contract.Def).Kind() == avm.Word && encoded:
		return "uint64"
	case !t.Tuple() && u.kind(t, u.contract.Def).Kind() == avm.Word:
		return "AVMUint64"
	}
	return u.named(t)
}

// structure notes the fields of a record under its name, and those of its
// fields that are records.
func (u *unit) structure(t check.Type, structs object) string {
	if t.Class == nil || !t.Class.Struct && !t.Class.Record || len(t.Class.Fields) == 0 {
		return "" // PuyaPy does not note empty records, and those inside of an array or a tuple
	}
	title := u.title(t.Class)
	if structs[title] == nil {
		rows := []object{}
		structs[title] = rows
		for _, f := range t.Class.Fields {
			row := object{"name": f.Name, "type": u.named(f.Type)}
			if name := u.structure(f.Type, structs); name != "" {
				row["type"] = name
			}
			rows = append(rows, row)
		}
		structs[title] = rows
	}
	return title
}

// alphabetic puts the names in the order that PuyaPy uses for all bare methods
// together.
func alphabetic(o object) object {
	for _, names := range o {
		slices.Sort(names.([]string))
	}
	return o
}

func actionsOf(list []front.Binding) object {
	o := map[bool][]string{true: {}, false: {}}
	for _, b := range list {
		if name := check.Actions[b.Action]; b.Create && (name == "CloseOut" || name == "UpdateApplication") {
			continue // no application exists that could do it, and ARC-56 has no word for it
		}
		o[b.Create] = append(o[b.Create], check.Actions[b.Action])
	}
	return object{"create": o[true], "call": o[false]}
}
