package check

import (
	"fmt"
	"math/big"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/AlgoNode/tealgo/algopy/syntax"
	"github.com/tamnd/gopapy/parser"
)

// Const is a value that Python computes while compiling. With If it is one of
// two values, and the test runs in the program.
type Const struct {
	Type    Type
	Int     *big.Int // of an int or a bool
	Text    string   // of a str or bytes
	If      parser.Expr
	Yes, No *Const
}

// Known reports whether the value does not depend on a test of the program.
func (k Const) Known() bool { return k.If == nil }

// True tells whether a known value is true.
func (k Const) True() bool { return k.Int != nil && k.Int.Sign() != 0 || k.Text != "" }

func truth(t Type, on bool) Const {
	k := Const{Type: t, Int: new(big.Int)}
	if on {
		k.Int.SetInt64(1)
	}
	return k
}

// constant makes e a value that Python computes.
func (c *checker) constant(e parser.Expr, k Const) Type {
	c.Consts[e] = k
	return k.Type
}

func (c *checker) literal(n *parser.Constant) Type {
	switch v := n.Value.(type) {
	case int64:
		return c.constant(n, Const{Type: c.builtin("int"), Int: big.NewInt(v)})
	case *big.Int:
		return c.constant(n, Const{Type: c.builtin("int"), Int: v})
	case string:
		if n.Kind == "str" && !utf8.ValidString(v) {
			c.Fail(n, "E_TYPE", "a str with half of a surrogate pair has no UTF-8")
		}
		if n.Kind == "str" || n.Kind == "bytes" {
			return c.constant(n, Const{Type: c.builtin(n.Kind), Text: v})
		}
	}
	switch n.Kind {
	case "True", "False":
		return c.constant(n, truth(c.builtin("bool"), n.Kind == "True"))
	case "None":
		c.Fail(n, "E_TYPE", "None is only the type of a function without a result")
	case "float", "complex":
		c.Fail(n, "E_TYPE", "there are no numbers of type %s", n.Kind)
	}
	c.Fail(n, syntax.Unsupported, "this constant is not supported")
	return Type{}
}

// each applies a function to all values that a constant can have.
func (k Const) each(f func(Const) (Const, string)) (Const, string) {
	if k.If == nil {
		return f(k)
	}
	yes, reason := k.Yes.each(f)
	if reason != "" {
		return k, reason
	}
	no, reason := k.No.each(f)
	if reason == "" && !yes.Type.equal(no.Type) {
		reason = "a choice between " + yes.Type.String() + " and " + no.Type.String()
	}
	return Const{Type: yes.Type, If: k.If, Yes: &yes, No: &no}, reason
}

// fold computes an operation like Python does. The reason says why it cannot.
func (c *checker) fold(op string, x, y Const) (Const, string) {
	return x.each(func(x Const) (Const, string) {
		return y.each(func(y Const) (Const, string) { return c.fits(c.compute(op, x, y)) })
	})
}

func (c *checker) compute(op string, x, y Const) (Const, string) {
	if op == "mod" && x.Type.Is("builtins.str") {
		return c.percent(x, y)
	}
	refused := fmt.Sprintf("%s has no such operation with %s", x.Type, y.Type)
	if x.Int != nil && y.Int == nil && op == "mul" {
		x, y = y, x
	}
	switch at := slices.Index([]string{"eq", "ne", "lt", "le", "gt", "ge"}, op); {
	case x.Int != nil && y.Int != nil && at < 0:
		if x.Type.Is("builtins.bool") && y.Type.Is("builtins.bool") && slices.Contains([]string{"and", "or", "xor"}, op) {
			k, reason := integer(op, x, y)
			return truth(x.Type, k.Int.Sign() != 0), reason
		}
		k, reason := integer(op, x, y)
		k.Type = c.builtin("int")
		return k, reason
	case (x.Int == nil) != (y.Int == nil) || x.Int == nil && !x.Type.equal(y.Type):
		if op == "mul" && y.Int != nil {
			n := y.Int
			if n.Sign() < 0 {
				n = new(big.Int)
			}
			if !n.IsInt64() || n.Int64() > maxText/int64(max(len(x.Text), 1)) {
				return x, tooLong
			}
			return Const{Type: x.Type, Text: strings.Repeat(x.Text, int(n.Int64()))}, ""
		}
		return x, refused
	case at >= 0:
		order := strings.Compare(x.Text, y.Text) // code points and UTF-8 have the same order
		if x.Int != nil {
			order = x.Int.Cmp(y.Int)
		}
		return truth(c.builtin("bool"), []bool{order == 0, order != 0, order < 0, order <= 0, order > 0, order >= 0}[at]), ""
	case op == "add":
		if len(x.Text)+len(y.Text) > maxText {
			return x, tooLong
		}
		return Const{Type: x.Type, Text: x.Text + y.Text}, ""
	case op == "contains": // y in x
		return truth(c.builtin("bool"), strings.Contains(x.Text, y.Text)), ""
	}
	return x, refused
}

