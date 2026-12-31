package front

import (
	"encoding/base64"
	"go/ast"
	"go/token"
	"math/big"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/AlgoNode/tealgo/compiler/ir"
)

// object is a JSON object. The encoder sorts its keys. Plain maps suffice
// because no maintained Go package offers ARC-56 types. The official Go SDK
// has none, and the one in AlgoPlonk is an AGPL test helper.
type object = map[string]any

// interfaceOf builds the ARC-56 description of a checked application from its
// declarations. What they do not state is left out: scratch declarations do
// not exist yet, a manual router names no arguments, and
// compilerInfo cannot name this compiler, which also rules out byteCode and
// sourceInfo. compiler.ClientSpec adds those two for client generators.
func (u *unit) interfaceOf(app *App, entries []*entry) object {
	docs := u.docs()
	told := u.told(entries)
	structs, methods := object{}, []object{}
	var bare []Binding
	for i := range app.Routes {
		r := &app.Routes[i]
		if r.Signature == "" {
			bare = append(bare, r.Bindings...)
			continue
		}
		name, in, out := splitSignature(r.Signature)
		returns, args := object{"type": out}, []object{}
		m := object{"name": name, "returns": returns, "actions": actionsOf(r.Bindings)}
		for _, t := range in {
			args = append(args, object{"type": t})
		}
		m["args"] = args
		for _, e := range entries {
			if e.route.Signature != r.Signature {
				continue
			}
			for i, p := range e.fn.Params {
				args[i]["name"] = p.Name
				set(args[i], "struct", u.structOf(p.Type, structs))
				if isRaw(p.Type) {
					r.RawInputs = append(r.RawInputs, i)
				}
			}
			for _, t := range e.fn.Results {
				if s := u.structOf(t, structs); len(e.fn.Results) == 1 {
					set(returns, "struct", s)
				}
			}
			set(m, "desc", told(docs[u.sym(e.decl.Name)], e.decl.Name.Name))
			if len(e.events) > 0 {
				m["events"] = u.eventObjects(e.events, docs, structs)
			}
		}
		if r.Readonly {
			m["readonly"] = true
		}
		methods = append(methods, m)
	}
	named := map[[2]string]Slot{}
	keys, maps := map[string]object{"global": {}, "local": {}, "box": {}}, map[string]object{"global": {}, "local": {}, "box": {}}
	values := map[ir.Type]string{ir.Uint: "AVMUint64", ir.Bytes: "AVMBytes", ir.Address: "address"}
	for _, s := range app.Slots {
		if s.Foreign {
			continue
		}
		key, value := base64.StdEncoding.EncodeToString([]byte(s.Key)), values[s.Type]
		if s.Scope == "box" || value == "" {
			value = u.abiName(s.Type, structs)
		}
		name := u.published(s.Name)
		group := [2]string{s.Scope, name}
		if s.KeyType != "" {
			group[0] += " map"
		}
		if other, twice := named[group]; twice {
			u.report(s.at, "E_SCHEMA", "the interface cannot describe both %s and %s, rename one", other.symbol, s.symbol)
		}
		named[group] = s
		row := object{"valueType": value}
		set(row, "desc", docs[s.symbol])
		if s.KeyType != "" {
			row["prefix"], row["keyType"] = key, u.abiName(s.KeyType, structs)
			maps[s.Scope][name] = row
			continue
		}
		row["key"], row["keyType"] = key, keyType(s.Key)
		keys[s.Scope][name] = row
	}
	size := func(r Reserve) object { return object{"ints": r.Reserved[0], "bytes": r.Reserved[1]} }
	c := object{
		"arcs": u.numbers(app), "name": u.file.Name.Name, "networks": object{}, "structs": structs, "methods": methods,
		"bareActions": actionsOf(bare), "events": u.eventObjects(app.Events, docs, structs),
		"state": object{
			"schema": object{"global": size(app.Global), "local": size(app.Local)},
			"keys":   keys,
			"maps":   maps,
		},
	}
	set(c, "desc", told(strings.TrimSpace(u.file.Doc.Text()), ""))
	if len(app.Templates) > 0 {
		c["templateVariables"] = u.templateVariables(app.Templates)
	}
	return c
}

