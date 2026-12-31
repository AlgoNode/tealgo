package lower

import (
	"encoding/hex"
	"errors"
	"math/big"
	"regexp"
	"strconv"
	"strings"

	"github.com/AlgoNode/tealgo/algopy/check"
	"github.com/AlgoNode/tealgo/algopy/syntax"
	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/front"
	"github.com/AlgoNode/tealgo/compiler/ir"
	"github.com/tamnd/gopapy/parser"
)

// signature lowers one signature program of a module. It reads all arguments
// that the source declares, because the node refuses a signature with one that
// was not read. A parameter for a transaction is no argument.
func signature(info *check.Info, s *check.Signature, target *avm.Target, values map[string]string, build Build, room *Room) (*front.App, error) {
	u := newUnit(info, s.Options, target, values)
	u.place = room
	app := u.app
	app.Signature = &front.Signature{Signs: "any"}
	info.Guard(func() {
		app.Approval = &ir.Func{Name: "program", Entry: true, Signs: true, Results: []ir.Type{ir.Bool}}
		b := &body{unit: u, Builder: ir.NewBuilder(app.Approval)}
		b.At = u.File.Span(s.Def)
		in := &ir.Instr{Op: ir.OpCall, Callee: b.function(s.Func)}
		u.tidy()
		read := map[int]bool{} // slots of the parameters that the function needs
		for _, block := range in.Callee.Blocks {
			for _, x := range block.Code {
				if x.Op == ir.OpGet {
					read[x.Local.Slot] = true
				}
			}
		}
		places := 0 // of the parameters that are transactions, those right before this one
		for _, p := range s.Params {
			if p.Type.Group() != nil {
				places++
			}
		}
		for _, p := range s.Params {
			if p.Type.Group() != nil {
				in.Args = append(in.Args, b.preceding(p.Type, places))
				places--
				continue
			}
			if p.Type.Proxy() || flat(p.Type) {
				b.Fail(s.Def, "E_TYPE", "a signature program cannot take %s", p.Type)
			}
			i := len(app.Signature.Args)
			app.Signature.Args = append(app.Signature.Args, front.Argument{Name: p.Name, Type: ir.Type(p.Type.String()), Wire: b.named(p.Type)})
			op, imm := "arg", []string{strconv.Itoa(i)}
			if i < 4 {
				op, imm = "arg_"+strconv.Itoa(i), nil
			}
			raw := b.Imm(op, ir.Bytes, imm)
			if !s.Unsafe {
				b.checked(p.Type, raw)
			}
			b.decode(p.Type, raw).leaves(&in.Args)
		}
		for i, x := range in.Args {
			switch {
			case read[in.Callee.Params[i].Slot]:
			case x.Type.Kind() == avm.Word:
				in.Args[i] = b.Word(x.Type, 0)
			default:
				in.Args[i] = b.Text(x.Type, "")
			}
		}
		v := b.Add(in, in.Callee.Results...)[0]
		if v.Type != ir.Bool {
			v = b.Op("!=", ir.Bool, v, b.Word(ir.Uint, 0))
		}
		b.Leave(ir.Finish, []*ir.Value{v})
		u.discard(app.Approval, map[*ir.Func]bool{}) // decoding for nobody
	})
	if err := info.Failures(); err != nil {
		return nil, err
	}
	if err := u.finish(avm.SignatureMode, build); err != nil {
		return nil, err
	}
	return app, nil
}

// template gives the value from the build command. If there is none, only a
// program that needs it fails, see given.
func (b *body) template(t *check.Template) value {
	of := t.Type
	if flat(of) {
		b.Fail(t.At, syntax.Unsupported, "a template of type %s is not supported yet", of)
	}
	kind := ir.Type(ir.Bytes)
	if !of.Tuple() {
		kind = b.kind(of, t.At)
	}
	c := ir.Const{Type: kind}
	if text, ok := b.values[t.Name]; ok {
		b.read(t, text, &c)
	}
	in := &ir.Instr{Op: ir.OpConst, Const: c}
	v := b.Add(in, kind)[0]
	b.templates[in] = t
	if laid(of) {
		if _, fixed := b.codec.Size(b.wire(of, t.At)); !fixed { // the program finds out
			raw := v
			if kind != ir.Bytes {
				raw = b.Op(ir.OpView, ir.Bytes, v)
			}
			b.checked(of, raw)
		}
	}
	if of.Tuple() {
		return b.unpack(of, v)
	}
	return value{t: of, v: v}
}

// laid reports whether the bytes of a value of type t have a form that they
// must keep.
func laid(t check.Type) bool {
	_, _, array := t.Array()
	return array || t.Tuple() || t.Encoded() || t.Class.Struct || t.Is("algopy.FixedBytes") || t.Is("algopy.Account")
}

var digits = regexp.MustCompile(`^(0|[1-9][0-9]*)$`)

// read takes a value in the forms that PuyaPy has for its command line: a
// number, True or False, 0x with digits, or a str. Messages never show it.
func (b *body) read(t *check.Template, text string, c *ir.Const) {
	name := strings.TrimPrefix(t.Name, "TMPL_")
	if c.Type.Kind() == avm.Word {
		if t.Type.Is("builtins.bool") {
			text = map[string]string{"True": "1", "False": "0", "0": "0", "1": "1"}[text]
		}
		n, _ := new(big.Int).SetString(text, 10)
		if !digits.MatchString(text) || !n.IsUint64() {
			b.Fail(t.At, "E_TYPE", "the value of the template %s is no %s", name, t.Type)
		}
		c.Word = n.Uint64()
		return
	}
	raw, err := hex.DecodeString(strings.TrimPrefix(text, "0x"))
	if c.Data = string(raw); !strings.HasPrefix(text, "0x") {
		e, wrong := syntax.Annotation(text, &parser.Constant{})
		k, _ := e.(*parser.Constant)
		if err = wrong; k != nil && k.Kind == "str" {
			c.Data = k.Value.(string)
		} else {
			err = errors.New("no str")
		}
	}
	if err != nil {
		b.Fail(t.At, "E_TYPE", "the value of the template %s is neither 0x with digits nor a str", name)
	}
	size, fixed := uint64(0), false
	switch {
	case laid(t.Type):
		size, fixed = b.codec.Size(b.wire(t.Type, t.At))
	case t.Type.Is("algopy.BigUInt") && len(c.Data) > 64:
		size, fixed = 64, true
	}
	if fixed && uint64(len(c.Data)) != size || len(c.Data) > avm.MaxValue {
		b.Fail(t.At, "E_TYPE", "the value of the template %s has not the size of %s", name, t.Type)
	}
}

// given reports a template without a value, and lists any other.
func (u *unit) given(t *check.Template, c ir.Const) front.Template {
	name := strings.TrimPrefix(t.Name, "TMPL_")
	if _, ok := u.values[t.Name]; !ok {
		u.Report(t.At, "E_NAME", "the template %s needs a value, as in -T %s=...", name, name)
	}
	out := front.Template{Name: name, Type: ir.Type(t.Type.String()), Value: "0x" + hex.EncodeToString([]byte(c.Data))}
	switch {
	case t.Type.Is("builtins.bool"):
		out.Value = strconv.FormatBool(c.Word == 1)
	case c.Type.Kind() == avm.Word:
		out.Value = strconv.FormatUint(c.Word, 10)
	}
	return out
}
