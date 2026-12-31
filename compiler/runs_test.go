package compiler

import (
	"crypto/sha512"
	"encoding/binary"
	"encoding/hex"
	"math/big"
	"math/bits"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// This file runs small programs, so that the tests of the compiler can compare
// what a form calculates with Go. It has the instructions that these programs
// need. The ledger tests in m1 run the same forms on the reference node.
// State, fields and inner transactions are in ledger_test.go.

type machine struct {
	t      *testing.T
	code   [][]string
	labels map[string]int
	args   []string
	stack  []any // uint64 or string
	slots  [256]any
	ints   []uint64
	texts  []string
	logs   []string
	calls  []int
	cost   int
	widest int // operand of the byte math
	signed map[string]bool
	chain  // see ledger_test.go
}

// stopped ends a program. A failed one did not reach its end.
type stopped struct{ ok, failed bool }

// assembled reads the listing of a build.
func assembled(t *testing.T, a *Artifact) *machine { return listed(t, a.Files["approval.teal"]) }

func listed(t *testing.T, text []byte) *machine {
	m := &machine{t: t, labels: map[string]int{}, widest: 64}
	for line := range strings.Lines(string(text)) {
		line, _, _ = strings.Cut(line, "//")
		words := strings.Fields(line)
		switch {
		case len(words) == 0 || words[0] == "#pragma":
			if len(words) == 3 && words[1] == "version" && words[2] != "13" {
				m.widest = 4096
			}
		case len(words) == 1 && strings.HasSuffix(words[0], ":"):
			m.labels[strings.TrimSuffix(words[0], ":")] = len(m.code)
		default:
			m.code = append(m.code, words)
		}
	}
	return m
}

// call runs the program with application arguments. A failure gives no logs.
func (m *machine) call(args ...string) (logs []string, ok bool) {
	m.args, m.stack, m.logs, m.calls, m.cost, m.failed = args, nil, nil, nil, 0, false
	for i := range m.slots {
		m.slots[i] = uint64(0)
	}
	defer func() {
		switch r := recover().(type) {
		case nil:
		case stopped:
			m.failed = r.failed
			if ok = r.ok; ok {
				logs = m.logs
			}
		default:
			panic(r)
		}
	}()
	for at := 0; ; at++ {
		m.cost++
		if m.cost > 100_000 || at >= len(m.code) {
			m.t.Fatal("the program does not end")
		}
		if to := m.step(m.code[at], at); to != "" {
			next, known := m.labels[to]
			if !known {
				next, _ = strconv.Atoi(to)
			}
			at = next - 1
		}
	}
}

func (m *machine) push(vs ...any) { m.stack = append(m.stack, vs...) }

func (m *machine) pop() any {
	if len(m.stack) == 0 {
		m.t.Fatal("empty stack")
	}
	v := m.stack[len(m.stack)-1]
	m.stack = m.stack[:len(m.stack)-1]
	return v
}

func (m *machine) word() uint64 {
	n, ok := m.pop().(uint64)
	if !ok {
		m.t.Fatal("want a uint64")
	}
	return n
}

func (m *machine) text() string {
	s, ok := m.pop().(string)
	if !ok {
		m.t.Fatal("want bytes")
	}
	return s
}

func (m *machine) number(most int) *big.Int {
	s := m.text()
	must(len(s) <= most)
	return new(big.Int).SetBytes([]byte(s))
}

func must(ok bool) {
	if !ok {
		panic(stopped{failed: true})
	}
}

func flag(on bool) uint64 {
	if on {
		return 1
	}
	return 0
}

func cutOf(s string, from, n uint64) string {
	must(from <= uint64(len(s)) && n <= uint64(len(s))-from)
	return s[from : from+n]
}

func (m *machine) literal(s string) any {
	if data, ok := strings.CutPrefix(s, "0x"); ok {
		raw, err := hex.DecodeString(data)
		if err != nil {
			m.t.Fatal(err)
		}
		return string(raw)
	}
	n, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		m.t.Fatal(err)
	}
	return n
}