// told returns a function that gives the entries in a comment the names that
// clients know. The comment of a function starts with its name. Elsewhere a
// name counts if it cannot be a word of English.
func (u *unit) told(entries []*entry) func(text, own string) string {
	names := map[string]string{}
	for _, e := range entries {
		if e.decl == nil {
			continue
		}
		name := e.decl.Name.Name
		names[name], _ = wireOf(name)
		if wire, _, ok := strings.Cut(e.route.Signature, "("); ok {
			names[name] = wire
		}
	}
	return func(text, own string) string {
		at := 0
		return word.ReplaceAllStringFunc(text, func(name string) string {
			start := at + strings.Index(text[at:], name)
			at = start + len(name)
			wire, ok := names[name]
			if ok && (start == 0 && name == own || IsName(text, start, at)) {
				return wire
			}
			return name
		})
	}
}

var word = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`)

// IsName tells whether a word in the text of a comment can only be the name of
// a function: it has a capital letter, digit or underscore inside, or stands
// before a parenthesis or between back quotes, and not behind a dot.
func IsName(text string, start, end int) bool {
	if start > 0 && text[start-1] == '.' {
		return false
	}
	before, after := text[:start], text[end:]
	return strings.ContainsAny(text[start+1:end], "ABCDEFGHIJKLMNOPQRSTUVWXYZ_0123456789") || strings.HasPrefix(after, "(") ||
		strings.HasSuffix(before, "`") && strings.HasPrefix(after, "`")
}

// set leaves out an empty text.
func set(o object, key, text string) {
	if text != "" {
		o[key] = text
	}
}

// docs returns the doc comments of declarations. Text drops directives. ARC-56
// has no place for the comment of a record unless it is an event.
func (u *unit) docs() map[string]string {
	docs := map[string]string{}
	for _, d := range u.decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			docs[u.sym(d.Name)] = strings.TrimSpace(d.Doc.Text())
		case *ast.GenDecl:
			switch s := d.Specs[0].(type) {
			case *ast.ValueSpec:
				docs[u.sym(s.Names[0])] = strings.TrimSpace(d.Doc.Text())
				if d.Tok == token.VAR && d.Lparen.IsValid() { // each has its own
					for _, s := range d.Specs {
						s := s.(*ast.ValueSpec)
						docs[u.sym(s.Names[0])] = strings.TrimSpace(s.Doc.Text())
					}
				}
			case *ast.TypeSpec:
				docs[u.sym(s.Name)] = strings.TrimSpace(d.Doc.Text())
			}
		}
	}
	return docs
}

func actionsOf(list []Binding) object {
	create, call := []string{}, []string{}
	for _, b := range list {
		if b.Create {
			create = append(create, actions[b.Action])
		} else {
			call = append(call, actions[b.Action])
		}
	}
	return object{"create": create, "call": call}
}

// splitSignature takes a checked signature apart.
func splitSignature(s string) (name string, in []string, out string) {
	open := strings.IndexByte(s, '(')
	depth, start := 0, open+1
	for i := open; ; i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
		}
		if depth == 0 || depth == 1 && s[i] == ',' {
			if i > start {
				in = append(in, s[start:i])
			}
			start = i + 1
		}
		if depth == 0 {
			return s[:open], in, s[start:]
		}
	}
}

// typeName matches record names that ARC-56 would read as a type.
var typeName = regexp.MustCompile(`^(void|AVMBytes|AVMString|AVMUint64|uint[0-9]+|ufixed[0-9]+x[0-9]+)$`)

// structOf returns the struct name of a record, or "" for any other type. It
// describes all records in t. ARC-56 can name a record only as a whole value
// or a field. Inside an array or several results it is a plain tuple.
func (u *unit) structOf(t ir.Type, structs object) string {
	name := string(t)
	if isRaw(t) {
		name = name[len("Raw[") : len(name)-1]
	}
	l := u.layout(ir.Type(name))
	if l != nil && l.list {
		u.structOf(l.of, structs)
	}
	if l == nil || l.names == nil {
		return ""
	}
	if other := u.structs[l.name]; other != "" && other != l.symbol {
		u.report(u.types[l.symbol].Pos(), "E_ABI", "the interface cannot describe both %s and %s, rename one", other, l.symbol)
	}
	u.structs[l.name] = l.symbol
	fields := []object{}
	for i, f := range l.types {
		fields = append(fields, object{"name": l.names[i], "type": u.abiName(f, structs)})
	}
	if typeName.MatchString(l.name) {
		return ""
	}
	structs[l.name] = fields
	return l.name
}

// abiName returns the struct name of a record and the ABI type of any other t.
func (u *unit) abiName(t ir.Type, structs object) string {
	if name := u.structOf(t, structs); name != "" {
		return name
	}
	return u.layout(t).wire
}

// keyType calls a key a string only if it reads as text.
func keyType(key string) string {
	if !utf8.ValidString(key) || strings.ContainsFunc(key, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return "AVMBytes"
	}
	return "AVMString"
}

// templateVariables gives each value in the encoding of its type.
func (u *unit) templateVariables(list []Template) object {
	all := object{}
	for _, t := range list {
		c, kind := u.consts[u.templates[t.Name]], string(t.Type)
		value := []byte(c.Data)
		if bits, fixed := width(t.Type); fixed && bits <= 64 {
			value = new(big.Int).SetUint64(c.Word).FillBytes(make([]byte, bits/8))
		}
		switch t.Type {
		case ir.Uint:
			kind = "AVMUint64"
		case ir.Bytes:
			kind = "AVMBytes"
		case ir.Bool:
			value = []byte{byte(c.Word << 7)}
		}
		all[t.Name] = object{"type": kind, "value": base64.StdEncoding.EncodeToString(value)}
	}
	return all
}

// stateKey is the position of the key among the operands of a state access.
var stateKey = map[string]int{"app_global_get_ex": 1, "app_global_put": 0, "app_global_del": 0,
	"app_local_get_ex": 2, "app_local_put": 1, "app_local_del": 1}

// partial names the parts of the interface that may be incomplete: the routes
// of a manual router, and a scope that the programs access with a key that is
// computed outside a map or belongs to no descriptor. Every raw box operation
// counts, and so does a descriptor that the interface leaves out, unless the
// application that they name is another one for certain. State is different:
// nothing writes it but the application itself, and each such write counts. So
// a read of an unknown application hides nothing.
func (u *unit) partial(app *App) []string {
	declared, open, seen := map[string]bool{}, map[string]bool{}, map[*ir.Func]bool{}
	_, open["box"] = u.direct["box"]
	for _, s := range app.Slots {
		open["box"] = open["box"] || s.Foreign && s.unsure
		declared[s.Scope+" "+s.Key] = true
	}
	var visit func(f *ir.Func)
	visit = func(f *ir.Func) {
		if f == nil || seen[f] {
			return
		}
		seen[f] = true
		known := map[*ir.Value]ir.Const{}
		for _, b := range f.Blocks {
			for _, in := range b.Code {
				visit(in.Callee)
				switch {
				case in.Op == ir.OpConst:
					known[in.Res[0]] = in.Const
				case in.Op == "global" && in.Imm[0] == "CurrentApplicationID":
					known[in.Res[0]] = ir.Const{} // as good as zero
				}
				at, state := stateKey[in.Op]
				if !state || u.mapped[in] {
					continue
				}
				if strings.HasSuffix(in.Op, "get_ex") {
					if app, ok := known[in.Args[at-1]]; !ok || app.Word != 0 {
						continue // the state of another application
					}
				}
				scope := strings.Split(in.Op, "_")[1]
				if key, ok := known[in.Args[at]]; !ok || !declared[scope+" "+key.Data] {
					open[scope] = true
				}
			}
		}
	}
	visit(app.Approval)
	visit(app.Clear)
	list := []string{}
	for _, part := range []string{"routes", "global", "local", "box"} {
		if open[part] || part == "routes" && app.Manual {
			list = append(list, part)
		}
	}
	return list
}
