package front

import (
	"cmp"
	"go/ast"
	"go/token"
	"maps"
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// This file tells what to write instead of a form that a Go programmer expects.
// The messages of the other files end with one of these texts, or with nothing.

// instead maps names that no contract declares to the form that does the same.
var instead = map[string]string{
	"assert":    "write Assert(ok, \"message\")",
	"binary":    "write Itob(n) for the eight bytes of a number and ExtractUint64(b, i) to read them",
	"block":     "write global.Round for the round and global.LatestTimestamp for the time of the last block",
	"caller":    "write txn.Sender",
	"exp":       "write Pow(x, n)",
	"payment":   sends,
	"send":      sends,
	"strconv":   "Itob(n) has the eight bytes of a number, its digits need a loop with n % 10",
	"timestamp": "write global.LatestTimestamp",
	"transfer":  sends,
	"cap":       "an array has no capacity, write len(xs) for its length",
	"clear":     "write xs = []T{} for an empty array, or delete(m, k) for one entry of a map in storage",
	"concat":    "write x + y",
	"copy":      "an assignment copies the whole value, and Replace(b, i, part) changes a part of bytes",
	"fmt":       "the only output is Log(b) with bytes, or Emit(e) with a record",
	"make":      "write []T{} for an empty array, append(xs, v) makes it grow",
	"math":      "import \"tealgo/math\" for its functions, and write ^0 for the highest uint64",
	"msg":       "write txn.Sender for the caller, and take a payment as a parameter of type pay",
	"new":       "there are no pointers, declare a variable as in var x T",
	"print":     "the only output is Log(b) with bytes, or Emit(e) with a record",
	"println":   "the only output is Log(b) with bytes, or Emit(e) with a record",
	"recover":   "a failure undoes the whole transaction group and nothing can stop it",
	"require":   "write Assert(ok, \"message\")",
	"revert":    "write panic(\"message\")",
	"self":      "write app.Address for the account of this application",
	"strings":   "write Contains(b, part), HasPrefix(b, part), HasSuffix(b, part) or Join(parts, by)",
	"time":      "write global.LatestTimestamp for the time of the last block in seconds",

	"any": "values have one type, which a generic function takes as in func f[T any](x T)", "bool": "write x != 0", "address": "write AsAddress(b)",
	"int": noSign, "int8": noSign, "int16": noSign, "int32": noSign, "int64": noSign, "uint": noSign, "rune": "a character is a number, use uint64", "float32": noFloat, "float64": noFloat,
}

// otherwise maps names of methods that a descriptor does not have.
var otherwise = map[string]string{"add": "write the new value with Set, or x += y", "contains": "write Exists", "has": "write Exists", "len": "a program cannot count the entries of a map",
	"load": "write Must, Get or GetOr", "put": "write Set", "remove": "write Delete", "store": "write Set", "value": "write Must, Get or GetOr"}

const (
	sends       = "itxn.Submit(itxn.Payment{...}) or itxn.Submit(itxn.AssetTransfer{...}) sends"
	noSign      = "numbers have no sign, use uint64"
	noVariables = "package variables can only declare storage descriptors, as in var total = Global[uint64](\"total\") or var funds = BoxMap[address, uint64](\"f\")"
	noFloat     = "use a fixed-point type such as ufixed64x2, or whole numbers of a small unit"
)

// oddStatement says why Go has a statement that TealGo has not.
func oddStatement(s ast.Stmt) string {
	switch s.(type) {
	case *ast.GoStmt, *ast.SelectStmt, *ast.SendStmt:
		return ": a program has one thread, there are no goroutines and channels"
	case *ast.DeferStmt:
		return ": there is no defer, call the function before each return. A failure undoes everything by itself"
	case *ast.TypeSwitchStmt:
		return ": every value has one known type"
	}
	return ""
}

// oddExpr is the same for an expression.
func oddExpr(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.FuncLit:
		return ": there are no function values, declare the function outside of this one"
	case *ast.TypeAssertExpr:
		return ": every value has one known type"
	case *ast.MapType:
		return ": maps are in storage only, as in var funds = BoxMap[address, uint64](\"f\")"
	case *ast.ArrayType:
		return ": this is a type and no value, []T{} is an empty array"
	case *ast.CompositeLit:
		if _, inner := e.Type.(*ast.SelectorExpr); inner {
			return ": itxn.Submit(...) sends it"
		}
	}
	return ""
}

// hint puts a text of the tables behind a message.
func hint(text string) string {
	if text == "" {
		return ""
	}
	return ": " + text
}

