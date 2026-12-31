package check

import (
	"strings"

	"github.com/AlgoNode/tealgo/algopy/syntax"
	"github.com/tamnd/gopapy/parser"
)

// Options are those that a contract and a signature program share.
type Options struct {
	AVM     int // or zero if the source does not say it
	Version *parser.Keyword
	Keep    []int // scratch slots of the source, in the order of scratch_slots
}

// versions lists what avm_version can be. PuyaPy starts with 10.
var versions = [2]int{10, 14}

// common reads one that both have, and reports whether it did.
func (c *checker) common(into *Options, o *parser.Keyword) bool {
	switch o.Arg {
	case "avm_version":
		n := c.number(o.Value)
		if n < versions[0] || n > versions[1] {
			c.Fail(o, "E_TARGET", "avm_version is a number from %d to %d", versions[0], versions[1])
		}
		into.AVM, into.Version = n, o
	case "scratch_slots":
		list := []parser.Expr{o.Value}
		switch n := o.Value.(type) {
		case *parser.Tuple:
			list = n.Elts
		case *parser.List:
			list = n.Elts
		default:
			if !c.ranges(n) {
				c.Fail(o, "E_TYPE", "want a urange, or a tuple or a list of them and of numbers")
			}
		}
		for _, e := range list {
			into.Keep = append(into.Keep, c.slots(e)...)
		}
	case "autosalt":
		// A signature program here never has an address with a private key, also
		// without a salt that the source asks for. The address of a contract does
		// not depend on its program, so nothing is to do.
		c.expr(o.Value)
		if k, ok := c.Consts[o.Value]; !ok || !k.Known() || !k.Type.Is("builtins.bool") {
			c.Fail(o, "E_TYPE", "want True or False")
		}
	default:
		return false
	}
	return true
}

// number reads a constant of a range.
func (c *checker) number(e parser.Expr) int {
	c.expr(e)
	k, ok := c.Consts[e]
	if !ok || !k.Known() || !k.Type.Is("builtins.int") || !k.Int.IsInt64() || k.Int.Int64() > 1<<31 || k.Int.Int64() < -1<<31 {
		c.Fail(e, "E_TYPE", "want a constant number")
	}
	return int(k.Int.Int64())
}

func (c *checker) ranges(e parser.Expr) bool {
	call, ok := e.(*parser.Call)
	if !ok {
		return false
	}
	k, _ := c.entity(call.Func).(*Class)
	return k != nil && k.Name == "algopy.urange"
}

// slots reads one slot or a range of them.
func (c *checker) slots(e parser.Expr) (list []int) {
	from, to, step := 0, 0, 1
	if c.ranges(e) {
		call := e.(*parser.Call)
		if len(call.Keywords) > 0 || len(call.Args) == 0 || len(call.Args) > 3 {
			c.Fail(e, "E_TYPE", "want one to three numbers")
		}
		n := []*int{&to}
		if len(call.Args) > 1 {
			n = []*int{&from, &to, &step}
		}
		for i, a := range call.Args {
			if *n[i] = c.number(a); n[i] == &step && step == 0 {
				c.Fail(a, "E_TYPE", "the step cannot be 0")
			}
		}
	} else {
		from = c.number(e)
		to = from + 1
	}
	for ; step > 0 && from < to || step < 0 && from > to; from += step {
		if from < 0 || from > 255 {
			c.Fail(e, "E_TYPE", "the scratch slots are 0 to 255")
		}
		list = append(list, from)
	}
	if len(list) == 0 {
		c.Fail(e, "E_TYPE", "the range is empty")
	}
	return list
}

// Signature is a function that signs transactions.
type Signature struct {
	*Func
	Options
	Title  string // of the output, the name of the function if the source gives no other
	Unsafe bool   // the arguments are not checked
}

// signs reads the options of a signature program.
func (c *checker) signs(f *Func, options []*parser.Keyword) {
	s := &Signature{Func: f, Title: f.Def.Name}
	for _, o := range options {
		k, _ := o.Value.(*parser.Constant)
		text := ""
		if k != nil && k.Kind == "str" {
			text = k.Value.(string)
		}
		switch {
		case c.common(&s.Options, o):
		case o.Arg == "name" && text != "":
			s.Title = text
		case o.Arg == "validate_encoding" && (text == "args" || text == "unsafe_disabled"):
			s.Unsafe = text == "unsafe_disabled"
		default:
			c.Fail(o, syntax.Unsupported, "the option %s of a signature program is not supported with this value", o.Arg)
		}
	}
	if !f.Result.Is("builtins.bool") && !f.Result.Is("algopy.UInt64") {
		c.Fail(f.Def.Returns, "E_TYPE", "want bool or UInt64, got %s", f.Result)
	}
	if len(f.Params) > 255 {
		c.Fail(f.Def, "E_ABI", "a signature carries at most 255 arguments")
	}
	f.Signature = s
	c.Signatures = append(c.Signatures, s)
}

// Template is a constant that the build command gives.
type Template struct {
	Name string // with the prefix
	Type Type
	At   *parser.Call
}

// template reads TemplateVar[T]("NAME").
func (c *checker) template(n *parser.Call, t Type) Type {
	class := t.Class
	if len(t.Args) != 1 || !c.runs(t.Args[0]) || t.Args[0].Proxy() {
		c.Fail(n, "E_TYPE", "a template needs the type of its value in brackets")
	}
	t = t.Args[0]
	c.choose(n, class.Members["__init__"], map[string]Type{})
	name := "TMPL_"
	for i, a := range []parser.Expr{c.Args[n][1], c.Args[n][0]} {
		if a == nil {
			continue
		}
		k, ok := c.Consts[a]
		if !ok || !k.Known() {
			c.Fail(a, "E_TYPE", "the name of a template is a constant str")
		}
		if name += k.Text; i == 0 {
			name = k.Text
		}
	}
	for _, other := range c.Templates {
		if other.Name == name && !other.Type.equal(t) {
			c.Fail(n, "E_TYPE", "the template %s is %s in another place", strings.TrimPrefix(name, "TMPL_"), other.Type)
		}
	}
	c.Templates[n] = &Template{name, t, n}
	return t
}
