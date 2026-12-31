package front

import (
	"cmp"
	"encoding/hex"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/ir"
)

// Template is a constant whose value came from the build command.
type Template struct {
	Name  string
	Type  ir.Type
	Value string // decimal, with a point if fixed, true, false, 0x and hex digits or an address
}

var templateName = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)

// templateOf returns the call Template[T]("NAME") that a constant consists of
// and T, which is nil if the call names no type. The call is nil for others.
func templateOf(e ast.Expr) (*ast.CallExpr, ast.Expr) {
	call, ok := e.(*ast.CallExpr)
	if !ok {
		return nil, nil
	}
	if name, _, _ := builtinName(call.Fun); name != "Template" {
		return nil, nil
	}
	if x, ok := call.Fun.(*ast.IndexExpr); ok {
		return call, x.Index
	}
	return call, nil
}

// templateForm refuses a template whose type does not stand at the call, and
// only there. The message has the line to write.
func (u *unit) templateForm(c *constant) {
	call, t := templateOf(c.value)
	if t != nil && !c.twice && c.name.Name != "_" {
		return
	}
	of, name := "uint64", `"MIN_FEE"`
	if x := cmp.Or(c.typ, t); x != nil {
		of = types.ExprString(x)
	}
	if len(call.Args) == 1 {
		name = types.ExprString(call.Args[0])
	}
	form := "Template[" + of + "](" + name + ")"
	if c.name.Name == "_" {
		form = "fee = " + form
	} else {
		form = c.name.Name + " = " + form
	}
	switch {
	case t == nil:
		u.fail(call.Pos(), "E_SYNTAX", "a template names its type at the call: write %s, or run tealgo fix", form)
	case c.twice:
		u.fail(call.Pos(), "E_SYNTAX", "the type of a template stands only at the call: write %s", form)
	}
	u.fail(call.Pos(), "E_SYNTAX", "a template needs a constant with a name, as in %s", form)
}

// template returns the name in a constant's Template[T]("NAME") and records its
// use. It returns "" for any other constant.
func (u *unit) template(s *ast.ValueSpec) string {
	call, _ := templateOf(s.Values[0])
	if call == nil {
		return ""
	}
	name := ""
	if len(call.Args) == 1 {
		if lit, ok := call.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
			name, _ = strconv.Unquote(lit.Value)
		}
	}
	if !templateName.MatchString(name) {
		u.fail(call.Pos(), "E_SYNTAX", "Template takes one name such as \"MIN_FEE\"")
	}
	if other := u.templates[name]; other != "" {
		u.fail(call.Pos(), "E_NAME", "template %s is already used by %s", name, other)
	}
	u.templates[name] = u.sym(s.Names[0])
	return name
}

// given returns the literal supplied for a template. It takes the place of the
// call, so all later checks see an ordinary constant. Messages never show a
// value.
func (u *unit) given(name string, t ir.Type, at token.Pos) ast.Expr {
	bits, decimals := base(t).Number()
	numeric := token.INT
	if decimals > 0 {
		numeric = token.FLOAT
	}
	if bits == 0 && !flags(t) && base(t) != ir.Bytes && base(t) != ir.Address {
		u.fail(at, "E_TYPE", "a template cannot have type %s", t)
	}
	text, ok := u.values[name]
	if !ok {
		u.wrong(name, at, "E_NAME", "template %s needs a value, as in -D %s=...", name, name)
	}
	if base(t) == ir.Address {
		if _, ok := addressOf(text); !ok {
			u.wrong(name, at, "E_TYPE", "the value of template %s is no %s: that is %s. After -D it has no quotes, in Program it is Address(\"…\")", name, t, addressForm)
		}
		// Only the name with the space means the built-in in every source.
		return &ast.CallExpr{Fun: &ast.SelectorExpr{X: &ast.Ident{NamePos: at, Name: "avm"}, Sel: &ast.Ident{NamePos: at, Name: "Address"}}, Lparen: at,
			Args: []ast.Expr{&ast.BasicLit{ValuePos: at, Kind: token.STRING, Value: strconv.Quote(text)}}, Rparen: at}
	}
	if digits, ok := strings.CutPrefix(text, "0x"); ok && base(t) == ir.Bytes {
		if data, err := hex.DecodeString(digits); err == nil {
			text = strconv.Quote(string(data))
		}
	}
	// The whole text must be one literal, without signs, spaces or comments.
	x, err := parser.ParseExpr(text)
	if err != nil {
		x = nil // the parser returns what it could repair
	}
	switch x := x.(type) {
	case *ast.BasicLit:
		if x.Value == text && (bits > 0 && x.Kind == numeric || base(t) == ir.Bytes && x.Kind == token.STRING) {
			x.ValuePos = at
			u.exprSyntax(x)
			return x
		}
	case *ast.Ident:
		if flags(t) && (text == "true" || text == "false") {
			return x
		}
	}
	u.wrong(name, at, "E_TYPE", "the value of template %s is not a %s literal", name, t)
	return nil
}

// wrong reports what a build that embeds this one reports at the value.
func (u *unit) wrong(name string, at token.Pos, id, format string, args ...any) {
	u.report(at, id, format, args...)
	u.errs[len(u.errs)-1].Template = name
	panic(bail{})
}

// unknown reports the values that no template asks for.
func (u *unit) unknown() {
	for _, name := range slices.Sorted(maps.Keys(u.values)) {
		if u.templates[name] == "" {
			u.guard(func() { u.wrong(name, u.start(), "E_NAME", "no template is named %q", name) })
		}
	}
}

// used lists the templates by name with their values in a canonical form.
func (u *unit) used() []Template {
	var list []Template
	for _, name := range slices.Sorted(maps.Keys(u.templates)) {
		if u.laters[u.templates[name]] != nil {
			continue
		}
		c := u.consts[u.templates[name]]
		list = append(list, Template{name, u.plainType(c.Type), canonicalText(c)})
	}
	return list
}

// canonicalText writes a constant in the one form that manifests show.
func canonicalText(c ir.Const) string {
	bits, decimals := base(c.Type).Number()
	switch {
	case flags(c.Type):
		return strconv.FormatBool(c.Word == 1)
	case base(c.Type) == ir.Bytes:
		return "0x" + hex.EncodeToString([]byte(c.Data))
	case base(c.Type) == ir.Address:
		return addressText([]byte(c.Data))
	}
	value := strconv.FormatUint(c.Word, 10)
	if bits > 64 {
		value = new(big.Int).SetBytes([]byte(c.Data)).String()
	}
	if decimals > 0 {
		value = strings.Repeat("0", max(0, int(decimals)+1-len(value))) + value
		point := len(value) - int(decimals)
		value = value[:point] + "." + value[point:]
	}
	return value
}
