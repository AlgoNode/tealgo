package front

import (
	"crypto/sha512"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"go/ast"
	"go/token"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/ir"
)

// This file holds the built-ins that the compiler evaluates: Selector, SizeOf
// and the decoders of literals.

// calls returns the name of the built-in operation that e calls, or "".
func (u *unit) calls(e ast.Expr) string {
	call, ok := e.(*ast.CallExpr)
	if !ok {
		return ""
	}
	name, qualified, _ := builtinName(call.Fun)
	if !qualified && u.owned(call.Fun) != "" {
		return ""
	}
	return name
}

// textForms decode the literal of a built-in and encode it again. Go's decoders
// skip line ends and unused bits, so only the way back shows an exact text.
var textForms = map[string]struct {
	name   string
	decode func(string) ([]byte, error)
	encode func([]byte) string
}{
	"FromHex":    {"hexadecimal", hex.DecodeString, hex.EncodeToString},
	"FromBase32": {"base32", base32.StdEncoding.DecodeString, base32.StdEncoding.EncodeToString},
	"FromBase64": {"base64", base64.StdEncoding.DecodeString, base64.StdEncoding.EncodeToString},
	"Address":    {"address", addressBytes, addressText},
}

// The text of an address is base32 of its 32 bytes and the last four bytes of
// their SHA-512/256. The package types of the Algorand SDK has this too, but it
// would bring its codec and more modules into a compiler that has one module. A
// test in tealtest compares the two.
func addressText(b []byte) string {
	sum := sha512.Sum512_256(b)
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(append(b[:len(b):len(b)], sum[28:]...))
}

func addressBytes(text string) ([]byte, error) {
	b, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(text)
	if err == nil && len(b) != 36 {
		err = errors.New("wrong length")
	}
	if err != nil {
		return nil, err
	}
	return b[:32], nil
}

const addressForm = "58 characters, A to Z and 2 to 7, and its checksum must be right"

// addressOf reads the text of an address.
func addressOf(text string) (string, bool) {
	data, err := addressBytes(text)
	return string(data), err == nil && addressText(data) == text
}

// decoded evaluates Address, FromHex and their like. The padding of the text is complete
// or missing.
func (u *unit) decoded(e *ast.CallExpr, name string, constant func(ast.Expr) (ir.Const, bool)) ir.Const {
	if x, ok := e.Fun.(*ast.IndexExpr); ok {
		u.fail(x.Index.Pos(), "E_TYPE", "%s takes no type arguments", name)
	}
	if len(e.Args) != 1 {
		u.fail(e.Pos(), "E_TYPE", "%s takes 1 arguments, got %d", name, len(e.Args))
	}
	c, ok := constant(e.Args[0])
	u.unfilled(e.Args[0])
	if !ok || c.Type != ir.Bytes {
		u.fail(e.Args[0].Pos(), "E_TYPE", "%s needs a literal or a constant, text known at run time is for Base64Decode", name)
	}
	form, text := textForms[name], c.Data
	if name == "Address" {
		data, ok := addressOf(text)
		if !ok {
			u.fail(e.Args[0].Pos(), "E_TYPE", "this is no Algorand address: it has %s", addressForm)
		}
		return ir.Const{Type: ir.Address, Data: data}
	}
	if name == "FromHex" {
		text = strings.ToLower(text)
	} else if !strings.Contains(text, "=") {
		for size := map[string]int{"FromBase32": 8, "FromBase64": 4}[name]; len(text)%size != 0; {
			text += "="
		}
	}
	data, err := form.decode(text)
	if err != nil || form.encode(data) != text {
		// The text may be a template value, so the message does not show it.
		u.fail(e.Args[0].Pos(), "E_TYPE", "this is no complete %s text", form.name)
	}
	return ir.Const{Type: ir.Bytes, Data: string(data)}
}

