package check

import (
	"bytes"
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/AlgoNode/tealgo/algopy/syntax"
	"github.com/tamnd/gopapy/parser"
	"golang.org/x/text/unicode/rangetable"
)

const noFormat = "this format is not supported"

// digits is the most that Python writes of an int in decimal digits. More of
// them are an error there, see sys.set_int_max_str_digits.
const digits = 4300

func decimal(n *big.Int) (string, bool) {
	if n.BitLen() > 4*digits {
		return "", false
	}
	text := n.String()
	return text, len(strings.TrimPrefix(text, "-")) <= digits
}

// Number writes a number for an error. A very long one gets only its size.
func Number(n *big.Int) string {
	if n.BitLen() > 1024 {
		return fmt.Sprintf("a number of %d bits", n.BitLen())
	}
	return n.String()
}

// place is a place of the older operator %, without a name and without * for a
// number that comes from the values.
var place = regexp.MustCompile(`^%([-+ #0]*)([0-9]*)(?:\.([0-9]*))?([sradiuoxXc])`)

// percent formats one value with the older operator of Python.
func (c *checker) percent(x, y Const) (Const, string) {
	var out strings.Builder
	used := false
	for rest := x.Text; rest != ""; {
		i := strings.IndexByte(rest, '%')
		if i < 0 {
			i = len(rest)
		}
		out.WriteString(rest[:i])
		if rest = rest[i:]; rest == "" {
			break
		}
		if strings.HasPrefix(rest, "%%") {
			out.WriteByte('%')
			rest = rest[2:]
			continue
		}
		m := place.FindStringSubmatch(rest)
		if m == nil {
			return x, noFormat
		}
		if used {
			return x, "the format needs one place for one value"
		}
		width, least := 0, -1
		if m[2] != "" {
			width, _ = strconv.Atoi(m[2]) // the largest int for one that is too large
		}
		if strings.HasPrefix(rest[1+len(m[1])+len(m[2]):], ".") {
			least = 0
			if m[3] != "" {
				least, _ = strconv.Atoi(m[3])
			}
		}
		if width > maxText || least > maxText {
			return x, tooLong
		}
		text, ok := y.verb(m[1], width, least, m[4][0])
		if !ok {
			return x, noFormat
		}
		out.WriteString(text)
		used, rest = true, rest[len(m[0]):]
	}
	if !used {
		return x, "the format needs one place for one value"
	}
	return Const{Type: x.Type, Text: out.String()}, ""
}

// verb writes a value for one place of the operator %.
func (k Const) verb(flags string, width, least int, kind byte) (string, bool) {
	has := func(flag string) bool { return strings.Contains(flags, flag) }
	head, text, ok := "", "", true
	switch kind {
	case 's':
		text, ok = k.plain()
	case 'r', 'a':
		text, ok = k.repr(kind == 'a')
	case 'c':
		switch {
		case k.Int != nil && k.Int.IsUint64() && k.Int.Uint64() <= utf8.MaxRune && utf8.ValidRune(rune(k.Int.Uint64())):
			text = string(rune(k.Int.Uint64()))
		case k.Int == nil && k.Type.Is("builtins.str") && utf8.RuneCountInString(k.Text) == 1:
			text = k.Text
		default:
			return "", false
		}
		least = -1
	default:
		if k.Int == nil {
			return "", false
		}
		switch n := new(big.Int).Abs(k.Int); kind {
		case 'o', 'x', 'X':
			text = n.Text(map[byte]int{'o': 8, 'x': 16, 'X': 16}[kind])
			if kind == 'X' {
				text = strings.ToUpper(text)
			}
			if has("#") {
				head = "0" + string(kind)
			}
		default:
			text, ok = decimal(n)
		}
		text = strings.Repeat("0", max(least-len(text), 0)) + text
		switch {
		case k.Int.Sign() < 0:
			head = "-" + head
		case has("+"):
			head = "+" + head
		case has(" "):
			head = " " + head
		}
		if missing := width - len(head) - len(text); missing > 0 && has("0") && !has("-") {
			text = strings.Repeat("0", missing) + text
		}
		least = -1
	}
	if least >= 0 {
		runes := []rune(text)
		text = string(runes[:min(least, len(runes))])
	}
	pad := strings.Repeat(" ", max(width-utf8.RuneCountInString(head+text), 0))
	if has("-") {
		return head + text + pad, ok
	}
	return pad + head + text, ok
}

// field is a place of str.format with a number, a conversion and a format.
var field = regexp.MustCompile(`\{\{|\}\}|\{(\d*)(?:!([rsa]))?(?::([^{}]*))?\}|[{}]`)

