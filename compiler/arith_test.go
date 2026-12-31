package compiler

import (
	"fmt"
	"math/big"
	"math/rand/v2"
	"strings"
	"testing"
)

// widths has a type of each kind: in a word, in the bytes of one and beyond.
var widths = []int{8, 16, 24, 32, 56, 64, 72, 128, 136, 256, 512}

// calculations are expressions over two values of one type, with the function that Go
// has for them. The result nil is a failure. Its last value is one that does not
// fit, also in between.
var calculations = []struct {
	src  string
	eval func(c *exact, x, y *big.Int) *big.Int
}{
	{"x + y", func(c *exact, x, y *big.Int) *big.Int { return c.add(x, y) }},
	{"x - y", func(c *exact, x, y *big.Int) *big.Int { return c.sub(x, y) }},
	{"x * y", func(c *exact, x, y *big.Int) *big.Int { return c.mul(x, y) }},
	{"x / y", func(c *exact, x, y *big.Int) *big.Int { return c.quo(x, y) }},
	{"x % y", func(c *exact, x, y *big.Int) *big.Int { return c.rem(x, y) }},
	{"x & y", func(c *exact, x, y *big.Int) *big.Int { return new(big.Int).And(x, y) }},
	{"x | y", func(c *exact, x, y *big.Int) *big.Int { return new(big.Int).Or(x, y) }},
	{"x ^ y", func(c *exact, x, y *big.Int) *big.Int { return new(big.Int).Xor(x, y) }},
	{"x &^ y", func(c *exact, x, y *big.Int) *big.Int { return new(big.Int).AndNot(x, y) }},
	{"^x", func(c *exact, x, y *big.Int) *big.Int { return new(big.Int).Xor(x, ones(c.bits)) }},
	{"x << 3 | y >> 5", func(c *exact, x, y *big.Int) *big.Int {
		x = new(big.Int).And(new(big.Int).Lsh(x, 3), ones(c.bits))
		return x.Or(x, new(big.Int).Rsh(y, 5))
	}},
	{"x + 1", func(c *exact, x, y *big.Int) *big.Int { return c.add(x, num(1)) }},
	{"x - 1", func(c *exact, x, y *big.Int) *big.Int { return c.sub(x, num(1)) }},
	{"200 - x + (1+2*3)*y", func(c *exact, x, y *big.Int) *big.Int { return c.add(c.sub(num(200), x), c.mul(num(7), y)) }},
	{"x%16*15 + 15 - x/17", func(c *exact, x, y *big.Int) *big.Int {
		return c.sub(c.add(c.mul(c.rem(x, num(16)), num(15)), num(15)), c.quo(x, num(17)))
	}},
	{"x << 3 >> 3 | y%8", func(c *exact, x, y *big.Int) *big.Int {
		x = new(big.Int).And(new(big.Int).Lsh(x, 3), ones(c.bits))
		return x.Or(x.Rsh(x, 3), c.rem(y, num(8)))
	}},
	{"x%16*18", func(c *exact, x, y *big.Int) *big.Int { return c.mul(c.rem(x, num(16)), num(18)) }},
	{"x%16*17", func(c *exact, x, y *big.Int) *big.Int { return c.mul(c.rem(x, num(16)), num(17)) }},
	{"x & 15 * 9 + (y | 1) / 3", func(c *exact, x, y *big.Int) *big.Int {
		return c.add(c.mul(new(big.Int).And(x, num(15)), num(9)), c.quo(new(big.Int).Or(y, num(1)), num(3)))
	}},
	{"(x + y) * x / (y + 1) % 100", func(c *exact, x, y *big.Int) *big.Int {
		return c.rem(c.quo(c.mul(c.add(x, y), x), c.add(y, num(1))), num(100))
	}},
	{"x>>1 + y>>1 + 1", func(c *exact, x, y *big.Int) *big.Int {
		return c.add(c.add(new(big.Int).Rsh(x, 1), new(big.Int).Rsh(y, 1)), num(1))
	}},
}

func num(x int64) *big.Int { return big.NewInt(x) }

func ones(bits int) *big.Int {
	v := new(big.Int).Lsh(num(1), uint(bits))
	return v.Sub(v, num(1))
}

// exact calculates like a type of so many bits. A result that does not fit is nil.
type exact struct{ bits int }

func (c *exact) fit(v *big.Int) *big.Int {
	if v.Sign() < 0 || v.BitLen() > c.bits {
		return nil
	}
	return v
}

func (c *exact) do(x, y *big.Int, f func(z, x, y *big.Int) *big.Int) *big.Int {
	if x == nil || y == nil {
		return nil
	}
	return c.fit(f(new(big.Int), x, y))
}