// maxText is the most bytes of one constant, text or number, and maxAll of all
// that a source computes. A value of the AVM has 4096 at most, but what a
// constant is made of can be longer.
const (
	maxText = 1 << 20
	maxAll  = 16 * maxText
	tooLong = "the constant is too long"
)

// fits counts a constant that was computed. Each also costs a little by itself,
// because a choice of choices doubles their number.
func (c *checker) fits(k Const, reason string) (Const, string) {
	size := len(k.Text)
	if k.Int != nil {
		size = (k.Int.BitLen() + 7) / 8
	}
	switch c.computed += size + 64; {
	case reason != "":
	case size > maxText:
		reason = tooLong
	case c.computed > maxAll:
		reason = fmt.Sprintf("the constants of the source have more than %d bytes together", maxAll)
	}
	return k, reason
}

// made is constant for a value that was computed.
func (c *checker) made(e parser.Expr, k Const) Type {
	if _, reason := c.fits(k, ""); reason != "" {
		c.Fail(e, "E_TYPE", "%s", reason)
	}
	return c.constant(e, k)
}

func integer(op string, x, y Const) (Const, string) {
	z, rest := new(big.Int), new(big.Int)
	switch op {
	case "add":
		z.Add(x.Int, y.Int)
	case "sub":
		z.Sub(x.Int, y.Int)
	case "mul":
		z.Mul(x.Int, y.Int)
	case "and":
		z.And(x.Int, y.Int)
	case "or":
		z.Or(x.Int, y.Int)
	case "xor":
		z.Xor(x.Int, y.Int)
	case "lshift", "rshift":
		if y.Int.Sign() < 0 {
			return x, "a shift by " + Number(y.Int)
		}
		n := uint(8*maxText + 1) // more than any number has
		if y.Int.IsUint64() {
			n = uint(min(y.Int.Uint64(), uint64(n)))
		}
		if op == "rshift" {
			z.Rsh(x.Int, n)
		} else if x.Int.Sign() != 0 {
			if x.Int.BitLen()+int(n) > 8*maxText {
				return x, tooLong
			}
			z.Lsh(x.Int, n)
		}
	case "floordiv", "mod":
		if y.Int.Sign() == 0 {
			return x, "a division by zero"
		}
		if z.DivMod(x.Int, y.Int, rest); y.Int.Sign() < 0 && rest.Sign() != 0 {
			z.Sub(z, big.NewInt(1)) // Python rounds down, Euclid does not
			rest.Add(rest, y.Int)
		}
		if op == "mod" {
			z = rest
		}
	case "pow":
		if y.Int.Sign() < 0 {
			return x, "a power that is no int"
		}
		if n := x.Int.BitLen(); n > 1 && (!y.Int.IsInt64() || y.Int.Int64() > int64(8*maxText/n)) {
			return x, tooLong
		}
		z.Exp(x.Int, y.Int, nil)
	default:
		return x, "int has no such operation"
	}
	return Const{Type: x.Type, Int: z}, ""
}

// signed applies a unary operator to a constant.
func (c *checker) signed(n *parser.UnaryOp, k Const) Type {
	out, reason := k.each(func(k Const) (Const, string) {
		z := new(big.Int)
		switch {
		case n.Op == "Not":
			return c.fits(truth(c.builtin("bool"), !k.True()), "")
		case k.Int == nil:
			return k, "no such operation on " + k.Type.String()
		case n.Op == "USub":
			z.Neg(k.Int)
		case n.Op == "Invert":
			z.Not(k.Int)
		default:
			z.Set(k.Int)
		}
		return c.fits(Const{Type: c.builtin("int"), Int: z}, "")
	})
	if reason != "" {
		c.Fail(n, "E_TYPE", "%s", reason)
	}
	return c.constant(n, out)
}