// spelling finds the only name that differs from another one in upper and lower case.
func spelling(name string, all []string) string {
	found := ""
	for _, other := range all {
		if strings.EqualFold(name, other) && name != other {
			if found != "" {
				return ""
			}
			found = other
		}
	}
	return found
}

// among names the right spelling, or all names if they are few.
func among(name string, all []string) string {
	if other := spelling(name, all); other != "" {
		return "write " + other
	}
	if len(all) == 0 || len(all) > 12 {
		return ""
	}
	return "it has " + strings.Join(all, ", ")
}

// unnamed is the hint for a name that nothing declares.
func (u *unit) unnamed(name string) string {
	if hashes[strings.ToLower(name)] {
		return hint("write Hash(" + strings.ToLower(name) + ", b)")
	}
	if text := instead[name]; text != "" {
		return hint(text)
	}
	names := slices.Collect(maps.Keys(builtinIndex))
	for other := range maps.Keys(u.taken) {
		if u.taken[other] {
			names = append(names, other)
		}
	}
	if other := spelling(name, names); other != "" {
		if !u.taken[other] {
			other = cmp.Or(fieldForms[other], other)
		}
		return hint("write " + other)
	}
	if text := instead[strings.ToLower(name)]; text != "" {
		return hint(text)
	}
	return u.nearest("", name)
}

// valueless is the hint for a name that is declared or built in but no value.
func (u *unit) valueless(name string, symbol string) string {
	switch {
	case u.funcs[symbol] == nil && !u.taken[symbol] && fieldForms[name] != "":
		return ": write " + fieldForms[name]
	case u.funcs[symbol] == nil && !u.taken[symbol] && builtinIndex[name] && FieldForm("global", name) != "":
		return ": it is a function, as in " + name + "(who), and a field, as in " + FieldForm("global", name)
	case u.funcs[symbol] != nil, !u.taken[symbol] && builtinIndex[name]:
		return ", call it as in " + name + "(...)"
	case !u.taken[symbol] && contextual(name):
		return ": it goes right before a field, without parentheses, as in " + map[string]string{"txn": "txn.Sender", "global": "global.Round", "app": "app.Address"}[name]
	case name == "nil":
		return ": there are no pointers and no errors to compare. Empty values are \"\", Zero() and arrays with len(xs) == 0"
	case name == "bytes":
		return ": it is a type. Compare bytes with == and join them with +"
	case u.types[symbol] != nil, u.aliases[symbol] != nil, typeNames[name]:
		return ": it is a type"
	}
	return ""
}

// offered is the hint for a name that itxn or avm does not have, or has only as a
// function.
func (b *body) offered(space, name string) string {
	switch {
	case space == "avm":
		return hint(strings.TrimPrefix(b.unnamed(name), ": "))
	case avm.Ops["itxn"].Types[name] != "":
		return ": write InnerField(" + name + ") for a field of the last inner transaction"
	}
	return ": itxn.Submit(itxn.Payment{...}) sends a transaction"
}

// ofGroup refuses a call on a member of the group, which has fields only.
func (b *body) ofGroup(f *ast.SelectorExpr) {
	from, name := "Group(i)", f.Sel.Name
	if id, ok := ast.Unparen(f.X).(*ast.Ident); ok {
		from = id.Name
	}
	switch name {
	case "Arg":
		name = "ApplicationArgs"
	case "ArgCount":
		name = "NumAppArgs"
	}
	switch {
	case avm.Ops["gtxns"].Types[name] != "":
		b.fail(f.Sel.Pos(), "E_TYPE", "a transaction has fields and no methods: write %s.%s without ()", from, name)
	case avm.Ops["gtxnsas"].Types[name] != "":
		b.fail(f.Sel.Pos(), "E_TYPE", "a transaction has fields and no methods: write %s.%s[n]", from, name)
	}
	b.fail(f.Sel.Pos(), "E_TYPE", "a transaction has no field %s", name)
}

// lacks is the hint for a field or method that a type does not have.
func (b *body) lacks(t ir.Type, name string) string {
	l := b.layout(t)
	long := slices.Contains([]string{"len", "length", "size", "count"}, strings.ToLower(name))
	switch {
	case long && (t == ir.Bytes || t == ir.String || l != nil && l.list):
		return hint("write len(x)")
	case l != nil && l.list && l.n == 0 && slices.Contains([]string{"append", "push", "add"}, strings.ToLower(name)):
		return hint("write xs = append(xs, v)")
	case l != nil && l.list && l.n == 0 && strings.EqualFold(name, "pop"):
		return hint("write xs, last = Pop(xs)")
	case hidden(t):
		if of := b.behind(t); !b.split[t] && slices.Contains(b.layouts[of].names, name) {
			return ", convert it with " + shown(of) + "(...)"
		}
	case l != nil && l.names != nil:
		return hint(among(name, l.names))
	}
	return ""
}