// fill is str.format of Python, or a reason why not. It takes the numbers of
// the arguments or counts them, never both.
func (c *checker) fill(text string, args []parser.Expr) (string, string) {
	for _, a := range args { // also those without a place
		c.expr(a)
	}
	next, named, size, reason := 0, false, 0, ""
	out := field.ReplaceAllStringFunc(text, func(place string) string {
		if reason != "" {
			return ""
		}
		m := field.FindStringSubmatch(place)
		if place == "{{" || place == "}}" {
			return place[:1]
		}
		if reason = noFormat; len(place) < 2 {
			return ""
		}
		i, err := strconv.Atoi(m[1])
		if m[1] == "" {
			i, err = next, nil
			next++
		} else {
			named = true
		}
		if err != nil || i >= len(args) {
			return ""
		}
		if named && next > 0 {
			reason = "a format cannot count some places and have numbers for others"
			return ""
		}
		k, ok := c.Consts[args[i]]
		if !ok || !k.Known() {
			return ""
		}
		if k, ok = k.convert(m[2]); !ok {
			return ""
		}
		out, ok := k.format(m[3])
		if !ok {
			return ""
		}
		if reason = ""; size+len(out) > maxText {
			reason = tooLong
			return ""
		}
		size += len(out)
		return out
	})
	return out, reason
}

// convert applies !r, !a or !s to a value.
func (k Const) convert(how string) (Const, bool) {
	text, ok := "", true
	switch how {
	case "":
		return k, true
	case "s":
		text, ok = k.plain()
	default:
		text, ok = k.repr(how == "a")
	}
	return Const{Text: text}, ok
}

// format computes an f-string.
func (c *checker) format(n *parser.JoinedStr) Type {
	if c.fn != nil {
		c.Fail(n, "E_TYPE", "an f-string is only possible in a module")
	}
	syntax.Format(n)
	var text strings.Builder
	for _, part := range n.Values {
		v, ok := part.(*parser.FormattedValue)
		if !ok {
			c.expr(part)
			text.WriteString(c.Consts[part].Text)
			continue
		}
		c.expr(v.Value)
		k, ok := c.Consts[v.Value]
		if !ok || !k.Known() || k.Type.Is("builtins.bytes") && v.Conversion <= 0 {
			c.Fail(n, "E_TYPE", "an f-string needs a constant int, str or bool")
		}
		kind := k.Type
		if v.Conversion > 0 {
			k, ok = k.convert(string(rune(v.Conversion)))
		}
		spec := ""
		if v.FormatSpec != nil {
			c.expr(v.FormatSpec)
			spec = c.Consts[v.FormatSpec].Text
		}
		out := ""
		if ok {
			out, ok = k.format(spec)
		}
		if !ok {
			c.Fail(n, syntax.Unsupported, "the format %q is not supported for %s", spec, kind)
		}
		if text.WriteString(out); text.Len() > maxText {
			c.Fail(n, "E_TYPE", tooLong)
		}
	}
	return c.made(n, Const{Type: c.builtin("str"), Text: text.String()})
}

// plain is str() of Python. It fails for an int of too many digits.
func (k Const) plain() (string, bool) {
	switch {
	case k.Type.Is("builtins.bool") && k.True():
		return "True", true
	case k.Type.Is("builtins.bool"):
		return "False", true
	case k.Int != nil:
		return decimal(k.Int)
	case k.Type.Is("builtins.bytes"):
		return k.repr(false)
	}
	return k.Text, true
}

// assigned are the characters of Unicode 15.0, which the Python 3.12 of PuyaPy
// has. Later versions of Python write newer characters in another way.
var assigned = sync.OnceValue(func() *unicode.RangeTable { return rangetable.Assigned("15.0.0") })