// step runs one instruction and names the place of the next one after a jump.
func (m *machine) step(in []string, at int) string {
	op, imm := in[0], in[1:]
	index := func(i int) int { n, _ := strconv.Atoi(imm[i]); return n }
	compare := func(op string, order int) uint64 {
		return flag(map[string]bool{"<": order < 0, "<=": order <= 0, ">": order > 0, ">=": order >= 0, "==": order == 0, "!=": order != 0}[op])
	}
	top := len(m.stack) - 1
	switch op {
	case "intcblock":
		m.ints = nil
		for _, s := range imm {
			m.ints = append(m.ints, m.literal(s).(uint64))
		}
	case "bytecblock":
		m.texts = nil
		for _, s := range imm {
			m.texts = append(m.texts, m.literal(s).(string))
		}
	case "intc_0", "intc_1", "intc_2", "intc_3":
		m.push(m.ints[op[5]-'0'])
	case "bytec_0", "bytec_1", "bytec_2", "bytec_3":
		m.push(m.texts[op[6]-'0'])
	case "intc":
		m.push(m.ints[index(0)])
	case "bytec":
		m.push(m.texts[index(0)])
	case "pushint", "pushbytes", "pushints", "pushbytess":
		for _, s := range imm {
			m.push(m.literal(s))
		}
	case "txn", "global":
		m.push(m.named(op, imm[0], len(m.args)))
	case "txna":
		must(index(1) < len(m.args))
		m.push(m.args[index(1)])
	case "load":
		m.push(m.slots[index(0)])
	case "store":
		m.slots[index(0)] = m.pop()
	case "dup":
		m.push(m.stack[top])
	case "dup2":
		m.push(m.stack[top-1], m.stack[top])
	case "dupn":
		for range index(0) {
			m.push(m.stack[top])
		}
	case "pop":
		m.pop()
	case "popn":
		m.stack = m.stack[:len(m.stack)-index(0)]
	case "dig":
		m.push(m.stack[top-index(0)])
	case "bury":
		m.stack[top-index(0)] = m.stack[top]
		m.pop()
	case "swap":
		m.stack[top], m.stack[top-1] = m.stack[top-1], m.stack[top]
	case "cover":
		v := m.pop()
		m.stack = slices.Insert(m.stack, top-index(0), v)
	case "uncover":
		v := m.stack[top-index(0)]
		m.stack = append(slices.Delete(m.stack, top-index(0), top-index(0)+1), v)
	case "select":
		on, b, a := m.word(), m.pop(), m.pop()
		if on == 0 {
			b = a
		}
		m.push(b)
	case "b":
		return imm[0]
	case "bz", "bnz":
		if (m.word() == 0) == (op == "bz") {
			return imm[0]
		}
	case "callsub":
		m.calls = append(m.calls, at+1)
		return imm[0]
	case "retsub":
		to := m.calls[len(m.calls)-1]
		m.calls = m.calls[:len(m.calls)-1]
		return strconv.Itoa(to)
	case "switch":
		if n := m.word(); n < uint64(len(imm)) {
			return imm[n]
		}
	case "match":
		v := m.pop()
		cases := slices.Clone(m.stack[len(m.stack)-len(imm):])
		m.stack = m.stack[:len(m.stack)-len(imm)]
		if i := slices.Index(cases, v); i >= 0 {
			return imm[i]
		}
	case "assert":
		must(m.word() != 0)
	case "err":
		must(false)
	case "return":
		panic(stopped{ok: m.word() != 0})
	case "log":
		m.logs = append(m.logs, m.text())
	case "len":
		m.push(uint64(len(m.text())))
	case "itob":
		m.push(string(binary.BigEndian.AppendUint64(nil, m.word())))
	case "btoi":
		m.push(m.number(8).Uint64())
	case "concat":
		y, x := m.text(), m.text()
		must(len(x)+len(y) <= 4096)
		m.push(x + y)
	case "bzero":
		n := m.word()
		must(n <= 4096)
		m.push(strings.Repeat("\x00", int(n)))
	case "extract":
		s, from, n := m.text(), uint64(index(0)), uint64(index(1))
		if n == 0 {
			must(from <= uint64(len(s)))
			n = uint64(len(s)) - from
		}
		m.push(cutOf(s, from, n))
	case "extract3":
		n, from, s := m.word(), m.word(), m.text()
		m.push(cutOf(s, from, n))
	case "substring":
		s := m.text()
		must(index(0) <= index(1))
		m.push(cutOf(s, uint64(index(0)), uint64(index(1)-index(0))))
	case "substring3":
		to, from, s := m.word(), m.word(), m.text()
		must(from <= to)
		m.push(cutOf(s, from, to-from))
	case "extract_uint16", "extract_uint32", "extract_uint64":
		size, _ := strconv.Atoi(op[len("extract_uint"):])
		from, s := m.word(), m.text()
		m.push(new(big.Int).SetBytes([]byte(cutOf(s, from, uint64(size/8)))).Uint64())
	case "replace2", "replace3":
		part, from := m.text(), uint64(0)
		if op == "replace2" {
			from = uint64(index(0))
		} else {
			from = m.word()
		}
		s := m.text()
		cutOf(s, from, uint64(len(part)))
		m.push(s[:from] + part + s[from+uint64(len(part)):])
	case "getbyte":
		from, s := m.word(), m.text()
		m.push(uint64(cutOf(s, from, 1)[0]))
	case "setbyte":
		v, from, s := m.word(), m.word(), []byte(m.text())
		cutOf(string(s), from, 1)
		must(v < 256)
		s[from] = byte(v)
		m.push(string(s))
	case "getbit":
		from := m.word()
		if s, ok := m.stack[len(m.stack)-1].(string); ok {
			m.pop()
			m.push(uint64(cutOf(s, from/8, 1)[0] >> (7 - from%8) & 1))
		} else {
			must(from < 64)
			m.push(m.word() >> from & 1)
		}
	case "setbit":
		v, from := m.word(), m.word()
		must(v < 2)
		if s, ok := m.stack[len(m.stack)-1].(string); ok {
			m.pop()
			cutOf(s, from/8, 1)
			raw, bit := []byte(s), byte(1)<<(7-from%8)
			raw[from/8] = raw[from/8]&^bit | byte(v)*bit
			m.push(string(raw))
		} else {
			must(from < 64)
			m.push(m.word()&^(1<<from) | v<<from)
		}
	case "bitlen":
		if s, ok := m.stack[len(m.stack)-1].(string); ok {
			m.pop()
			m.push(uint64(new(big.Int).SetBytes([]byte(s)).BitLen()))
		} else {
			m.push(uint64(bits.Len64(m.word())))
		}
	case "!":
		m.push(flag(m.word() == 0))
	case "~":
		m.push(^m.word())
	case "&&":
		y, x := m.word(), m.word()
		m.push(flag(x != 0 && y != 0))
	case "||":
		y, x := m.word(), m.word()
		m.push(flag(x != 0 || y != 0))
	case "==", "!=":
		y, x := m.pop(), m.pop()
		m.push(flag((x == y) == (op == "==")))
	case "<", "<=", ">", ">=":
		y, x := m.word(), m.word()
		m.push(compare(op, new(big.Int).SetUint64(x).Cmp(new(big.Int).SetUint64(y))))
	case "+", "-", "*", "/", "%", "&", "|", "^", "shl", "shr":
		y, x := m.word(), m.word()
		var hi uint64
		switch op {
		case "+":
			x, hi = bits.Add64(x, y, 0)
		case "-":
			x, hi = bits.Sub64(x, y, 0)
		case "*":
			hi, x = bits.Mul64(x, y)
		case "/":
			must(y != 0)
			x /= y
		case "%":
			must(y != 0)
			x %= y
		case "&":
			x &= y
		case "|":
			x |= y
		case "^":
			x ^= y
		case "shl":
			must(y < 64)
			x <<= y
		case "shr":
			must(y < 64)
			x >>= y
		}
		must(hi == 0)
		m.push(x)
	case "addw", "mulw":
		y, x := m.word(), m.word()
		hi, lo := bits.Mul64(x, y)
		if op == "addw" {
			lo, hi = bits.Add64(x, y, 0)
		}
		m.push(hi, lo)
	case "b+", "b-", "b*", "b/", "b%":
		y, x := m.number(m.widest), m.number(m.widest)
		switch op {
		case "b+":
			x.Add(x, y)
		case "b-":
			x.Sub(x, y)
		case "b*":
			x.Mul(x, y)
		case "b/":
			must(y.Sign() != 0)
			x.Quo(x, y)
		case "b%":
			must(y.Sign() != 0)
			x.Rem(x, y)
		}
		must(x.Sign() >= 0)
		m.push(string(x.Bytes()))
	case "b<", "b<=", "b>", "b>=", "b==", "b!=":
		y, x := m.number(m.widest), m.number(m.widest)
		m.push(compare(op[1:], x.Cmp(y)))
	case "b&", "b|", "b^":
		y, x := m.text(), m.text()
		n := max(len(x), len(y))
		out := make([]byte, n)
		for i := range out {
			var p, q byte
			if j := i - n + len(x); j >= 0 {
				p = x[j]
			}
			if j := i - n + len(y); j >= 0 {
				q = y[j]
			}
			out[i] = map[string]byte{"b&": p & q, "b|": p | q, "b^": p ^ q}[op]
		}
		m.push(string(out))
	case "b~":
		raw := []byte(m.text())
		for i := range raw {
			raw[i] = ^raw[i]
		}
		m.push(string(raw))
	case "sha512_256":
		sum := sha512.Sum512_256([]byte(m.text()))
		m.push(string(sum[:]))
	case "arg_0", "arg_1", "arg_2", "arg_3":
		m.push(m.args[op[4]-'0'])
	case "arg":
		m.push(m.args[index(0)])
	case "ed25519verify": // of what the holder has signed, whatever the signature is
		m.pop()
		m.pop()
		m.push(flag(m.signed[m.text()]))
	default:
		if !m.onChain(op, imm) {
			m.t.Fatalf("no instruction %s", strings.Join(in, " "))
		}
	}
	return ""
}

// selectorOf is the first argument of a call of a method.
func selectorOf(signature string) string {
	sum := sha512.Sum512_256([]byte(signature))
	return string(sum[:4])
}
