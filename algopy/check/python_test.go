package check

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"math/rand/v2"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/algopy/syntax"
	"github.com/tamnd/gopapy/parser"
)

const table = "../testdata/constants.jsonl"

// answers is what CPython gives for expressions, one in a line: the type and the
// value, or null for an error. A str that has no UTF-8 is an error for us.
const answers = `
import json, sys, warnings
warnings.simplefilter("ignore")
for line in sys.stdin:
    try:
        x = eval(json.loads(line), {})
        if type(x) is str:
            out = ["str", x.encode().hex()]
        elif type(x) is bytes:
            out = ["bytes", x.hex()]
        elif type(x) in (int, bool):
            out = [type(x).__name__, hex(x)]
        else:
            out = None
    except Exception:
        out = None
    print(json.dumps(out))
`

type answer struct {
	Expr  string
	Value []string // of Python, nil for an error
}

// python asks the interpreter of ALGOPY_PYTHON.
func python(t *testing.T, program string, list []string) (all []answer) {
	t.Helper()
	var in, out bytes.Buffer
	for _, e := range list {
		line, _ := json.Marshal(e)
		in.Write(append(line, '\n'))
	}
	c := exec.Command(program, "-I", "-c", answers)
	c.Stdin, c.Stdout, c.Stderr = &in, &out, os.Stderr
	if err := c.Run(); err != nil {
		t.Fatal(err)
	}
	for i, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		a := answer{Expr: list[i]}
		if err := json.Unmarshal([]byte(line), &a.Value); err != nil {
			t.Fatal(err)
		}
		all = append(all, a)
	}
	return all
}

// ours computes an expression as a constant of a module.
func ours(t *testing.T, expr string) ([]string, error) {
	t.Helper()
	f, err := syntax.Parse("a.py", []byte("X = "+expr+"\n"))
	if err != nil {
		return nil, err
	}
	info, err := Module(f)
	if err != nil {
		return nil, err
	}
	k := info.Consts[f.Body[0].(*parser.Assign).Value]
	name := strings.TrimPrefix(k.Type.String(), "builtins.")
	if k.Int != nil {
		if k.Int.Sign() < 0 {
			return []string{name, "-0x" + new(big.Int).Neg(k.Int).Text(16)}, nil
		}
		return []string{name, "0x" + k.Int.Text(16)}, nil
	}
	return []string{name, hex.EncodeToString([]byte(k.Text))}, nil
}

// pythons writes random expressions of constants.
type pythons struct{ *rand.Rand }

func (r pythons) one(list ...string) string { return list[r.IntN(len(list))] }

func (r pythons) maybe(n int, text string) string {
	if r.IntN(n) == 0 {
		return text
	}
	return ""
}

func (r pythons) number() string {
	n := r.one("0", "1", "5", "7", "10", "42", "255", "1000", "65536", "1234567", "2**53", "2**53 - 1", "2**64", "10**20", "True", "False", "12345678901", "2**60 + 2**8", "90071992547409")
	if r.IntN(3) == 0 {
		n = "-" + n
	}
	return "(" + n + ")"
}

func (r pythons) text() string {
	return r.one(`""`, `"a"`, `"abc"`, `"it's"`, `'say "x"'`, `"both ' and \""`, `"é"`, `"\n\t\r\\"`, `"\x00"`, `"%"`, `"{x}"`, `"€𝄞"`, `"\xad\u3000\x7f"`, `"a\x00b"`, `"abcdefghij"`, `r"\d"`, `"\u0378"`)
}

func (r pythons) raw() string { return r.one(`b""`, `b"a'b"`, `b"\x00\xff\n"`, `b"ab\\"`) }

func (r pythons) value() string {
	switch r.IntN(9) {
	case 0, 1, 2, 3, 4:
		return r.number()
	case 5:
		return r.raw()
	}
	return r.text()
}

// letters is text around a place, as the source writes it.
func (r pythons) letters() string { return r.one("", "", "", "a", " ", `\x00`, "é", "0", "-", "1") }

// spec is what stands behind the colon.
func (r pythons) spec() string {
	text := ""
	if r.IntN(2) == 0 {
		text = r.maybe(2, r.one("*", "0", " ", "é", "<", "=", "a", "€", "+")) + r.one("<", ">", "=", "^")
	}
	return text + r.maybe(3, r.one("+", "-", " ")) + r.maybe(5, "#") + r.maybe(3, "0") + r.maybe(2, strconv.Itoa(1+r.IntN(14))) + r.maybe(6, r.one(",", "_")) +
		r.maybe(6, "."+strconv.Itoa(r.IntN(8))) + r.maybe(2, r.one("d", "d", "s", "b", "o", "x", "X", "f", "F", "%", "c", "e", "n", "q"))
}

func (r pythons) convert() string { return r.maybe(4, r.one("!r", "!s", "!a")) }