func (c *exact) add(x, y *big.Int) *big.Int { return c.do(x, y, (*big.Int).Add) }
func (c *exact) sub(x, y *big.Int) *big.Int { return c.do(x, y, (*big.Int).Sub) }
func (c *exact) mul(x, y *big.Int) *big.Int { return c.do(x, y, (*big.Int).Mul) }

func (c *exact) quo(x, y *big.Int) *big.Int {
	if y == nil || y.Sign() == 0 {
		return nil
	}
	return c.do(x, y, (*big.Int).Quo)
}

func (c *exact) rem(x, y *big.Int) *big.Int {
	if y == nil || y.Sign() == 0 {
		return nil
	}
	return c.do(x, y, (*big.Int).Rem)
}

// ofGo checks the model with the operators of Go itself, where Go has them.
func ofGo[T uint8 | uint16 | uint32 | uint64](t *testing.T, op string, x, y T, want *big.Int) {
	t.Helper()
	var got T
	switch op {
	case "x + y":
		got = x + y
	case "x - y":
		got = x - y
	case "x * y":
		got = x * y
	case "x / y":
		if y > 0 {
			got = x / y
		}
	case "x % y":
		if y > 0 {
			got = x % y
		}
	case "x & y":
		got = x & y
	case "x | y":
		got = x | y
	case "x ^ y":
		got = x ^ y
	case "x &^ y":
		got = x &^ y
	case "^x":
		got = ^x
	case "x << 3 | y >> 5":
		got = x<<3 | y>>5
	case "x << 3 >> 3 | y%8":
		got = x<<3>>3 | y%8
	case "x>>1 + y>>1 + 1":
		got = x>>1 + y>>1 + 1
	case "x & 15 * 9 + (y | 1) / 3":
		got = x&15*9 + (y|1)/3
	case "x%16*15 + 15 - x/17":
		got = x%16*15 + 15 - x/17
	case "200 - x + (1+2*3)*y":
		got = 200 - x + (1+2*3)*y
	default:
		return
	}
	if want != nil && want.Uint64() != uint64(got) {
		t.Errorf("Go: %s of %d and %d is %d, not %s", op, x, y, got, want)
	}
}

// Every operator gives on every width what Go gives, or fails if the result does
// not fit.
func TestArithmeticAsInGo(t *testing.T) {
	r := rand.New(rand.NewPCG(262, 6))
	for _, bits := range widths {
		c, size := &exact{bits}, max(bits, 8)/8
		var body strings.Builder
		for i, s := range calculations {
			fmt.Fprintf(&body, "case %d: Log(Encode(%s))\n", i, s.src)
		}
		src := fmt.Sprintf(head+"//tealgo:method\nfunc Run(op uint64, x, y uint%d) {\nswitch op {\n%s}\n}\n%s", bits, &body, tail)
		var programs []*machine
		for _, o := range levels {
			a, err := BuildWith("p.go", []byte(src), o)
			if err != nil {
				t.Fatalf("uint%d, AVM %d, plain %v: %v", bits, o.AVM, o.Plain, err)
			}
			programs = append(programs, assembled(t, a))
		}
		edges := []*big.Int{num(0), num(1), num(2), num(15), num(16), num(200), ones(bits), new(big.Int).Rsh(ones(bits), 1), new(big.Int).Sub(ones(bits), num(1)), ones(bits / 2), new(big.Int).Add(ones(bits/2), num(1))}
		var pairs [][2]*big.Int
		for _, x := range edges {
			for _, y := range edges {
				pairs = append(pairs, [2]*big.Int{x, y})
			}
		}
		for range 60 {
			var p [2]*big.Int
			for i := range p {
				raw := make([]byte, 1+r.IntN(size))
				for j := range raw {
					raw[j] = byte(r.Uint32())
				}
				p[i] = new(big.Int).SetBytes(raw)
			}
			pairs = append(pairs, p)
		}
		fails, fits := 0, 0
		for i, s := range calculations {
			for _, p := range pairs {
				x, y := p[0], p[1]
				want := s.eval(c, x, y)
				switch bits {
				case 8:
					ofGo(t, s.src, uint8(x.Uint64()), uint8(y.Uint64()), want)
				case 16:
					ofGo(t, s.src, uint16(x.Uint64()), uint16(y.Uint64()), want)
				case 32:
					ofGo(t, s.src, uint32(x.Uint64()), uint32(y.Uint64()), want)
				case 64:
					ofGo(t, s.src, x.Uint64(), y.Uint64(), want)
				}
				for j, m := range programs {
					logs, ok := m.call(selectorOf(fmt.Sprintf("run(uint64,uint%d,uint%d)void", bits, bits)), string(num(int64(i)).FillBytes(make([]byte, 8))),
						string(x.FillBytes(make([]byte, size))), string(y.FillBytes(make([]byte, size))))
					switch {
					case want == nil && ok:
						t.Errorf("uint%d, %+v: %s of %s and %s gives %x and has to fail", bits, levels[j], s.src, x, y, logs)
					case want != nil && !ok:
						t.Errorf("uint%d, %+v: %s of %s and %s fails, want %s", bits, levels[j], s.src, x, y, want)
					case want != nil && (len(logs) != 1 || logs[0] != string(want.FillBytes(make([]byte, size)))):
						t.Errorf("uint%d, %+v: %s of %s and %s gives %x, want %s", bits, levels[j], s.src, x, y, logs, want)
					}
				}
				if fits++; want == nil {
					fails++
				}
			}
		}
		if t.Failed() {
			t.FailNow()
		}
		if fails < 100 || fits-fails < 1000 {
			t.Errorf("uint%d: %d of %d fail", bits, fails, fits)
		}
	}
}

