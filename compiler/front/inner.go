package front

import (
	"go/ast"
	"maps"
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

const maxGroup = 16

// inner lowers one step of the builder or one read of its results. The order
// of the steps is checked later on all paths, see builders.
func (b *body) inner(e *ast.CallExpr, name string) []*ir.Value {
	b.arity(e, name, map[string]int{"InnerBegin": 1, "InnerNext": 1, "InnerSet": 2, "InnerAppend": 2, "InnerFee": 1,
		"InnerField": 2, "InnerElement": 3}[name])
	switch name {
	case "InnerBegin", "InnerNext":
		id, ok := e.Args[0].(*ast.Ident)
		if !ok || kinds[id.Name] == 0 {
			b.fail(e.Args[0].Pos(), "E_TYPE", "want pay, axfer, appl, acfg, afrz or keyreg")
		}
		b.member(name == "InnerBegin", id.Name)
	case "InnerSet", "InnerAppend":
		b.assignInner(b.settable(e.Args[0], name == "InnerAppend"), e.Args[1])
	case "InnerFee":
		b.assignInner("Fee", e.Args[0])
	case "InnerDefaultFee":
		b.op(ir.OpDefaultFee, nil, nil)
	case "InnerSubmit":
		b.op("itxn_submit", nil, nil)
	default:
		return b.innerResult(e, name == "InnerElement")
	}
	return nil
}

func (b *body) member(first bool, kind string) {
	op := "itxn_next"
	if first {
		op = "itxn_begin"
	}
	b.op(op, nil, nil)
	b.op("itxn_field", nil, []string{"TypeEnum"}, b.num(kinds[kind]))
}

// settable reads the token of a field that InnerSet or InnerAppend accepts.
func (b *body) settable(e ast.Expr, array bool) string {
	id, ok := e.(*ast.Ident)
	if !ok {
		b.fail(e.Pos(), "E_TYPE", "expected a field name")
	}
	switch isArray := avm.Ops["gitxna"].Types[id.Name] != ""; {
	case id.Name == "Fee":
		b.fail(e.Pos(), "E_TYPE", "InnerFee or InnerDefaultFee chooses the fee")
	case id.Name == "Type" || id.Name == "TypeEnum":
		b.fail(e.Pos(), "E_TYPE", "InnerBegin or InnerNext chooses the type")
	case avm.Ops["itxn_field"].Types[id.Name] == "":
		b.fail(e.Pos(), "E_TYPE", "%s is not a field that can be set", id.Name)
	case isArray && !array:
		b.fail(e.Pos(), "E_TYPE", "%s is an array, use InnerAppend", id.Name)
	case !isArray && array:
		b.fail(e.Pos(), "E_TYPE", "%s is not an array, use InnerSet", id.Name)
	}
	return id.Name
}

func (b *body) assignInner(field string, e ast.Expr) {
	kind := avm.Ops["itxn_field"].Types[field]
	if want := map[string]int{"[32]byte": 32, "[64]byte": 64}[kind]; want != 0 {
		if c, ok := b.constantOf(e); ok && c.Type == ir.Bytes && len(c.Data) != want {
			b.fail(e.Pos(), "E_TYPE", "%s holds %d bytes, got %d", field, want, len(c.Data))
		}
	}
	b.op("itxn_field", nil, []string{field}, b.want(e, fieldType(kind)))
}

// existing sets the asset or application that a literal names. For the ID zero
// the ledger would create one.
func (b *body) existing(field, name, kind string, e ast.Expr) {
	zero := name + " is zero, which would create an " + kind
	c, constant := b.constantOf(e)
	if constant && c == (ir.Const{Type: ir.Uint}) || b.zeroOf(e) {
		b.fail(e.Pos(), "E_INNER", "%s. Leave the field out to create one", zero)
	}
	if constant || b.whole(e, -1) {
		b.assignInner(field, e)
		return
	}
	v := b.want(e, ir.Uint)
	b.assert(b.one("!=", ir.Bool, v, b.num(0)), zero)
	b.op("itxn_field", nil, []string{field}, v)
}

// innerResult reads a member of the last submitted group.
func (b *body) innerResult(e *ast.CallExpr, element bool) []*ir.Value {
	at, ok := b.constantOf(e.Args[0])
	if !ok || at.Type != ir.Uint {
		b.fail(e.Args[0].Pos(), "E_TYPE", "a member index is a uint64 constant")
	}
	if at.Word >= maxGroup {
		b.fail(e.Args[0].Pos(), "E_INNER", "a group has at most %d members", maxGroup)
	}
	if !element {
		field, t := b.shaped(e.Args[1], "gitxn", "gitxna", "needs an index")
		return b.op("gitxn", []ir.Type{t}, []string{at.String(), field})
	}
	field, t := b.shaped(e.Args[1], "gitxna", "gitxn", "takes no index")
	if i, ok := b.constantOf(e.Args[2]); ok && i.Type == ir.Uint && i.Word < 256 {
		return b.op("gitxna", []ir.Type{t}, []string{at.String(), field, i.String()})
	}
	return b.op("gitxnas", []ir.Type{t}, []string{at.String(), field}, b.want(e.Args[2], ir.Uint))
}

// innerLiteral maps the names in a literal to transaction fields.
type innerLiteral struct {
	kind   string
	need   []string
	fields map[string]string
}

var innerLiterals = map[string]innerLiteral{
	"Payment": {"pay", []string{"Receiver", "Amount"}, map[string]string{"Receiver": "Receiver", "Amount": "Amount",
		"CloseRemainderTo": "CloseRemainderTo"}},
	"AssetTransfer": {"axfer", []string{"Asset", "Receiver", "Amount"}, map[string]string{"Asset": "XferAsset",
		"Receiver": "AssetReceiver", "Amount": "AssetAmount", "AssetSender": "AssetSender", "AssetCloseTo": "AssetCloseTo"}},
	"ApplicationCall": func() innerLiteral {
		l := innerLiteral{kind: "appl", fields: maps.Clone(remoteFields.fields)}
		l.fields["ApplicationArgs"] = "ApplicationArgs"
		return l
	}(),
	"KeyRegistration": {"keyreg", nil, map[string]string{"VotePK": "VotePK", "SelectionPK": "SelectionPK", "StateProofPK": "StateProofPK",
		"VoteFirst": "VoteFirst", "VoteLast": "VoteLast", "VoteKeyDilution": "VoteKeyDilution", "Nonparticipation": "Nonparticipation"}},
	"AssetConfig": {"acfg", nil, map[string]string{"Asset": "ConfigAsset", "Total": "ConfigAssetTotal", "Decimals": "ConfigAssetDecimals",
		"DefaultFrozen": "ConfigAssetDefaultFrozen", "UnitName": "ConfigAssetUnitName", "Name": "ConfigAssetName", "URL": "ConfigAssetURL",
		"MetadataHash": "ConfigAssetMetadataHash", "Manager": "ConfigAssetManager", "Reserve": "ConfigAssetReserve",
		"Freeze": "ConfigAssetFreeze", "Clawback": "ConfigAssetClawback"}},
}

const literalNames = "itxn.Payment, itxn.AssetTransfer, itxn.ApplicationCall, itxn.KeyRegistration or itxn.AssetConfig"

func itxnMember(e ast.Expr) string {
	if s, ok := e.(*ast.SelectorExpr); ok {
		if id, ok := s.X.(*ast.Ident); ok && id.Name == "itxn" {
			return s.Sel.Name
		}
	}
	return ""
}

// submission expands itxn.Submit into the steps of the builder.
func (b *body) submission(e *ast.CallExpr) {
	if n := len(e.Args); n < 1 || n > maxGroup {
		b.fail(e.Pos(), "E_INNER", "a group has 1 to %d members, got %d", maxGroup, n)
	}
	for i, a := range e.Args {
		lit, _ := a.(*ast.CompositeLit)
		if lit == nil || innerLiterals[itxnMember(lit.Type)].kind == "" {
			b.fail(a.Pos(), "E_TYPE", "want an %s literal", literalNames)
		}
		b.memberLiteral(lit, i == 0)
	}
	b.op("itxn_submit", nil, nil)
}

// memberLiteral expands a literal of itxn and checks which fields stand together.
func (b *body) memberLiteral(lit *ast.CompositeLit, first bool) {
	member := itxnMember(lit.Type)
	name, spec := "itxn."+member, innerLiterals[member]
	set := b.describe(lit, name, spec, first)
	switch spec.kind {
	case "appl":
		b.targeted(lit, name, set)
		b.creates(lit, "", lit.Pos())
	case "keyreg":
		// Without keys the account goes offline.
		if keys := []string{"VotePK", "SelectionPK", "StateProofPK", "VoteFirst", "VoteLast", "VoteKeyDilution"}; hasAny(set, keys) {
			b.complete(lit, set, keys, name+" with keys needs %s")
		}
	case "acfg":
		b.configures(lit, name, set)
	}
}

// configures tells the uses of an asset configuration apart. One of an existing
// asset sets all four addresses, or none to destroy it.
func (b *body) configures(lit *ast.CompositeLit, name string, set map[string]int) {
	fields, addresses := fieldsOf(lit), []string{"Manager", "Reserve", "Freeze", "Clawback"}
	if fields["Asset"] == nil {
		b.complete(lit, set, []string{"Total"}, name+" needs %s, or the Asset that it changes")
		return
	}
	for _, field := range []string{"Total", "Decimals", "DefaultFrozen", "UnitName", "Name", "URL", "MetadataHash"} {
		if kv := fields[field]; kv != nil {
			b.fail(kv.Pos(), "E_INNER", "%s is fixed when the asset is created, so it cannot stand next to Asset", field)
		}
	}
	if hasAny(set, addresses) {
		b.complete(lit, set, addresses, name+" needs %s too, because the ledger removes an address that is left out for good. Zero() removes it on purpose")
	}
}

func hasAny(set map[string]int, names []string) bool {
	return slices.ContainsFunc(names, func(name string) bool { _, ok := set[name]; return ok })
}

// complete requires all of these fields.
func (b *body) complete(lit *ast.CompositeLit, set map[string]int, names []string, format string) {
	var missing []string
	for _, want := range names {
		if _, ok := set[want]; !ok {
			missing = append(missing, want)
		}
	}
	if len(missing) > 0 {
		b.fail(lit.Pos(), "E_INNER", format, strings.Join(missing, " and "))
	}
}

// targeted requires that a call names its application or creates one. The ledger
// takes programs for an application that exists only from an update.
func (b *body) targeted(lit *ast.CompositeLit, name string, set map[string]int) {
	if programs := programsOf(lit); len(programs) > 0 && fieldsOf(lit)["ApplicationID"] != nil {
		action, known := b.actionOf(lit)
		if !known && b.whole(fieldsOf(lit)["OnCompletion"].Value, -1) {
			n, _ := b.compute(fieldsOf(lit)["OnCompletion"].Value, -1)
			action, known = ir.Const{Word: n.Uint64()}, true
		}
		if known && action.Word != 4 {
			b.fail(programs[0].Pos(), "E_INNER", "%s for an existing application is an update, which needs OnCompletion: 4", programs[0].Key.(*ast.Ident).Name)
		}
	}
	for _, field := range []string{"ApplicationID", "Program", "ApprovalProgram", "ApprovalProgramPages"} {
		if _, ok := set[field]; ok {
			return
		}
	}
	b.fail(lit.Pos(), "E_INNER", "%s needs an ApplicationID, or a Program or ApprovalProgram to create the application", name)
}

// describe expands the literal of one member of a group. It returns the names
// that the literal sets, with the number of entries for an array.
func (b *body) describe(lit *ast.CompositeLit, name string, spec innerLiteral, first bool) map[string]int {
	seen := map[string]int{}
	done := func() {} // the first step belongs to the whole statement
	if !first {
		done = b.here(lit)
	}
	b.member(first, spec.kind)
	done()
	for _, x := range lit.Elts {
		kv, ok := x.(*ast.KeyValueExpr)
		if !ok {
			b.fail(x.Pos(), "E_TYPE", "%s names every field", name)
		}
		id, _ := kv.Key.(*ast.Ident)
		field := ""
		if id != nil {
			field = spec.fields[id.Name]
		}
		if id != nil && slices.Contains([]string{"Fee", "Sender", "Note", "RekeyTo"}, id.Name) {
			field = id.Name
		}
		if field == "" {
			b.fail(kv.Pos(), "E_TYPE", "%s has no such field", name)
		}
		if _, twice := seen[id.Name]; twice {
			b.fail(kv.Pos(), "E_INNER", "%s is set twice", id.Name)
		}
		seen[id.Name] = 1
		done := b.here(kv)
		if c, ok := kv.Value.(*ast.CallExpr); ok && field == "Fee" && itxnMember(c.Fun) == "DefaultFee" {
			b.arity(c, "itxn.DefaultFee", 0)
			b.op(ir.OpDefaultFee, nil, nil)
		} else if field == "Program" {
			b.install(lit, kv.Value)
		} else if avm.Ops["gitxna"].Types[field] != "" {
			seen[id.Name] = b.each(field, kv.Value)
		} else if field == "ConfigAsset" {
			b.existing(field, "Asset", "asset", kv.Value)
		} else if field == "ApplicationID" && len(programsOf(lit)) > 0 { // the ledger refuses zero without programs
			b.existing(field, field, "application", kv.Value)
		} else {
			b.assignInner(field, kv.Value)
		}
		done()
	}
	b.complete(lit, seen, spec.need, name+" needs %s")
	if _, ok := seen["Fee"]; !ok {
		b.fail(lit.Pos(), "E_INNER", "ambiguous fee: set Fee to an amount or to itxn.DefaultFee()")
	}
	return seen
}