// slice cuts a constant of a function as Python does.
func (c *checker) slice(n *parser.Subscript, k Const) Type {
	number := func(e parser.Expr) *int {
		if e == nil {
			return nil
		}
		c.expr(e)
		i, ok := c.Consts[e]
		if !ok || i.Int == nil || !i.Int.IsInt64() {
			c.Fail(e, "E_TYPE", "the place in a constant must be a constant int")
		}
		v := int(max(min(i.Int.Int64(), maxText+1), -maxText-1))
		return &v
	}
	if k.Int != nil || !k.Known() {
		c.Fail(n, "E_TYPE", "a constant %s has no parts", k.Type)
	}
	var parts []string // code points or bytes
	if k.Type.Is("builtins.str") {
		parts = strings.Split(k.Text, "")
	} else {
		for _, b := range []byte(k.Text) {
			parts = append(parts, string([]byte{b}))
		}
	}
	s, ok := n.Slice.(*parser.Slice)
	if !ok {
		i := *number(n.Slice)
		if i < 0 {
			i += len(parts)
		}
		if i < 0 || i >= len(parts) {
			c.Fail(n, "E_TYPE", "the index is out of range")
		}
		if k.Type.Is("builtins.str") {
			return c.constant(n, Const{Type: k.Type, Text: parts[i]})
		}
		return c.constant(n, Const{Type: c.builtin("int"), Int: big.NewInt(int64(parts[i][0]))})
	}
	step := 1
	if p := number(s.Step); p != nil {
		step = *p
	}
	if step == 0 {
		c.Fail(s.Step, "E_TYPE", "the step is zero")
	}
	low, high := 0, len(parts)
	if step < 0 {
		low, high = -1, len(parts)-1
	}
	bound := func(e parser.Expr, other int) int {
		p := number(e)
		if p == nil {
			return other
		}
		if *p < 0 {
			*p += len(parts)
		}
		return min(max(*p, low), high)
	}
	from, to := low, high
	if step < 0 {
		from, to = high, low
	}
	from, to = bound(s.Lower, from), bound(s.Upper, to)
	var text strings.Builder
	for i := from; step > 0 && i < to || step < 0 && i > to; i += step {
		text.WriteString(parts[i])
	}
	return c.made(n, Const{Type: k.Type, Text: text.String()})
}

// known calls the few methods of a string that a module can use. Like PuyaPy
// it does not take them on a name.
func (c *checker) known(n *parser.Call, on *parser.Attribute, k Const) Type {
	_, literal := on.Value.(*parser.Constant)
	switch {
	case c.fn != nil || !literal:
	case on.Attr == "encode" && k.Type.Is("builtins.str") && len(n.Args)+len(n.Keywords) == 0:
		return c.constant(n, Const{Type: c.builtin("bytes"), Text: k.Text})
	case on.Attr == "encode" && k.Type.Is("builtins.str") && len(n.Args) == 1 && len(n.Keywords) == 0:
		str := c.expr(n.Args[0]).Is("builtins.str")
		if code := strings.ToLower(c.Consts[n.Args[0]].Text); str && (code == "utf8" || code == "utf-8") {
			return c.constant(n, Const{Type: c.builtin("bytes"), Text: k.Text})
		}
	case on.Attr == "format" && k.Type.Is("builtins.str") && k.Known() && len(n.Keywords) == 0:
		text, reason := c.fill(k.Text, n.Args)
		if reason == "" {
			_, reason = c.fits(Const{Text: text}, "")
		}
		if reason != "" {
			c.Fail(n, syntax.Unsupported, "%s", reason)
		}
		return c.constant(n, Const{Type: k.Type, Text: text})
	case on.Attr == "join" && k.Type.Is("builtins.str") && len(n.Args) == 1 && len(n.Keywords) == 0:
		list, ok := n.Args[0].(*parser.List)
		if !ok {
			break
		}
		var out strings.Builder
		for i, e := range list.Elts {
			if !c.expr(e).Is("builtins.str") {
				c.Fail(e, "E_TYPE", "want str, got %s", c.Types[e])
			}
			if i > 0 {
				out.WriteString(k.Text)
			}
			if out.WriteString(c.Consts[e].Text); out.Len() > maxText {
				c.Fail(n, "E_TYPE", tooLong)
			}
		}
		return c.made(n, Const{Type: k.Type, Text: out.String()})
	}
	c.Fail(n, syntax.Unsupported, "this method of a constant is not supported here")
	return Type{}
}
