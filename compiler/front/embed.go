package front

import (
	"errors"
	"go/ast"
	"go/token"
	"slices"
	"strconv"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// Child is the finished build of a file that this one names with Program.
type Child struct {
	File     string // path below the root of the module
	App      *App
	Programs [][]byte // approval and clear, or the one program of a signature
	Address  [32]byte // of a signature program
}

// Builder builds such a file with the options of the build that needs it. Its
// error is ErrCycle or of type Errors.
type Builder func(file string, text []byte, values map[string]string) (*Child, error)

// ErrCycle is the error of a Builder for a file that it is building already.
var ErrCycle = errors.New("the file needs itself")

// embeds reports whether a declaration names another program.
func (u *unit) embeds(call *ast.CallExpr) bool {
	id, ok := call.Fun.(*ast.Ident)
	return ok && id.Name == "Program" && !u.taken[u.sym(id)]
}

// embed builds the file of var name = Program(path, Template(NAME, value)...).
func (u *unit) embed(name *ast.Ident, call *ast.CallExpr) {
	path, ok := u.text(call.Args, 0)
	if !ok {
		u.fail(call.Pos(), "E_SYNTAX", "Program takes the path of a file as a string literal, then its template values")
	}
	at := call.Args[0].Pos()
	if u.home(call.Pos()).Copy != nil {
		u.fail(at, "E_INPUT", "a package of another repository cannot embed a program, because %s would be a file of this one", path)
	}
	values, places := map[string]string{}, map[string]token.Pos{}
	for _, arg := range call.Args[1:] {
		t, _ := arg.(*ast.CallExpr)
		if t != nil {
			if name, _ := bareName(t.Fun); name != "Template" || len(t.Args) != 2 {
				t = nil
			}
		}
		if t == nil {
			u.fail(arg.Pos(), "E_SYNTAX", "want a template value such as Template(\"FEE\", 1000)")
		}
		key, ok := u.text(t.Args, 0)
		if !ok || !templateName.MatchString(key) {
			u.fail(t.Pos(), "E_SYNTAX", "Template takes one name such as \"MIN_FEE\" and its value")
		}
		if places[key].IsValid() {
			u.fail(t.Pos(), "E_NAME", "template %s is given twice", key)
		}
		values[key], places[key] = u.supplied(t.Args[1]), t.Args[1].Pos()
	}
	text, err := u.module.Program(path)
	if err != nil {
		u.fail(at, "E_INPUT", "cannot embed %s: %s", path, err)
	}
	child, err := u.build(path, text, values)
	var list Errors
	switch {
	case errors.Is(err, ErrCycle):
		u.fail(at, "E_CYCLE", "program %s contains itself", path)
	case errors.As(err, &list):
		for _, d := range list {
			switch place := places[d.Template]; {
			case d.Template == "":
				if d.File == u.sources[0].Name {
					d.File = "./" + d.File // another file than this contract
				}
				u.errs = append(u.errs, d)
			case place.IsValid():
				u.report(place, d.ID, "%s: %s", path, d.Reason)
			default:
				u.report(call.Pos(), d.ID, "%s needs a value for its template, as in Template(%q, ...)", path, d.Template)
			}
		}
		panic(bail{})
	}
	if child.App.Unfilled() {
		u.fail(at, "E_TYPE", "%s gets values after its build, so nobody knows its program and its address here", path)
	}
	u.embedded[u.sym(name)] = child
	if !slices.Contains(u.children, child) {
		u.children = append(u.children, child)
	}
	delete(u.broken, u.sym(name))
}

// text reads the string literal at place i of the arguments.
func (u *unit) text(args []ast.Expr, i int) (string, bool) {
	if i >= len(args) {
		return "", false
	}
	lit, ok := args[i].(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(lit.Value)
	return s, err == nil
}

// supplied returns a constant value in the form that a build command takes.
func (u *unit) supplied(e ast.Expr) string {
	if lit, ok := e.(*ast.BasicLit); ok && lit.Kind != token.STRING {
		return ordinal(lit).Value // the template decides how many bits it can have
	}
	c, ok := u.literal(e)
	if textForms[u.calls(e)].name != "" { // such as Address
		c, ok = u.known(e)
	}
	if id, name := e.(*ast.Ident); !ok && name {
		if c, ok = u.consts[u.sym(id)]; !ok {
			u.missing(id)
		}
	}
	if !ok {
		u.fail(e.Pos(), "E_TYPE", "the value of a template is a literal or a constant")
	}
	if text(c.Type) {
		return strconv.Quote(c.Data) // 0x and hex digits could be a number as well
	}
	return canonicalText(c)
}

// childOf returns the program that a name stands for, or nil.
func (b *body) childOf(e ast.Expr) *Child {
	id, ok := e.(*ast.Ident)
	if !ok {
		return nil
	}
	if _, local := b.find(id.Name); local {
		return nil
	}
	return b.unit.embedded[b.sym(id)]
}

// childValue lowers name.Approval(), name.Clear() or name.Address().
func (b *body) childValue(e *ast.CallExpr, child *Child, method *ast.Ident) []*ir.Value {
	at := slices.Index([]string{"Approval", "Clear", "Address"}, method.Name)
	signs := child.App.Signature != nil
	if at < 0 || signs != (at == 2) {
		b.fail(method.Pos(), "E_TYPE", "%s has no method %s, only %s", child.File, method.Name,
			map[bool]string{false: "Approval and Clear", true: "Address"}[signs])
	}
	b.arity(e, method.Name, 0)
	if signs {
		return []*ir.Value{b.lit(ir.Const{Type: ir.Address, Data: string(child.Address[:])})}
	}
	code := child.Programs[at]
	if len(code) > avm.MaxValue {
		b.fail(method.Pos(), "E_TYPE", "this program has %d bytes, more than an AVM value. The field Program of a call can take it", len(code))
	}
	return []*ir.Value{b.raw(string(code))}
}

// fieldsOf finds the value of each field that a literal names.
func fieldsOf(lit *ast.CompositeLit) map[string]*ast.KeyValueExpr {
	all := map[string]*ast.KeyValueExpr{}
	for _, x := range lit.Elts {
		if kv, ok := x.(*ast.KeyValueExpr); ok {
			if id, ok := kv.Key.(*ast.Ident); ok {
				all[id.Name] = kv
			}
		}
	}
	return all
}

// programsOf returns the fields of a literal that hold programs.
func programsOf(lit *ast.CompositeLit) []*ast.KeyValueExpr {
	var all []*ast.KeyValueExpr
	fields := fieldsOf(lit)
	for _, name := range []string{"Program", "ApprovalProgram", "ClearStateProgram", "ApprovalProgramPages", "ClearStateProgramPages"} {
		if kv := fields[name]; kv != nil {
			all = append(all, kv)
		}
	}
	return all
}

// actionOf returns the action of a call if it is a constant. It is NoOp unless given.
func (b *body) actionOf(lit *ast.CompositeLit) (ir.Const, bool) {
	kv := fieldsOf(lit)["OnCompletion"]
	if kv == nil {
		return ir.Const{}, true
	}
	return b.constantOf(kv.Value)
}

// install expands the field Program of a call into the fields that hold the
// programs and, for a creation, the sizes that they were built for.
func (b *body) install(lit *ast.CompositeLit, value ast.Expr) {
	child := b.childOf(value)
	if child == nil {
		if id, ok := value.(*ast.Ident); ok {
			if _, local := b.find(id.Name); !local {
				b.missing(id)
			}
		}
		b.fail(value.Pos(), "E_TYPE", "want a name declared with Program")
	}
	app := child.App
	if app.Signature != nil {
		b.fail(value.Pos(), "E_TYPE", "%s is a signature program, not a contract", child.File)
	}
	fields := fieldsOf(lit)
	sizes := []struct {
		field string
		n     int
	}{{"ExtraProgramPages", app.Extra}, {"GlobalNumUint", app.Global.Reserved[0]}, {"GlobalNumByteSlice", app.Global.Reserved[1]},
		{"LocalNumUint", app.Local.Reserved[0]}, {"LocalNumByteSlice", app.Local.Reserved[1]}}
	taken := []string{"ApprovalProgram", "ClearStateProgram", "ApprovalProgramPages", "ClearStateProgramPages"}
	if fields["ApplicationID"] != nil {
		sizes = nil // an update keeps them
		if action, known := b.actionOf(lit); !known || action.Word != 4 {
			b.fail(value.Pos(), "E_INNER", "a Program for an existing application is an update, which needs OnCompletion: 4")
		}
	}
	for _, s := range sizes {
		taken = append(taken, s.field)
	}
	for _, name := range taken {
		if kv := fields[name]; kv != nil {
			b.fail(kv.Pos(), "E_INNER", "Program sets %s already", name)
		}
	}
	for i, code := range child.Programs {
		for page := range slices.Chunk(code, avm.MaxValue) {
			b.op("itxn_field", nil, []string{taken[2+i]}, b.raw(string(page)))
		}
	}
	for _, s := range sizes {
		if s.n > 0 { // zero is what the ledger assumes
			b.op("itxn_field", nil, []string{s.field}, b.num(uint64(s.n)))
		}
	}
}

// creates checks that the contract that a literal creates has the route. The
// signature is empty for a literal of itxn, whose first argument, if it has any,
// selects the method.
func (b *body) creates(lit *ast.CompositeLit, signature string, at token.Pos) {
	fields := fieldsOf(lit)
	if fields["Program"] == nil || fields["ApplicationID"] != nil {
		return // an update runs the old program, which is not known here
	}
	child := b.childOf(fields["Program"].Value)
	if child.App.Manual {
		return
	}
	action, known := b.actionOf(lit)
	if !known {
		b.fail(fields["OnCompletion"].Value.Pos(), "E_ABI", "the action of a creation with Program must be a constant, or nobody checks that %s accepts it", child.File)
	}
	if signature == "" {
		signature = b.selected(fields["ApplicationArgs"], child)
	}
	for _, r := range child.App.Routes {
		for _, x := range r.Bindings {
			if r.Signature == signature && x.Create && uint64(x.Action) == action.Word {
				return
			}
		}
	}
	what := "bare creation"
	if signature != "" {
		what = "creation by " + signature
	}
	name := action.String()
	if action.Word < uint64(len(actions)) {
		name = actions[action.Word]
	}
	b.fail(at, "E_ABI", "%s has no %s with action %s", child.File, what, name)
}

// selected returns the signature of the method of a contract that the arguments
// of a creation select. It is empty without arguments.
func (b *body) selected(args *ast.KeyValueExpr, child *Child) string {
	if args == nil {
		return ""
	}
	lit := args.Value.(*ast.CompositeLit) // each has checked it
	if len(lit.Elts) == 0 {
		return ""
	}
	first := lit.Elts[0]
	c, known := b.constantOf(first)
	if !known {
		b.fail(first.Pos(), "E_ABI", "the first argument of a creation with Program must be a constant, such as Selector(...), or nobody checks that %s accepts it", child.File)
	}
	for _, r := range child.App.Routes {
		if r.Signature != "" && r.Selector == c.Data {
			return r.Signature
		}
	}
	b.fail(first.Pos(), "E_ABI", "%s has no method with this selector", child.File)
	return ""
}