// known evaluates what stands for a value in a constant declaration.
func (u *unit) known(e ast.Expr) (ir.Const, bool) {
	c, ok := u.literal(e)
	if id, named := ast.Unparen(e).(*ast.Ident); !ok && named {
		u.settle(id)
		c, ok = u.consts[u.sym(id)]
	}
	if name := u.calls(ast.Unparen(e)); !ok && textForms[name].name != "" {
		return u.decoded(ast.Unparen(e).(*ast.CallExpr), name, func(e ast.Expr) (ir.Const, bool) {
			c, ok := u.known(e)
			if id, named := ast.Unparen(e).(*ast.Ident); !ok && named {
				u.missing(id)
			}
			return c, ok
		}), true
	}
	return c, ok
}

// sizeOf evaluates SizeOf[T](), the bytes of every encoded value of T. T can be
// an array that only fits a box.
func (u *unit) sizeOf(e *ast.CallExpr) ir.Const {
	x, ok := e.Fun.(*ast.IndexExpr)
	if !ok {
		u.fail(e.Fun.Pos(), "E_TYPE", "SizeOf needs a type argument")
	}
	if len(e.Args) != 0 {
		u.fail(e.Args[0].Pos(), "E_TYPE", "SizeOf takes a type and no value, use Len(Encode(v)) for a value")
	}
	t := u.boxType(x.Index)
	l := u.layout(t)
	if l.dynamic {
		u.fail(x.Index.Pos(), "E_TYPE", "%s has no fixed size", shown(t))
	}
	return ir.Const{Type: ir.Uint, Word: l.size}
}

// selector evaluates Selector of a signature or of a declared method.
func (b *body) selector(e *ast.CallExpr) ir.Const {
	b.arity(e, "Selector", 1)
	arg := ast.Unparen(e.Args[0])
	if sel, ok := b.reference(arg); ok {
		return ir.Const{Type: ir.Bytes, Data: sel}
	}
	c, ok := b.constantOf(arg)
	if !ok || c.Type != ir.Bytes {
		b.fail(e.Args[0].Pos(), "E_TYPE", "Selector needs a signature literal or a method")
	}
	if _, err := checkSignature(c.Data); err != nil {
		if _, ok := b.literal(e.Args[0]); !ok { // the text may be a template value
			err = errors.New("the constant is not a method signature")
		}
		b.fail(e.Args[0].Pos(), "E_ABI", "%s", err)
	}
	return ir.Const{Type: ir.Bytes, Data: selector(c.Data)}
}

// reference finds the method that the argument of Selector names: a routed
// function of the contract, or a method of an interface for typed calls.
func (b *body) reference(e ast.Expr) (sel string, ok bool) {
	x, member := e.(*ast.SelectorExpr)
	if member {
		e = x.X
	}
	id, ok := e.(*ast.Ident)
	if !ok {
		return "", false
	}
	if r := b.remotes[b.sym(id)]; r != nil && member {
		m := r[x.Sel.Name]
		if m == nil {
			b.fail(x.Sel.Pos(), "E_NAME", "%s has no method %s", id.Name, x.Sel.Name)
		}
		if m.bad {
			panic(bail{})
		}
		return m.route.Selector, true
	} else if r != nil {
		b.fail(id.Pos(), "E_TYPE", "%s is an interface, name one of its methods as in %s.NAME", id.Name, id.Name)
	}
	f := b.funcs[b.sym(id)]
	if f == nil || member {
		return "", false
	}
	if sel = b.selectors[f]; sel == "" {
		if marks := b.marks[f.decl]; f.bad || len(marks) > 0 && marks[0].kind == "method" {
			panic(bail{}) // reported with the declaration
		}
		b.fail(id.Pos(), "E_TYPE", "%s is no method that clients can call, so it has no selector", id.Name)
	}
	return sel, true
}

// replied checks that a log is the result of a method and returns the rest.
func (b *body) replied(log *ir.Value, message string) *ir.Value {
	start := b.op("extract", []ir.Type{ir.Bytes}, []string{"0", "4"}, log)[0]
	b.cur.Code[len(b.cur.Code)-1].Message = message
	b.assert(b.one("==", ir.Bool, start, b.raw(returned)), message)
	return b.op("extract", []ir.Type{ir.Bytes}, []string{"4", "0"}, log)[0]
}

// Free reports whether a source can declare the name without hiding a built-in one.
func Free(name string) bool {
	return token.IsIdentifier(name) && !reserved(name) && !builtinIndex[name] && constructors[name] == ""
}