// format is an f-string, a call of format, or the operator %.
func (r pythons) format() string {
	around := func() string { return r.letters() + r.maybe(8, r.one("{{", "}}", "%", "{{}}")) }
	switch r.IntN(3) {
	case 0:
		text := around()
		for range 1 + r.IntN(2) {
			spec := r.maybe(1+r.IntN(4), ":"+r.spec())
			if r.IntN(12) == 0 {
				spec = ":{" + strconv.Itoa(r.IntN(12)) + "}"
			}
			text += "{" + r.value() + r.convert() + spec + "}" + around()
		}
		return `f"""` + text + `"""`
	case 1:
		text, args, counts := around(), []string{r.value()}, r.IntN(2) == 0
		for range r.IntN(3) {
			args = append(args, r.value())
		}
		for range 1 + r.IntN(3) {
			place := ""
			if counts != (r.IntN(15) == 0) {
				place = strconv.Itoa(r.IntN(3))
			}
			text += "{" + place + r.convert() + r.maybe(1+r.IntN(3), ":"+r.spec()) + "}" + around()
		}
		return `"` + text + `".format(` + strings.Join(args, ", ") + ")"
	}
	around = func() string { return r.letters() + r.maybe(5, r.one("%%", "%%%%", "%%s", "{", "}")) }
	text := around()
	for range 1 + r.IntN(20)/17 {
		flags := ""
		for r.IntN(3) == 0 {
			flags += r.one("-", "+", " ", "#", "0")
		}
		text += "%" + flags + r.maybe(2, strconv.Itoa(r.IntN(14))) + r.maybe(4, "."+r.maybe(2, strconv.Itoa(r.IntN(9)))) +
			r.one("s", "s", "r", "a", "d", "d", "i", "u", "o", "x", "X", "c", "f", "q", "%") + around()
	}
	return `"` + text + `" % ` + r.value()
}

// sum is arithmetic, and what else a module can compute.
func (r pythons) sum(depth int) string {
	if depth == 0 {
		return r.number()
	}
	x, y := r.sum(depth-1), r.sum(depth-1)
	switch r.IntN(14) {
	case 0:
		return "(" + r.one("-", "~", "+", "not ") + x + ")"
	case 1:
		return "(" + x + " " + r.one("==", "!=", "<", "<=", ">", ">=") + " " + y + ")"
	case 2:
		return "(" + x + " " + r.one("and", "or") + " " + y + ")"
	case 3:
		return "(" + x + " if " + y + " else " + r.number() + ")"
	case 4:
		return "(" + x + " " + r.one("**", "<<", ">>") + " " + strconv.Itoa(r.IntN(70)) + ")"
	case 5:
		return "(" + r.text() + " " + r.one("==", "!=", "<", "<=", ">", ">=", "in", "not in") + " " + r.text() + ")"
	}
	return "(" + x + " " + r.one("+", "-", "*", "//", "%", "&", "|", "^") + " " + y + ")"
}

func (r pythons) string(depth int) string {
	x := r.text()
	switch r.IntN(6) {
	case 0:
		return r.raw() + " * " + strconv.Itoa(r.IntN(5)-1) + " + " + r.raw()
	case 1:
		return x + `.join([` + r.text() + ", " + r.text() + "])"
	case 2:
		return x + r.one(".encode()", `.encode("utf-8")`, `.encode("UTF8")`)
	case 3:
		return x + " " + r.text() // one literal
	}
	return "(" + x + " + " + r.text() + ") * " + strconv.Itoa(r.IntN(4))
}

func (r pythons) expr() string {
	switch r.IntN(8) {
	case 0, 1:
		return r.sum(1 + r.IntN(3))
	case 2:
		return r.string(1)
	}
	return r.format()
}

// compared checks answers. Ours can be a refusal, but never another value, and
// never a value where Python has an error.
func compared(t *testing.T, list []answer) {
	t.Helper()
	same, refused, bad := 0, 0, 0
	for _, a := range list {
		got, err := ours(t, a.Expr)
		switch {
		case err != nil && a.Value != nil:
			refused++
			if os.Getenv("ALGOPY_REFUSED") != "" {
				t.Logf("refused: %s: %v", a.Expr, err)
			}
		case err != nil:
			bad++
		case fmt.Sprint(got) != fmt.Sprint(a.Value) || a.Value == nil:
			t.Errorf("%s gives %q, Python gives %q", a.Expr, got, a.Value)
		default:
			same++
		}
	}
	t.Logf("%d equal, %d refused by us alone, %d by both", same, refused, bad)
	if len(list) > 500 && (same < 3*refused || same < len(list)/3) {
		t.Errorf("only %d of %d are equal, %d are refused by us alone", same, len(list), refused)
	}
}

// TestPython compares constants with the values of CPython. The table was made
// with ALGOPY_PYTHON=python3 ALGOPY_TABLE=1. ALGOPY_PYTHON alone compares
// ALGOPY_CASES new ones from ALGOPY_SEED.
func TestPython(t *testing.T) {
	program := os.Getenv("ALGOPY_PYTHON")
	if program == "" {
		var all []answer
		f, err := os.Open(table)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		for lines := bufio.NewScanner(f); lines.Scan(); {
			var a answer
			if err := json.Unmarshal(lines.Bytes(), &a); err != nil {
				t.Fatal(err)
			}
			all = append(all, a)
		}
		if len(all) < 2000 {
			t.Fatal("only", len(all), "lines")
		}
		compared(t, all)
		return
	}
	seed, _ := strconv.ParseUint(os.Getenv("ALGOPY_SEED"), 10, 64)
	count, err := strconv.Atoi(os.Getenv("ALGOPY_CASES"))
	if err != nil {
		count = 2500
	}
	r, list := pythons{rand.New(rand.NewPCG(seed, 20))}, []string{}
	for range count {
		list = append(list, r.expr())
	}
	all := python(t, program, list)
	if os.Getenv("ALGOPY_TABLE") != "" {
		var out bytes.Buffer
		w := json.NewEncoder(&out)
		w.SetEscapeHTML(false)
		for _, a := range all {
			if err := w.Encode(a); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(table, out.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	compared(t, all)
}