// clash tells what a name that cannot be declared again stands for already.
func (u *unit) clash(id *ast.Ident) string {
	switch id.Name {
	case "_":
		return ""
	case "txn", "global", "app", "avm", "itxn":
		return ": " + id.Name + " is built in, as in " + map[string]string{"txn": "txn.Sender", "global": "global.Round", "app": "app.Address",
			"avm": "avm.Len(x)", "itxn": "itxn.Submit(...)"}[id.Name]
	case "true", "false", "nil", "iota":
		return ": " + id.Name + " is a word of Go"
	}
	if !u.taken[u.sym(id)] {
		switch {
		case references[ir.Type(id.Name)] != "" || abiTransactions[id.Name]:
			return ": " + id.Name + " is the built-in type of a method input, choose a longer name"
		case typeNames[id.Name]:
			return ": " + id.Name + " is a built-in type, choose a longer name"
		case reserved(id.Name):
			return ": " + id.Name + " is a built-in function"
		}
		return ""
	}
	kind, at := u.declared(u.sym(id))
	if c := u.constants[u.sym(id)]; kind == "" && c != nil {
		kind, at = "a constant", c.name.Pos() // of this function
	}
	if kind == "" {
		return ""
	}
	p := u.files.PositionFor(at, false)
	where := "line " + itoa(p.Line)
	if here := u.files.PositionFor(id.Pos(), false); p.Filename != here.Filename {
		where = p.Filename + " " + where
	}
	return ": it is " + kind + ", declared on " + where
}

// declared finds the declaration of a symbol outside of functions.
func (u *unit) declared(symbol string) (kind string, at token.Pos) {
	for _, d := range u.decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			if d.Recv == nil && u.sym(d.Name) == symbol {
				return "a function", d.Name.Pos()
			}
		case *ast.GenDecl:
			for _, s := range d.Specs {
				switch s := s.(type) {
				case *ast.TypeSpec:
					if u.sym(s.Name) == symbol {
						return "a type", s.Name.Pos()
					}
				case *ast.ValueSpec:
					for _, id := range s.Names {
						if u.sym(id) != symbol {
							continue
						}
						switch {
						case d.Tok == token.CONST:
							return "a constant", id.Pos()
						case u.failed[symbol] != nil:
							return "an error", id.Pos()
						case u.embedded[symbol] != nil:
							return "a program", id.Pos()
						}
						return "a value in storage", id.Pos()
					}
				}
			}
		}
	}
	return "", token.NoPos
}

// calculate is the hint for an operator that a type does not have.
func (b *body) calculate(op token.Token, t ir.Type) string {
	bits, decimals := base(t).Number()
	l := b.layout(t)
	calculates := wordOps[op] != "" || op == token.AND_NOT
	switch {
	case decimals > 0 && calculates:
		return ": calculate with Scaled(x), and FromScaled[" + shown(t) + "](n) takes the result back"
	case bits > 0 && bits < 64 && calculates:
		y := "uint64(y)"
		if op == token.ADD || op == token.SUB {
			y = "1"
		}
		return ": calculate in uint64, as in Narrow[" + shown(t) + "](uint64(x) " + op.String() + " " + y + "), which fails if the result does not fit"
	case bits > 64 && largeOps[op] != "":
		return ": calculate with Big, as in Narrow[" + shown(t) + "](Big(x) " + op.String() + " Big(y)), which fails if the result does not fit"
	case t == ir.Bytes && byteOps[op] != "":
		return ": use " + byteOps[op]
	case (op == token.EQL || op == token.NEQ) && l != nil && l.compound():
		return ": compare the bytes, as in Encode(x) " + op.String() + " Encode(y)"
	}
	return ""
}