// A count from the width of the type on fails the call. Below it the result is
// the one of Go. Counts that the types keep below the width have no test.
func TestShiftsAsInGo(t *testing.T) {
	for _, bits := range widths {
		if bits > 256 {
			continue
		}
		call := runs(t, "", fmt.Sprintf("x uint%d, n uint64, k uint8", bits), "Log(Encode(x << n))\nLog(Encode(x >> n))\nLog(Encode(x << k))\nLog(Encode(x >> k))\nx <<= n / 2\nx >>= k / 2\nLog(Encode(x))\nLog(Encode(x << (n % 8) >> (k & 7)))",
			fmt.Sprintf("run(uint%d,uint64,uint8)void", bits))
		one := num(1)
		for _, x := range []*big.Int{num(0), one, num(0xa5), ones(bits), new(big.Int).Rsh(ones(bits), 1), new(big.Int).Div(ones(bits), num(3))} {
			wire := func(v *big.Int) string { return string(v.FillBytes(make([]byte, bits/8))) }
			for _, n := range []uint64{0, 1, 7, 8, 9, uint64(bits) - 1, uint64(bits), uint64(bits) + 1, 63, 64, 65, 255} {
				left := func(v *big.Int, by uint64) *big.Int {
					v = new(big.Int).Lsh(v, uint(by))
					return v.And(v, ones(bits))
				}
				right := func(v *big.Int, by uint64) *big.Int { return new(big.Int).Rsh(v, uint(by)) }
				a, b := left(x, n), right(x, n)
				if v := x.Uint64(); bits == 8 && (a.Uint64() != uint64(uint8(v)<<n) || b.Uint64() != uint64(uint8(v)>>n)) || bits == 32 && (a.Uint64() != uint64(uint32(v)<<n) || b.Uint64() != uint64(uint32(v)>>n)) {
					t.Fatal("the model is not Go", bits, x, n)
				}
				y := right(left(x, n/2), n/2)
				var want []string
				if n < uint64(bits) {
					want = []string{wire(a), wire(b), wire(a), wire(b), wire(y), wire(right(left(y, n%8), n&7))}
				}
				logs, ok := call(wire(x), bigEndian(n), string([]byte{byte(n)}))
				logged(t, fmt.Sprintf("uint%d %s by %d", bits, x, n), want, logs, ok)
			}
		}
	}
	// Alone a count of 2^64 - 1 must not come round.
	call := runs(t, "", "x uint8, n uint64", "Log(Encode(x << n))", "run(uint8,uint64)void")
	for _, n := range []uint64{1<<64 - 1, 1<<64 - 56, 1<<64 - 57, 8} {
		logs, ok := call("\x01", bigEndian(n))
		logged(t, fmt.Sprint(n), nil, logs, ok)
	}
}

// Only a count that can reach the width of a short type costs a test.
func TestShiftWithoutTest(t *testing.T) {
	size := func(body string) int {
		a, err := BuildWith("p.go", []byte(head+"//tealgo:method\nfunc Run(x uint8, n uint64) uint8 { return "+body+" }\n"+tail), Options{AVM: 13})
		if err != nil {
			t.Fatal(err)
		}
		return strings.Count(string(a.Files["approval.teal"]), "\n")
	}
	for _, op := range []string{"<<", ">>"} {
		if with, without := size("x "+op+" (n % 9)"), size("x "+op+" (n % 8)"); with <= without {
			t.Error(op, with, without)
		}
	}
}
