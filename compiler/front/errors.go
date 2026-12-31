package front

import (
	"cmp"
	"go/ast"
	"slices"
	"strings"
)

// Failure is one declared error: a name for the text of a failure. It exists
// only in the source, the source map and the manifest.
type Failure struct {
	Name, Message string
	Package       string // import path, empty for the contract
	Log           string // what the failure logs, by ARC-65, or empty
}

// Every logged error starts with this. ARC-65 reserves another one for ARCs.
const errorPrefix = "ERR:"

// mostLogged is what one call can log.
const mostLogged = 1024

const noValue = "is an error and no value: a failure undoes the whole transaction group, so no error can be returned or compared. Use it in Assert or panic"

// errorsHere reports whether e is the built-in name errors. A declaration of
// the source or an import with that name hides it.
func (u *unit) errorsHere(e ast.Expr) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == "errors" && !u.taken[u.sym(id)]
}

// namesError recognizes errors.New("text"), errors.Logged("Code", "text") and
// their misspellings.
func (u *unit) namesError(e ast.Expr) bool {
	call, ok := e.(*ast.CallExpr)
	if !ok {
		return false
	}
	f, ok := call.Fun.(*ast.SelectorExpr)
	return ok && u.errorsHere(f.X)
}

// failure declares an error.
func (u *unit) failure(id *ast.Ident, call *ast.CallExpr) {
	b := &body{unit: u}
	out := &Failure{Name: id.Name, Package: u.home(id.Pos()).Package}
	switch f := call.Fun.(*ast.SelectorExpr); f.Sel.Name {
	case "New":
		if len(call.Args) != 1 {
			u.fail(call.Pos(), "E_TYPE", "errors.New takes one message, got %d arguments", len(call.Args))
		}
		out.Message = b.text(call.Args[0])
	case "Logged":
		if len(call.Args) != 2 {
			u.fail(call.Pos(), "E_TYPE", "errors.Logged takes a code and a message, got %d arguments", len(call.Args))
		}
		out.Log, out.Message = u.logged(call.Args[0], b.text(call.Args[0])), b.text(call.Args[1])
		for _, other := range u.declaredErrors() {
			if codeOf(other.Log) == codeOf(out.Log) && (other.Log != out.Log || other.Message != out.Message) {
				u.fail(call.Args[0].Pos(), "E_NAME", "%s has the code %s with another text. A client could not tell them apart", other.Name, codeOf(out.Log))
			}
		}
	default:
		u.fail(f.Sel.Pos(), "E_NAME", "errors has no %s, only New and Logged", f.Sel.Name)
	}
	u.failed[u.sym(id)] = out
	delete(u.broken, u.sym(id))
}

// logged checks a code, or code:message, and returns what goes on the chain.
func (u *unit) logged(at ast.Expr, text string) string {
	code, message, more := strings.Cut(text, ":")
	switch {
	case code == "":
		u.fail(at.Pos(), "E_TYPE", "a logged error needs a code, as in errors.Logged(\"Paused\", \"the app is paused\")")
	case strings.Trim(code, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_") != "":
		u.fail(at.Pos(), "E_TYPE", "the code of a logged error has only the letters A to Z and a to z, digits and _")
	case more && (message == "" || strings.Contains(message, ":")):
		u.fail(at.Pos(), "E_TYPE", "a colon stands only between the code and a message, as in \"Paused:try later\"")
	case len(errorPrefix)+len(text) > mostLogged:
		u.fail(at.Pos(), "E_TYPE", "a logged error has %d bytes with %s, more than the %d that a call can log", len(errorPrefix)+len(text), errorPrefix, mostLogged)
	}
	return errorPrefix + text
}

// codeOf returns the code of a logged text, or an empty one without a log.
func codeOf(log string) string {
	code, _, _ := strings.Cut(strings.TrimPrefix(log, errorPrefix), ":")
	return code
}

// failureOf resolves the name of a declared error, or returns nil.
func (b *body) failureOf(e ast.Expr) *Failure {
	id, ok := e.(*ast.Ident)
	if !ok {
		return nil
	}
	if _, local := b.find(id.Name); local {
		return nil
	}
	return b.failed[b.sym(id)]
}

// noError refuses an error, or errors itself, where a value or a variable belongs.
func (b *body) noError(e ast.Expr) {
	if f := b.failureOf(e); f != nil {
		b.fail(e.Pos(), "E_TYPE", "%s %s", f.Name, noValue)
	}
	if id, ok := e.(*ast.Ident); ok && b.errorsHere(id) {
		if _, local := b.find(id.Name); !local {
			b.fail(e.Pos(), "E_TYPE", "errors.New belongs to a package declaration, as in var ErrPaused = errors.New(\"paused\")")
		}
	}
}

// declaredErrors lists the declared errors, used or not, by name.
func (u *unit) declaredErrors() (list []Failure) {
	for _, f := range u.failed {
		list = append(list, *f)
	}
	slices.SortFunc(list, func(a, b Failure) int { return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Package, b.Package)) })
	return list
}