// crossing tells how to get a value of one type from one of another form.
func (u *unit) crossing(want, got ir.Type) string {
	to, fixed := integer(want)
	from, number := integer(got)
	whole := large(base(got))
	form := ""
	switch {
	case want != got && base(want) == base(got), text(want) && text(got):
		form = shown(want)
	case u.alike(want, got):
		form = shown(want)
	case fixed && number && to >= from && to <= 64:
		form = shown(want)
	case fixed && number && to >= from:
		form = "Narrow[" + shown(want) + "]"
	case fixed && (number || whole):
		return ", convert it with Narrow[" + shown(want) + "](...), which fails if the value does not fit"
	case want == ir.Big && number:
		form = "Big"
	case want == ir.Legacy && number:
		form = "Legacy"
	case want == ir.Bytes && got == ir.String:
		form = "bytes"
	case want == ir.String && got == ir.Bytes:
		form = "string"
	case want != base(want) && base(want) == ir.Address && got == ir.Bytes:
		form = shown(want) + "(AsAddress"
		return ", convert it with " + form + "(...))"
	case want == ir.Bytes && got == ir.Address:
		form = "AddressBytes"
	case want == ir.Address && got == ir.Bytes:
		return ", convert it with AsAddress(...), or write Zero() for no address"
	case want == ir.Uint && got == ir.Bytes:
		form = "Btoi"
	case want == ir.Bytes && got == ir.Uint:
		form = "Itob"
	case flags(want) && number:
		return ", compare it as in x != 0"
	}
	if form == "" {
		return ""
	}
	return ", convert it with " + form + "(...)"
}

// between is crossing for two operands, from the smaller to the larger type.
func (u *unit) between(x, y ir.Type) string {
	_, single := integer(x)
	_, other := integer(y)
	if x == ir.Bytes && y == ir.Uint {
		return ", convert the uint64 with Itob(...)"
	}
	if single && !other && !large(base(y)) || other && !single && !large(base(x)) {
		return "" // most likely a wrong name
	}
	a, _ := integer(x)
	c, _ := integer(y)
	if large(base(y)) || single && other && c > a {
		x, y = y, x
	}
	return strings.Replace(u.crossing(x, y), "convert it", "convert the "+shown(y), 1)
}

// several is the hint for a target of an assignment to more than one.
func several(e ast.Expr) string {
	if path, base := steps(e); len(path) > 0 {
		if _, ok := base.(*ast.Ident); ok {
			return ": assign to fields and elements of a variable one at a time"
		}
	}
	return ""
}

// surplus is the hint for a call with more results than names.
func surplus(names, values int, from []ast.Expr) string {
	if len(from) == 1 && names < values {
		return ", write _ for each one that is not needed"
	}
	return ""
}

// unused is the hint for a call whose result is lost.
func unused(e ast.Expr) string {
	if call, ok := e.(*ast.CallExpr); ok {
		if name, _ := bareName(call.Fun); name == "append" {
			return ", or keep the longer array with xs = append(xs, v)"
		}
	}
	return ""
}

var unary = map[token.Token]string{token.SUB: "numbers have no sign, write y - x", token.ADD: "leave it out", token.ARROW: "there are no channels"}

// lacksMethod is the hint for a method that no descriptor has, or not this one.
func (b *body) lacksMethod(d *Slot, name string) string {
	if text := otherwise[strings.ToLower(name)]; text != "" && (d.KeyType != "" || !strings.EqualFold(name, "len")) {
		return hint(text)
	}
	all := []string{"Must", "Get", "GetOr", "Exists", "Set", "Delete"}
	if d.Scope == "box" {
		all = append(all, "Create", "Part", other)
	}
	return hint(among(name, all))
}

// spelled is spelling for the keys of a table.
func spelled(name string, table map[string]string) string {
	if other := spelling(name, slices.Collect(maps.Keys(table))); other != "" {
		return "write " + other
	}
	return ""
}

func fieldName(e ast.Expr) string {
	if id, ok := e.(*ast.KeyValueExpr).Key.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}

// unlisted is the hint for a loop over a value without elements.
func unlisted(t ir.Type) string {
	if text(t) {
		return ": its characters are not its bytes, write range bytes(x) for the bytes"
	}
	return ""
}

// constantRemedy is remedy between constants, where a conversion checks the value.
func constantRemedy(want, got ir.Type) string {
	if want == got || !isInteger(want) || !isInteger(got) {
		return ""
	}
	return ", convert it with " + shown(want) + "(...)"
}

// unstored is the hint for a type that global and local state do not take.
func unstored(t ir.Type) string {
	if isInteger(t) {
		return ": a value in state is a uint64 or bytes, use uint64"
	}
	return ": a value in state is a uint64 or bytes, use a box or keep Encode(x) as bytes"
}
