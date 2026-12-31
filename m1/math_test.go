//go:build goavm_m0

package logic

import (
	"bytes"
	"math/big"
	"math/bits"
	"math/rand"
	"testing"
)

const top = ^uint64(0)

func join(hi, lo uint64) *big.Int {
	n := new(big.Int).Lsh(new(big.Int).SetUint64(hi), 64)
	return n.Or(n, new(big.Int).SetUint64(lo))
}

// split returns the two low words and whether nothing was lost.
func split(n *big.Int) (hi, lo uint64, ok bool) {
	b := n.FillBytes(make([]byte, 1040)) // the largest power tried has 8,192 bits
	x := func(at int) uint64 { return new(big.Int).SetBytes(b[at : at+8]).Uint64() }
	return x(1024), x(1032), n.BitLen() <= 128
}

func wordModel(op, a, b, c, d uint64) (out [4]uint64, ok bool) {
	n := func(x uint64) *big.Int { return new(big.Int).SetUint64(x) }
	bit := func(x uint64) (uint64, bool) { return (a >> (b & 63)) & 1, b < 64 && x < 2 }
	switch op {
	case 0:
		out[0], out[1], ok = split(new(big.Int).Mul(n(a), n(b)))
	case 1:
		out[0], out[1], ok = split(new(big.Int).Add(n(a), n(b)))
	case 2:
		if c != 0 {
			q := new(big.Int).Quo(join(a, b), n(c))
			_, out[0], _ = split(q)
			ok = q.IsUint64()
		}
	case 3:
		if c|d != 0 {
			q, r := new(big.Int).QuoRem(join(a, b), join(c, d), new(big.Int))
			out[0], out[1], _ = split(q)
			out[2], out[3], ok = split(r)
		}
	case 4, 5:
		if a|b == 0 || a > 1 && b > 128 {
			return
		}
		if a <= 1 {
			b = min(b, 1)
		}
		p := new(big.Int).Exp(n(a), n(b), nil)
		hi, lo, fits := split(p)
		if op == 4 {
			return [4]uint64{lo}, fits && hi == 0
		}
		return [4]uint64{hi, lo}, fits
	case 6:
		return [4]uint64{new(big.Int).Sqrt(n(a)).Uint64(), uint64(bits.Len64(a))}, true
	case 7:
		return [4]uint64{a + b, a - b, a * b}, true
	case 8, 10:
		if c != 0 {
			q := new(big.Int).Mul(n(a), n(b))
			q.Quo(q, n(c))
			_, out[0], _ = split(q)
			ok = q.IsUint64()
		}
	case 9:
		out[0], ok = bit(c)
		out[1] = a&^(1<<(b&63)) | c<<(b&63)
	}
	return
}

func TestM1Math(t *testing.T) {
	fixture(t, "math", func(w *world, c *compiled) {
		w.ends(c, "approve", "", w.create(0, 0, 0, 0, ""))
		sel := method("words(uint64,uint64,uint64,uint64,uint64)(uint64,uint64,uint64,uint64)")
		cases := [][4]uint64{{0, 0, 0, 0}, {1, 0, 1, 0}, {0, 1, 0, 1}, {top, top, top, top}, {top, top, 1, 0}, {top, 1, 2, 5}, {1, top, 1, 1}, {5, top, 5, 0}, {5, top, 6, 0},
			{2, 63, 1, 0}, {2, 64, 0, 0}, {2, 127, 1, 9}, {2, 128, 3, 9}, {3, 40, 7, 7}, {3, 41, 7, 7}, {3, 80, 0, 1}, {3, 81, 0, 1}, {1 << 32, 1 << 32, 1, 0}, {top, 0, 1, 0}, {1<<32 - 1, 63, 0, 0}, {7, 63, 1, 0}, {0, top, 1, 0}}
		rng := rand.New(rand.NewSource(48))
		for range 8 {
			v := [4]uint64{}
			for i := range v {
				v[i] = rng.Uint64() >> rng.Intn(64)
			}
			cases = append(cases, v)
		}
		approved, trapped := 0, 0
		for op := range uint64(11) {
			for _, v := range cases {
				call := w.app(1, sel, word(op), word(v[0]), word(v[1]), word(v[2]), word(v[3]))
				out, ok := wordModel(op, v[0], v[1], v[2], v[3])
				if !ok {
					trapped++
					w.ends(c, "trap", "", call)
					continue
				}
				approved++
				want := []string{ret(t, "(uint64,uint64,uint64,uint64)", []any{out[0], out[1], out[2], out[3]})}
				if op == 10 {
					want = append([]string{string(word(v[0])), string(word(v[1])), string(word(v[2]))}, want...)
				}
				sameLogs(t, w.ends(c, "approve", "", call), want...)
			}
		}
		t.Logf("%d approved, %d trapped", approved, trapped)
	})
}

func TestM1ByteMath(t *testing.T) {
	fixture(t, "math", func(w *world, c *compiled) {
		w.ends(c, "approve", "", w.create(0, 0, 0, 0, ""))
		sel := method("strings(uint64,byte[],byte[],uint64,uint64)byte[]")
		each := func(x, y []byte, f func(a, b byte) byte) []byte {
			n := max(len(x), len(y))
			x, y = append(make([]byte, n-len(x)), x...), append(make([]byte, n-len(y)), y...)
			for i := range x {
				x[i] = f(x[i], y[i])
			}
			return x
		}
		model := func(op uint64, x, y []byte, i, v uint64) ([]byte, bool) {
			x = bytes.Clone(x)
			in := i < uint64(len(x))*8
			switch op {
			case 0:
				return each(x, y, func(a, b byte) byte { return a & b }), true
			case 1:
				return each(x, y, func(a, b byte) byte { return a | b }), true
			case 2:
				return each(x, y, func(a, b byte) byte { return a ^ b }), true
			case 3:
				return each(x, nil, func(a, _ byte) byte { return ^a }), true
			case 4:
				return make([]byte, min(i, 5000)), i <= 1018 // the log limit less prefix and count
			case 5:
				if i >= uint64(len(x)) || v > 255 {
					return nil, false
				}
				x[i] = byte(v)
				return x, true
			case 6:
				if !in || v > 1 {
					return nil, false
				}
				x[i/8] = x[i/8]&^(0x80>>(i%8)) | byte(v)<<(7-i%8)
				return x, true
			case 7:
				if !in {
					return nil, false
				}
				return word(uint64(x[i/8]>>(7-i%8)) & 1), true
			}
			return word(uint64(new(big.Int).SetBytes(x).BitLen())), true
		}
		for op := range uint64(9) {
			for _, v := range []struct {
				x, y string
				i, v uint64
			}{{"", "", 0, 0}, {"\x0f\xf0\xaa", "\xff", 0, 1}, {"\x00\x01", "\x80\x00\x01", 15, 0}, {"\x80\xff", "\x7f\x00", 1, 255}, {"\x80\xff", "\x7f\x00", 1, 256}, {"\x01\x02", "", 16, 1}, {"\x01\x02", "", 2, 1}, {"\x01", "\x01", 1018, 1}, {"\x01", "", 4097, 2}, {"\x01", "", top, 1}} {
				call := w.app(1, sel, word(op), encode(t, "string", v.x), encode(t, "string", v.y), word(v.i), word(v.v))
				if out, ok := model(op, []byte(v.x), []byte(v.y), v.i, v.v); ok {
					sameLogs(t, w.ends(c, "approve", "", call), ret(t, "string", string(out)))
				} else {
					w.ends(c, "trap", "", call)
				}
			}
		}
	})
}