// repr is repr() or ascii() of Python. It fails for a character whose form
// depends on the version of Python.
func (k Const) repr(ascii bool) (string, bool) {
	if k.Int != nil {
		return k.plain()
	}
	quote, raw := "'", k.Type.Is("builtins.bytes")
	if strings.Contains(k.Text, "'") && !strings.Contains(k.Text, `"`) {
		quote = `"`
	}
	var out strings.Builder
	if raw {
		out.WriteByte('b')
	}
	out.WriteString(quote)
	for i := 0; i < len(k.Text); {
		r, size := rune(k.Text[i]), 1
		if !raw {
			r = []rune(k.Text[i:])[0]
			size = len(string(r))
		}
		i += size
		switch special := strings.IndexRune("\t\n\r\\", r); {
		case special >= 0:
			out.WriteString([]string{`\t`, `\n`, `\r`, `\\`}[special])
		case string(r) == quote:
			out.WriteString(`\` + quote)
		case r < ' ' || r == 0x7f || raw && r > 0x7f:
			fmt.Fprintf(&out, `\x%02x`, r)
		case r >= 0x7f && !ascii && strconv.IsPrint(r) && !unicode.Is(assigned(), r):
			return "", false
		case r < 0x7f || !ascii && strconv.IsPrint(r):
			out.WriteRune(r)
		case r < 0x100:
			fmt.Fprintf(&out, `\x%02x`, r)
		case r < 0x10000:
			fmt.Fprintf(&out, `\u%04x`, r)
		default:
			fmt.Fprintf(&out, `\U%08x`, r)
		}
	}
	return out.String() + quote, true
}

// format writes a value as the format language of Python asks. It knows the
// types of int and str, not the exponents of float.
func (k Const) format(spec string) (string, bool) {
	if spec == "" {
		return k.plain()
	}
	if k.Type.Is("builtins.bytes") {
		return "", false // bytes have no formats
	}
	rest := []rune(spec)
	next := func(any string) rune {
		if len(rest) > 0 && strings.ContainsRune(any, rest[0]) {
			r := rest[0]
			rest = rest[1:]
			return r
		}
		return 0
	}
	number := func() int {
		n := -1
		for r := next("0123456789"); r != 0 && n < maxText; r = next("0123456789") {
			n = max(n, 0)*10 + int(r-'0')
		}
		return n
	}
	fill, align, filled := ' ', rune(0), false
	if len(rest) > 1 && strings.ContainsRune("<>=^", rest[1]) {
		fill, align, rest, filled = rest[0], rest[1], rest[2:], true
	} else {
		align = next("<>=^")
	}
	sign, other := next("+- "), next("#") != 0
	if next("0") != 0 && !filled {
		if fill = '0'; align == 0 && k.Int != nil {
			align = '='
		}
	}
	width, group, digits := number(), next(",_"), -1
	if next(".") != 0 {
		if digits = number(); digits < 0 {
			return "", false
		}
	}
	kind := next("sdbcoxXfF%")
	if len(rest) > 0 || width > maxText || digits > 100 {
		return "", false
	}
	head, text := "", ""
	if k.Int == nil {
		if kind != 0 && kind != 's' || sign != 0 || other || group != 0 || align == '=' {
			return "", false
		}
		if text = k.Text; digits >= 0 {
			text = string([]rune(text)[:min(digits, len([]rune(text)))])
		}
		if align == 0 {
			align = '<'
		}
	} else {
		n := new(big.Int).Abs(k.Int)
		if k.Int.Sign() < 0 {
			head = "-"
		} else if sign == '+' || sign == ' ' {
			head = string(sign)
		}
		every := 3
		switch kind {
		case 0, 'd':
			ok := false
			if text, ok = decimal(n); !ok {
				return "", false
			}
		case 'b', 'o', 'x', 'X':
			text, every = n.Text(map[rune]int{'b': 2, 'o': 8, 'x': 16, 'X': 16}[kind]), 4
			if group == ',' {
				return "", false
			}
			if other {
				head += "0" + string(kind)
			}
			if kind == 'X' {
				text = strings.ToUpper(text)
			}
		case 'f', 'F', '%':
			if digits < 0 {
				digits = 6
			}
			// A float has 53 bits. Larger numbers would be rounded first.
			if n.BitLen() > 53 || other {
				return "", false
			}
			if kind == '%' {
				n.Mul(n, big.NewInt(100))
				if n.BitLen()-int(n.TrailingZeroBits()) > 53 {
					return "", false
				}
			}
			text = n.String()
		default:
			return "", false
		}
		if digits >= 0 && kind != 'f' && kind != 'F' && kind != '%' {
			return "", false
		}
		if group != 0 {
			if fill == '0' && align == '=' {
				return "", false // the zeros would be grouped too
			}
			var parts [][]byte
			for b := []byte(text); len(b) > 0; b = b[:max(len(b)-every, 0)] {
				parts = append(parts, b[max(len(b)-every, 0):])
			}
			slices.Reverse(parts)
			text = string(bytes.Join(parts, []byte(string(group))))
		}
		if kind == 'f' || kind == 'F' || kind == '%' {
			if digits > 0 {
				text += "." + strings.Repeat("0", digits)
			}
			if kind == '%' {
				text += "%"
			}
		}
		if align == 0 {
			align = '>'
		}
	}
	missing := max(width-len([]rune(head+text)), 0)
	left := map[rune]int{'>': missing, '^': missing / 2}[align]
	pad := func(n int) string { return strings.Repeat(string(fill), n) }
	if align == '=' {
		return head + pad(missing) + text, true
	}
	return pad(left) + head + text + pad(missing-left), true
}
