package front

import (
	"go/ast"
	"go/token"
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// simple maps one built-in to one operation. Signature letters are
// U uint64, B bytes, S string, A address, P bool, C cell and N biguint.
type simple struct {
	in, out string
	op      string
	imm     []string
}

var letters = map[byte]ir.Type{'U': ir.Uint, 'B': ir.Bytes, 'S': ir.String, 'A': ir.Address, 'P': ir.Bool, 'C': ir.Cell, 'N': ir.Big}

var simples = map[string]simple{
	"Itob":            {"U", "B", "itob", nil},
	"ModExp":          {"BBB", "B", "bmodexp", nil},
	"BigBytes":        {"B", "N", ir.OpView, nil},
	"BigAdd":          {"NN", "N", "b+", nil},
	"BigSub":          {"NN", "N", "b-", nil},
	"BigMul":          {"NN", "N", "b*", nil},
	"BigDiv":          {"NN", "N", "b/", nil},
	"BigMod":          {"NN", "N", "b%", nil},
	"BigSqrt":         {"N", "N", "bsqrt", nil},
	"BigEq":           {"NN", "P", "b==", nil},
	"BigLT":           {"NN", "P", "b<", nil},
	"BigLE":           {"NN", "P", "b<=", nil},
	"MulWide":         {"UU", "UU", "mulw", nil},
	"AddWide":         {"UU", "UU", "addw", nil},
	"DivWide":         {"UUU", "U", "divw", nil},
	"DivModWide":      {"UUUU", "UUUU", "divmodw", nil},
	"Pow":             {"UU", "U", "exp", nil},
	"PowWide":         {"UU", "UU", "expw", nil},
	"Sqrt":            {"U", "U", "sqrt", nil},
	"SetByte":         {"BUU", "B", "setbyte", nil},
	"BytesAnd":        {"BB", "B", "b&", nil},
	"BytesOr":         {"BB", "B", "b|", nil},
	"BytesXor":        {"BB", "B", "b^", nil},
	"BytesNot":        {"B", "B", "b~", nil},
	"ZeroBytes":       {"U", "B", "bzero", nil},
	"Btoi":            {"B", "U", "btoi", nil},
	"Zero":            {"", "A", "global", []string{"ZeroAddress"}},
	"AddressBytes":    {"A", "B", ir.OpView, nil},
	"AsString":        {"B", "S", ir.OpView, nil},
	"StringBytes":     {"S", "B", ir.OpView, nil},
	"Extract":         {"BUU", "B", "extract3", nil},
	"ExtractUint16":   {"BU", "U", "extract_uint16", nil},
	"ExtractUint32":   {"BU", "U", "extract_uint32", nil},
	"ExtractUint64":   {"BU", "U", "extract_uint64", nil},
	"Replace":         {"BUB", "B", "replace3", nil},
	"ByteAt":          {"BU", "U", "getbyte", nil},
	"CellBytes":       {"C", "B", ir.OpCheck, nil},
	"CellUint":        {"C", "U", ir.OpCheck, nil},
	"Log":             {"B", "", "log", nil},
	"GDelete":         {"B", "", "app_global_del", nil},
	"LDelete":         {"AB", "", "app_local_del", nil},
	"BoxGet":          {"B", "BP", "box_get", nil},
	"BoxLen":          {"B", "UP", "box_len", nil},
	"BoxExtract":      {"BUU", "B", "box_extract", nil},
	"BoxCreate":       {"BU", "P", "box_create", nil},
	"BoxDelete":       {"B", "P", "box_del", nil},
	"BoxPut":          {"BB", "", "box_put", nil},
	"BoxResize":       {"BU", "", "box_resize", nil},
	"BoxReplace":      {"BUB", "", "box_replace", nil},
	"BoxSplice":       {"BUUB", "", "box_splice", nil},
	"OtherBoxGet":     {"UB", "BP", "app_box_get", nil},
	"OtherBoxLen":     {"UB", "UP", "app_box_len", nil},
	"OtherBoxExtract": {"UBUU", "B", "app_box_extract", nil},
	"OtherBoxCreate":  {"UBU", "P", "app_box_create", nil},
	"OtherBoxDelete":  {"UB", "P", "app_box_del", nil},
	"OtherBoxPut":     {"UBB", "", "app_box_put", nil},
	"OtherBoxResize":  {"UBU", "", "app_box_resize", nil},
	"OtherBoxReplace": {"UBUB", "", "app_box_replace", nil},
	"OtherBoxSplice":  {"UBUUB", "", "app_box_splice", nil},

	"Balance":           {"A", "U", "balance", nil},
	"MinBalance":        {"A", "U", "min_balance", nil},
	"OnlineStake":       {"", "U", "online_stake", nil},
	"OptedIn":           {"AU", "P", "app_opted_in", nil},
	"CreatedID":         {"U", "U", "gaids", nil},
	"VerifyEd25519":     {"BBB", "P", "ed25519verify", nil},
	"VerifyEd25519Bare": {"BBB", "P", "ed25519verify_bare", nil},
	"JSONString":        {"BB", "S", "json_ref", []string{"JSONString"}},
	"JSONUint64":        {"BB", "U", "json_ref", []string{"JSONUint64"}},
	"JSONObject":        {"BB", "B", "json_ref", []string{"JSONObject"}},
}

// keyed maps one built-in to one operation whose field is the first argument. A
// row without immediates takes every field of the operation.
var keyed = map[string]simple{
	"VerifyECDSA":         {"BBBBB", "P", "ecdsa_verify", nil},
	"RecoverECDSA":        {"BUBB", "BB", "ecdsa_pk_recover", []string{"Secp256k1"}}, // the node always fails for the other curve
	"DecompressECDSA":     {"B", "BB", "ecdsa_pk_decompress", nil},
	"CurveAdd":            {"BB", "B", "ec_add", nil},
	"CurveScalarMul":      {"BB", "B", "ec_scalar_mul", nil},
	"CurveMultiScalarMul": {"BB", "B", "ec_multi_scalar_mul", nil},
	"CurvePairingCheck":   {"BB", "P", "ec_pairing_check", nil},
	"CurveSubgroupCheck":  {"B", "P", "ec_subgroup_check", nil},
	"CurveMapTo":          {"B", "B", "ec_map_to", nil},
	"VerifyVRF":           {"BBB", "BP", "vrf_verify", nil},
	"VerifyFalcon":        {"BBB", "P", "falcon_verify", nil},
	"VerifyMLDSA":         {"BBBB", "P", "mldsa_verify", nil},
	"MiMC":                {"B", "B", "mimc", nil},
	"Poseidon2":           {"B", "B", "poseidon2", nil},
	"Base64Decode":        {"B", "B", "base64_decode", nil},
}

// builtinName strips the avm qualifier and type arguments.
func builtinName(e ast.Expr) (name string, qualified, ok bool) {
	if x, generic := e.(*ast.IndexExpr); generic {
		e = x.X
	}
	switch e := e.(type) {
	case *ast.Ident:
		return e.Name, false, true
	case *ast.SelectorExpr:
		if id, isName := e.X.(*ast.Ident); isName && id.Name == "avm" {
			return e.Sel.Name, true, true
		}
	}
	return "", false, false
}

// bareName is builtinName without type arguments.
func bareName(e ast.Expr) (name string, qualified bool) {
	if _, generic := e.(*ast.IndexExpr); !generic {
		name, qualified, _ = builtinName(e)
	}
	return name, qualified
}

// call resolves the callee, then lowers its arguments in order.
func (b *body) call(e *ast.CallExpr) []*ir.Value {
	fun, param := e.Fun, ast.Expr(nil)
	var given []ast.Expr
	if x, ok := fun.(*ast.IndexExpr); ok {
		fun, param = x.X, x.Index
		given = []ast.Expr{param}
	} else if x, ok := fun.(*ast.IndexListExpr); ok {
		if id, ok := x.X.(*ast.Ident); ok && b.funcs[b.sym(id)] != nil && b.funcs[b.sym(id)].generic != nil {
			fun, given = x.X, x.Indices
		}
	}
	if byteSlice(fun) {
		return []*ir.Value{b.reads(e, ir.Bytes)}
	}
	switch f := fun.(type) {
	case *ast.ArrayType:
		return []*ir.Value{b.renamed(e, b.typeOf(f))}
	case *ast.Ident:
		if _, local := b.find(f.Name); local {
			b.fail(f.Pos(), "E_TYPE", "%s is not a function", f.Name)
		}
		if fn := b.funcs[b.sym(f)]; fn != nil && fn.generic != nil {
			return b.instantiate(e, fn, given)
		} else if fn != nil {
			return b.private(e, fn, param)
		}
		if t := b.integerNamed(f); t != "" {
			b.plain(shown(t), param)
			return []*ir.Value{b.convert(e, t)}
		}
		if spec := b.types[b.sym(f)]; spec != nil {
			if l := b.layout(b.typeOf(f)); l != nil && l.compound() {
				b.plain(f.Name, param)
				return []*ir.Value{b.renamed(e, b.typeOf(f))}
			}
		}
		if t := b.unit.bound[b.sym(f)]; t != "" && b.layouts[t] != nil {
			b.plain(f.Name, param)
			return []*ir.Value{b.renamed(e, t)}
		}
		if t := b.scalarNamed(f); t != "" {
			b.plain(f.Name, param)
			return []*ir.Value{b.reads(e, t)}
		}
		constructor := constructors[f.Name] != ""
		if b.taken[b.sym(f)] || !constructor && !builtinIndex[f.Name] && reserved(f.Name) {
			b.fail(f.Pos(), "E_TYPE", "%s is not a function%s", f.Name, hint(instead[f.Name]))
		}
		if constructor && (param != nil || fieldForms[f.Name] == "") {
			b.fail(f.Pos(), "E_SYNTAX", "%s belongs to package declarations", f.Name)
		}
		return b.builtin(e, f.Name, param)
	case *ast.SelectorExpr:
		if id, ok := f.X.(*ast.Ident); ok {
			if contextual(id.Name) {
				b.uncallable(e, id.Name, f.Sel)
			}
			if id.Name == "avm" {
				return b.builtin(e, f.Sel.Name, param)
			}
			if id.Name == "itxn" {
				if f.Sel.Name == "DefaultFee" {
					b.fail(f.Pos(), "E_INNER", "itxn.DefaultFee() is only the Fee of a transaction literal")
				} else if f.Sel.Name == "Submit" {
					b.plain("itxn.Submit", param)
					b.submission(e)
					return nil
				}
				b.fail(f.Sel.Pos(), "E_NAME", "unknown operation itxn.%s%s", f.Sel.Name, b.offered("itxn", f.Sel.Name))
			}
			if _, local := b.find(id.Name); !local && b.broken[b.sym(id)] {
				panic(bail{})
			}
		}
		if d, app := b.descriptorOf(f.X); d != nil {
			return b.storage(e, d, app, f.Sel, param)
		}
		if child := b.childOf(f.X); child != nil {
			b.plain(f.Sel.Name, param)
			return b.childValue(e, child, f.Sel)
		}
		if lit, ok := ast.Unparen(f.X).(*ast.CompositeLit); ok {
			if id, ok := lit.Type.(*ast.Ident); ok && b.remotes[b.sym(id)] != nil {
				b.plain(f.Sel.Name, param)
				return b.remoteCall(e, lit, b.remotes[b.sym(id)], f.Sel)
			}
		}
		return b.invoke(e, f, param)
	}
	b.fail(e.Pos(), "E_TYPE", "expression is not a function")
	return nil
}

func (b *body) private(e *ast.CallExpr, f *function, param ast.Expr) []*ir.Value {
	if param != nil {
		b.fail(param.Pos(), "E_TYPE", "%s takes no type arguments", f.fn.Name)
	}
	if len(b.marks[f.decl]) > 0 {
		hint := ""
		if builtinIndex[f.fn.Name] && fieldForms[f.fn.Name] == "" {
			hint = ", and it hides the built-in, which is avm." + f.fn.Name
		}
		b.fail(e.Pos(), "E_ROUTE", "entry %s cannot be called%s", f.fn.Name, hint)
	}
	if f.bad {
		panic(bail{})
	}
	return b.enters(f.fn, b.arguments(e, f.fn.Name, f.fn.Params))
}

// arguments evaluates those of a call for some parameters.
func (b *body) arguments(e *ast.CallExpr, name string, params []*ir.Local) (args []*ir.Value) {
	if e.Ellipsis.IsValid() {
		b.fail(e.Ellipsis, "E_SYNTAX", "variadic calls are not supported")
	}
	if vs := b.spread(e, name, len(params)); vs != nil {
		for i, v := range vs {
			args = append(args, b.fits(v, params[i].Type, e.Args[0]))
		}
		return args
	}
	for i, a := range e.Args {
		args = append(args, b.passes(a, params[i]))
	}
	return args
}

// spread returns the results of g in f(g()), where g has one for each of the n
// parameters of f, and nil for every other call with n arguments.
func (b *body) spread(e *ast.CallExpr, name string, n int) []*ir.Value {
	if n > 1 && len(e.Args) == 1 {
		if call, ok := ast.Unparen(e.Args[0]).(*ast.CallExpr); ok {
			vs := b.multi(call)
			if len(vs) == n {
				return vs
			} else if len(vs) > 1 {
				b.fail(e.Pos(), "E_TYPE", "%s takes %d arguments, got a call with %d results", name, n, len(vs))
			}
		}
	}
	b.arity(e, name, n)
	return nil
}

// fits requires that one of several results of the call at has type t.
func (b *body) fits(v *ir.Value, t ir.Type, at ast.Expr) *ir.Value {
	if v = b.suits(v, t, nil); v.Type != t {
		b.fail(at.Pos(), "E_TYPE", "want %s, got %s%s", t, v.Type, b.remedy(t, v.Type))
	}
	return v
}

// enters calls a function of the source.
func (b *body) enters(f *ir.Func, args []*ir.Value) []*ir.Value {
	in := &ir.Instr{Op: ir.OpCall, Callee: f, Args: args}
	for _, t := range f.Results {
		in.Res = append(in.Res, b.value(t))
	}
	b.add(in)
	return in.Res
}

func (b *body) arity(e *ast.CallExpr, name string, n int) {
	if len(e.Args) != n {
		b.fail(e.Pos(), "E_TYPE", "%s takes %d arguments, got %d", name, n, len(e.Args))
	}
}

func (b *body) storable(e ast.Expr, t ir.Type) {
	if !primitive(t) {
		b.fail(e.Pos(), "E_TYPE", "%s cannot be stored%s", t, unstored(t))
	}
}

func (b *body) builtin(e *ast.CallExpr, name string, param ast.Expr) []*ir.Value {
	if fieldForms[name] != "" {
		b.retired(e, name)
	}
	if !builtinIndex[name] {
		b.fail(e.Fun.Pos(), "E_NAME", "%s is not declared%s", name, b.unnamed(name))
	}
	s, ok := simples[name]
	first, field := 0, false
	if !ok {
		if s, field = keyed[name]; field {
			ok, first = true, 1
		}
	}
	if ok {
		b.plain(name, param)
		b.arity(e, name, first+len(s.in))
		if field {
			s.imm = []string{b.token(e.Args[0], func(f string) bool {
				_, known := avm.Ops[s.op].Codes[f]
				return known && (s.imm == nil || slices.Contains(s.imm, f))
			})}
		}
		if name == "StringBytes" && b.spelled(e.Args[0]) {
			return []*ir.Value{b.expr(e.Args[0])}
		}
		var args []*ir.Value
		for i, a := range e.Args[first:] {
			args = append(args, b.want(a, letters[s.in[i]]))
		}
		if strings.HasPrefix(s.op, "box_") || strings.HasPrefix(s.op, "app_box_") && !b.elsewhere(e.Args[0]) {
			b.direct["box"] = e.Pos()
		}
		if name == "GDelete" || name == "LDelete" {
			b.explicit(e, name)
		}
		var res []ir.Type
		for i := range s.out {
			res = append(res, letters[s.out[i]])
		}
		return b.op(s.op, res, s.imm, args...)
	}
	switch name {
	case "Assert":
		b.plain(name, param)
		if len(e.Args) != 1 && len(e.Args) != 2 {
			b.fail(e.Pos(), "E_TYPE", "Assert takes a condition and an optional message")
		}
		message, log := "", ""
		if len(e.Args) == 2 {
			message, log = b.message(e.Args[1])
		}
		b.require(e.Args[0], message, log)
		return nil
	case "Template":
		b.fail(e.Fun.Pos(), "E_SYNTAX", "Template belongs to package declarations, as in const fee = Template[uint64](\"FEE\")")
	case "Later":
		b.fail(e.Fun.Pos(), "E_SYNTAX", "Later belongs to package declarations, as in %s", laterForm)
	case "Trap", "Reject":
		b.plain(name, param)
		b.arity(e, name, 0)
		if name == "Trap" {
			b.leave(ir.Trap, nil)
		} else {
			b.rejects[b.cur] = true
			b.leave(ir.Finish, []*ir.Value{b.flag(false)})
		}
		return nil
	case "panic":
		b.plain(name, param)
		b.arity(e, name, 1)
		b.cur.Text, b.cur.Log = b.message(e.Args[0])
		b.leave(ir.Trap, nil)
		return nil
	case "delete":
		b.plain(name, param)
		b.remove(e)
		return nil
	case "min", "max":
		b.plain(name, param)
		return []*ir.Value{b.extreme(e, name)}
	case "Len", "len":
		b.plain(name, param)
		b.arity(e, name, 1)
		b.noMap(e.Args[0], "a program cannot count its entries: keep their number in a value of its own")
		v := b.expr(e.Args[0])
		if l := b.layout(v.Type); l != nil && l.list {
			return []*ir.Value{b.count(l, v)}
		}
		if !text(v.Type) {
			b.fail(e.Args[0].Pos(), "E_TYPE", "%s is not defined on %s", name, v.Type)
		}
		return []*ir.Value{b.one("len", ir.Uint, v)}
	case "RawBytes":
		b.plain(name, param)
		return []*ir.Value{b.rawBytes(e)}
	case "RawResult":
		b.fail(e.Pos(), "E_ABI", "RawResult is only the direct result of a raw method")
	case "ValidUTF8":
		b.plain(name, param)
		b.arity(e, name, 1)
		return []*ir.Value{b.validUTF8(b.want(e.Args[0], ir.Bytes))}
	case "Encode":
		b.plain(name, param)
		b.arity(e, name, 1)
		v := b.expr(e.Args[0])
		if b.layout(v.Type) == nil {
			b.fail(e.Args[0].Pos(), "E_TYPE", "%s has no wire encoding", v.Type)
		}
		return []*ir.Value{b.encode(v)}
	case "Decode":
		if param == nil {
			b.fail(e.Fun.Pos(), "E_TYPE", "Decode needs a type argument")
		}
		t := b.wireType(param)
		b.arity(e, name, 1)
		return []*ir.Value{b.accept(t, b.want(e.Args[0], ir.Bytes))}
	case "DecodeLog":
		if param == nil {
			b.fail(e.Fun.Pos(), "E_TYPE", "DecodeLog needs a type argument")
		}
		t := b.wireType(param)
		b.arity(e, name, 1)
		return []*ir.Value{b.accept(t, b.replied(b.want(e.Args[0], ir.Bytes), "the log is no result of a method"))}
	case "SizeOf":
		return []*ir.Value{b.lit(b.sizeOf(e))}
	case "Address", "FromHex", "FromBase32", "FromBase64":
		return []*ir.Value{b.lit(b.decoded(e, name, b.constantOf))}
	case "AsAddress":
		b.plain(name, param)
		b.arity(e, name, 1)
		c, ok := b.constantOf(e.Args[0])
		if !ok && b.spelled(e.Args[0]) { // a sum of texts
			c, ok = b.unit.joined(e.Args[0], -1)
		}
		if ok && c.Type == ir.Bytes && len(c.Data) != 32 {
			b.fail(e.Args[0].Pos(), "E_TYPE", "an address has 32 bytes, this has %d: write Address(text) for the text of an address", len(c.Data))
		}
		return []*ir.Value{b.address(b.want(e.Args[0], ir.Bytes))}
	case "AddWrap", "SubWrap", "MulWrap", "MulDiv":
		b.plain(name, param)
		return []*ir.Value{b.arithmetic(e, name)}
	case "BitLen", "GetBit", "SetBit":
		b.plain(name, param)
		return []*ir.Value{b.bits(e, name)}
	case "Big", "Legacy", "LegacyBytes", "Magnitude":
		b.plain(name, param)
		return []*ir.Value{b.enlarge(e, name)}
	case "LegacyAdd", "LegacySub", "LegacyMul", "LegacyDiv", "LegacyMod", "LegacyEq", "LegacyLT", "LegacyLE", "LegacySqrt":
		b.plain(name, param)
		return []*ir.Value{b.legacy(e, name)}
	case "Narrow":
		if param == nil {
			b.fail(e.Fun.Pos(), "E_TYPE", "Narrow needs a type argument")
		}
		t := b.typeOf(param)
		if _, ok := integer(t); !ok {
			b.fail(param.Pos(), "E_TYPE", "cannot narrow to %s", t)
		}
		b.arity(e, name, 1)
		return []*ir.Value{b.narrow(e.Args[0], b.expr(e.Args[0]), t)}
	case "Scaled", "FromScaled":
		return []*ir.Value{b.scaled(e, name, param)}
	case "Hash":
		b.plain(name, param)
		return []*ir.Value{b.hash(e)}
	case "VerifyRSA512", "VerifyRSA1024", "VerifyRSA2048", "VerifyRSA4096":
		b.plain(name, param)
		return []*ir.Value{b.rsa(e, name)}
	case "Block", "Holding", "AssetParam", "AppParam", "AccountParam", "VoterParam",
		"HoldingRaw", "AssetParamRaw", "AppParamRaw", "AccountParamRaw":
		b.plain(name, param)
		return b.ledger(e, name)
	case "Group":
		b.plain(name, param)
		b.arity(e, name, 1)
		return []*ir.Value{b.one(ir.OpView, ir.Group, b.want(e.Args[0], ir.Uint))}
	case "Account", "ApplicationID", "AssetID":
		b.plain(name, param)
		return []*ir.Value{b.resolved(e, name)}
	case "OtherGlobal", "OtherLocal", "OtherGlobalRaw", "OtherLocalRaw":
		return b.other(e, name, param)
	case "ScratchPut", "ScratchGet", "ScratchRaw", "GroupScratch", "GroupScratchRaw":
		return b.scratch(e, name, param)
	case "InnerBegin", "InnerNext", "InnerSet", "InnerAppend", "InnerFee", "InnerDefaultFee", "InnerSubmit", "InnerField", "InnerElement":
		b.plain(name, param)
		return b.inner(e, name)
	case "Contains", "HasPrefix", "HasSuffix", "Join":
		b.plain(name, param)
		return []*ir.Value{b.search(e, name)}
	case "AppParamSet":
		b.plain(name, param)
		b.arity(e, name, 2)
		field, t := b.fieldOf(e.Args[0], "app_params_set")
		return b.op("app_params_set", nil, []string{field}, b.want(e.Args[1], t))
	case "Emit":
		b.plain(name, param)
		b.emit(e)
		return nil
	case "append":
		b.plain(name, param)
		return []*ir.Value{b.grow(e)}
	case "Pop":
		b.plain(name, param)
		return b.shorten(e)
	case "EnsureBudget":
		b.plain(name, param)
		b.ensureBudget(e)
		return nil
	case "InterfaceID":
		b.plain(name, param)
		return []*ir.Value{b.lit(b.interfaceID(e))}
	case "Selector":
		b.plain(name, param)
		return []*ir.Value{b.lit(b.selector(e))}
	case "GPut", "LPut":
		b.plain(name, param)
		in, op := []ir.Type{ir.Bytes}, "app_global_put"
		if name == "LPut" {
			in, op = []ir.Type{ir.Address, ir.Bytes}, "app_local_put"
		}
		b.arity(e, name, len(in)+1)
		var args []*ir.Value
		for i, t := range in {
			args = append(args, b.want(e.Args[i], t))
		}
		v := b.expr(e.Args[len(in)])
		b.storable(e.Args[len(in)], v.Type)
		b.explicit(e, name)
		return b.op(op, nil, nil, append(args, v)...)
	case "GRaw", "LRaw", "GExists", "LExists":
		b.plain(name, param)
		local := name[0] == 'L'
		n := 1
		if local {
			n = 2
		}
		b.arity(e, name, n)
		cell, found := b.lookup(local, b.thisApp, func() *ir.Value { return b.want(e.Args[0], ir.Address) },
			func() *ir.Value { return b.want(e.Args[n-1], ir.Bytes) })
		if name[1:] == "Raw" {
			return []*ir.Value{cell, found}
		}
		return []*ir.Value{found}
	case "GLookup", "GMust", "GGetOr", "LLookup", "LMust", "LGetOr":
		if param == nil {
			b.fail(e.Fun.Pos(), "E_TYPE", "%s needs a type argument", name)
		}
		t := b.typeOf(param)
		b.storable(param, t)
		local, form := name[0] == 'L', name[1:]
		n := 1
		if local {
			n = 2
		}
		total := n
		if form == "GetOr" {
			total++
		}
		b.arity(e, name, total)
		var fallback func() *ir.Value
		if form == "GetOr" {
			fallback = func() *ir.Value { return b.want(e.Args[n], t) }
		}
		return b.typed(form, t, local, func() *ir.Value { return b.want(e.Args[0], ir.Address) },
			func() *ir.Value { return b.want(e.Args[n-1], ir.Bytes) }, fallback)
	}
	panic("no lowering for " + name) // TestEveryBuiltin calls them all
}

func (b *body) plain(name string, param ast.Expr) {
	if param != nil {
		b.fail(param.Pos(), "E_TYPE", "%s takes no type arguments", name)
	}
}

// explicit records the first low-level write of each scope for the schema.
func (b *body) explicit(e *ast.CallExpr, name string) {
	scope := "global"
	if name[0] == 'L' {
		scope = "local"
	}
	if at, seen := b.direct[scope]; !seen || e.Pos() < at {
		b.direct[scope] = e.Pos()
	}
}

// require asserts conjunctions operand by operand, which stops at the same
// first false operand as the combined condition.
func (b *body) require(e ast.Expr, message, log string) {
	switch x := e.(type) {
	case *ast.ParenExpr:
		b.require(x.X, message, log)
		return
	case *ast.BinaryExpr:
		if x.Op == token.LAND {
			b.require(x.X, message, log)
			b.require(x.Y, message, log)
			return
		}
	}
	b.assert(b.want(e, ir.Bool), message)
	b.cur.Code[len(b.cur.Code)-1].Log = log
}

func (b *body) address(v *ir.Value) *ir.Value {
	b.assert(b.one("==", ir.Bool, b.one("len", ir.Uint, v), b.num(32)), "")
	return b.one(ir.OpView, ir.Address, v)
}

// thisApp selects the current application, whatever its ID.
func (b *body) thisApp() *ir.Value { return b.num(0) }

// lookup reads one state entry as a cell and a flag.
func (b *body) lookup(local bool, app, account, key func() *ir.Value) (cell, found *ir.Value) {
	res := []ir.Type{ir.Cell, ir.Bool}
	if local {
		who := account()
		id := app()
		vs := b.op("app_local_get_ex", res, nil, who, id, key())
		return vs[0], vs[1]
	}
	id := app()
	vs := b.op("app_global_get_ex", res, nil, id, key())
	return vs[0], vs[1]
}

// checked accepts a present value of t. State holds primitives in their own
// form, with a kind and for an address a width to check. All else is encoded.
func (b *body) checked(cell *ir.Value, t ir.Type) *ir.Value {
	if cell.Type == ir.Cell && primitive(t) {
		return b.one(ir.OpCheck, t, cell)
	}
	if cell.Type == ir.Cell {
		cell = b.one(ir.OpCheck, ir.Bytes, cell)
	}
	return b.accept(t, cell)
}

func (b *body) typed(form string, t ir.Type, local bool, account, key, fallback func() *ir.Value) []*ir.Value {
	var other *ir.Value
	if form == "GetOr" {
		// Evaluate every operand before the state access.
		k, who := key, account
		if local {
			w := who()
			account = func() *ir.Value { return w }
		}
		v := k()
		key = func() *ir.Value { return v }
		other = fallback()
	}
	cell, found := b.lookup(local, b.thisApp, account, key)
	return b.present(form, t, cell, found, other)
}

// present turns a cell or the contents of a box, with its flag, into the
// results of one lookup form.
func (b *body) present(form string, t ir.Type, cell, found, other *ir.Value) []*ir.Value {
	if form == "Must" {
		b.assert(found, "")
		return []*ir.Value{b.checked(cell, t)}
	}
	if base(t) == ir.Uint && cell.Type == ir.Cell {
		// The AVM supplies integer zero for an absent key.
		v := b.one(ir.OpCheck, t, cell)
		if form == "Lookup" {
			return []*ir.Value{v, found}
		}
		return []*ir.Value{b.one("select", t, other, v, found)}
	}
	present, absent, end := &ir.Block{}, &ir.Block{}, &ir.Block{Params: []*ir.Value{b.value(t)}}
	b.branch(found, present, absent)
	b.start(present)
	v := b.checked(cell, t)
	if form == "GetOr" {
		b.leave(ir.Jump, []*ir.Value{v}, end)
		b.start(absent)
		b.leave(ir.Jump, []*ir.Value{other}, end)
		b.start(end)
		return end.Params
	}
	end.Params = append(end.Params, b.value(ir.Bool))
	b.leave(ir.Jump, []*ir.Value{v, b.flag(true)}, end)
	b.start(absent)
	b.leave(ir.Jump, []*ir.Value{b.zero(t), b.flag(false)}, end)
	b.start(end)
	return end.Params
}

// storage expands a descriptor method to its low-level operation. A box can
// belong to another application.
func (b *body) storage(e *ast.CallExpr, d *Slot, app ast.Expr, method *ast.Ident, param ast.Expr) []*ir.Value {
	b.plain(method.Name, param)
	local, box := d.Scope == "local", d.Scope == "box"
	n := map[string]int{"Must": 0, "Get": 0, "GetOr": 1, "Exists": 0, "Set": 1, resizing: 1, "Delete": 0, "Create": 0, "Part": 0}
	extra, ok := n[method.Name]
	if method.Name == other && app == nil {
		b.otherBox(e, d, method)
		b.fail(e.Pos(), "E_TYPE", "Other needs a method behind it")
	}
	if f := e.Fun.(*ast.SelectorExpr); !ok && b.methodOf(d.Type, method.Name) != nil {
		if p := b.placeOf(f.X); p != nil && !p.part {
			return b.invoke(e, f, param) // on the value in it
		}
	}
	added := method.Name == "Create" || method.Name == "Part"
	if !ok || added && !box {
		b.fail(method.Pos(), "E_TYPE", "%s has no method %s%s", d.Name, method.Name, b.lacksMethod(d, method.Name))
	}
	first := 0
	if local {
		first++
	}
	if d.KeyType != "" {
		first++
	}
	b.arity(e, d.Name+"."+method.Name, first+extra)
	if box || d.KeyType != "" {
		l := b.layout(d.Type)
		switch whole := method.Name != "Exists" && method.Name != "Delete"; {
		case method.Name == "Part":
			b.fail(e.Pos(), "E_TYPE", "Part needs a field or an index behind it")
		case method.Name == "Create" && l.dynamic:
			b.fail(method.Pos(), "E_TYPE", "%s has no fixed size, store a first value with Set", d.Type)
		case whole && !added && l.size > maxValue:
			b.fail(method.Pos(), "E_TYPE", "%s is longer than an AVM value, use Create and Part", d.Type)
		}
		return b.keyed(e, d, app, method.Name)
	}
	who := func() *ir.Value { return b.want(e.Args[0], ir.Address) }
	key := func() *ir.Value { return b.raw(d.Key) }
	last := func() *ir.Value { return b.want(e.Args[first], d.Type) }
	switch method.Name {
	case "Must":
		return b.typed("Must", d.Type, local, who, key, nil)
	case "Get":
		return b.typed("Lookup", d.Type, local, who, key, nil)
	case "GetOr":
		return b.typed("GetOr", d.Type, local, who, key, last)
	case "Exists":
		_, found := b.lookup(local, b.thisApp, who, key)
		return []*ir.Value{found}
	}
	var args []*ir.Value
	if local {
		args = append(args, who())
	}
	args = append(args, key())
	op := "app_" + d.Scope + "_del"
	if method.Name == "Set" {
		args = append(args, last())
		op = "app_" + d.Scope + "_put"
	}
	return b.op(op, nil, nil, args...)
}
