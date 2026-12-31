//go:build goavm_m0

package logic

import (
	"bytes"
	"math/big"

	"golang.org/x/crypto/sha3"
)

// This file computes what the specialized operations must answer, from their
// published definitions and with math/big only. The node uses other libraries.

func bigOf(s string) *big.Int {
	n, ok := new(big.Int).SetString(s, 0)
	if !ok {
		panic(s)
	}
	return n
}

// el is an element c0 + c1*u of a quadratic field with u*u = -1. The base
// field is the part with c1 = 0.
type el [2]*big.Int

func small(a, b int64) el { return el{big.NewInt(a), big.NewInt(b)} }

// group is a set of points of y*y = x*x*x + b.
type group struct {
	p, r *big.Int
	b    el
	size int // bytes of one number
	deg  int // numbers in one coordinate
}

func (g *group) mod(a, b *big.Int) el { return el{a.Mod(a, g.p), b.Mod(b, g.p)} }
func (g *group) plus(a, b el) el {
	return g.mod(new(big.Int).Add(a[0], b[0]), new(big.Int).Add(a[1], b[1]))
}
func (g *group) minus(a, b el) el {
	return g.mod(new(big.Int).Sub(a[0], b[0]), new(big.Int).Sub(a[1], b[1]))
}
func (g *group) times(a, b el) el {
	m := func(x, y *big.Int) *big.Int { return new(big.Int).Mul(x, y) }
	return g.mod(new(big.Int).Sub(m(a[0], b[0]), m(a[1], b[1])), new(big.Int).Add(m(a[0], b[1]), m(a[1], b[0])))
}
func (g *group) inverse(a el) el { // of zero is zero
	n := new(big.Int).Add(new(big.Int).Mul(a[0], a[0]), new(big.Int).Mul(a[1], a[1]))
	if n.Mod(n, g.p).Sign() == 0 {
		return small(0, 0)
	}
	n.ModInverse(n, g.p)
	return g.times(el{a[0], new(big.Int).Neg(a[1])}, el{n, new(big.Int)})
}
func (g *group) power(a el, n *big.Int) el {
	out := small(1, 0)
	for i := n.BitLen() - 1; i >= 0; i-- {
		if out = g.times(out, out); n.Bit(i) == 1 {
			out = g.times(out, a)
		}
	}
	return out
}
func (e el) equal(o el) bool { return e[0].Cmp(o[0]) == 0 && e[1].Cmp(o[1]) == 0 }
func (e el) zero() bool      { return e[0].Sign() == 0 && e[1].Sign() == 0 }

// root returns a square root in the field of the group.
func (g *group) root(a el) (el, bool) {
	real := func(n *big.Int) (*big.Int, bool) {
		r := new(big.Int).ModSqrt(new(big.Int).Mod(n, g.p), g.p)
		return r, r != nil
	}
	if a[1].Sign() == 0 {
		if r, ok := real(a[0]); ok || g.deg == 1 {
			return el{r, new(big.Int)}, ok
		}
		r, ok := real(new(big.Int).Neg(a[0]))
		return el{new(big.Int), r}, ok
	}
	norm, ok := real(new(big.Int).Add(new(big.Int).Mul(a[0], a[0]), new(big.Int).Mul(a[1], a[1])))
	if !ok {
		return el{}, false
	}
	half := new(big.Int).ModInverse(big.NewInt(2), g.p)
	for _, n := range []*big.Int{new(big.Int).Add(a[0], norm), new(big.Int).Sub(a[0], norm)} {
		if x, ok := real(n.Mul(n, half)); ok && x.Sign() != 0 {
			y := new(big.Int).Mul(a[1], half)
			r := g.mod(x, y.Mul(y, new(big.Int).ModInverse(x, g.p)))
			if g.times(r, r).equal(a) {
				return r, true
			}
		}
	}
	return el{}, false
}

// spot is a point, with nil for the one at infinity.
type spot *[2]el

func (g *group) curve(x el) el { return g.plus(g.times(x, g.times(x, x)), g.b) }

func (g *group) sum(a, b spot) spot {
	switch {
	case a == nil:
		return b
	case b == nil:
		return a
	}
	var slope el
	if !a[0].equal(b[0]) {
		slope = g.times(g.minus(b[1], a[1]), g.inverse(g.minus(b[0], a[0])))
	} else if a[1].equal(b[1]) && !a[1].zero() {
		slope = g.times(g.times(small(3, 0), g.times(a[0], a[0])), g.inverse(g.plus(a[1], a[1])))
	} else {
		return nil
	}
	x := g.minus(g.minus(g.times(slope, slope), a[0]), b[0])
	return &[2]el{x, g.minus(g.times(slope, g.minus(a[0], x)), a[1])}
}

func (g *group) multiple(a spot, n *big.Int) spot {
	var out spot
	for i := n.BitLen() - 1; i >= 0; i-- {
		if out = g.sum(out, out); n.Bit(i) == 1 {
			out = g.sum(out, a)
		}
	}
	return out
}

func (g *group) wire(p spot) []byte {
	out := []byte{}
	for i := range 2 {
		for j := range g.deg {
			n := new(big.Int)
			if p != nil {
				n = p[i][j]
			}
			out = append(out, n.FillBytes(make([]byte, g.size))...)
		}
	}
	return out
}

func (g *group) point(b []byte) spot {
	if bytes.Equal(b, make([]byte, len(b))) {
		return nil
	}
	p := &[2]el{small(0, 0), small(0, 0)}
	for i := range 2 {
		for j := range g.deg {
			p[i][j], b = new(big.Int).SetBytes(b[:g.size]), b[g.size:]
		}
	}
	return p
}

// stray is a point of the curve, most likely outside the subgroup.
func (g *group) stray(from int64) spot {
	for ; ; from++ {
		x := small(from, 0)
		if y, ok := g.root(g.curve(x)); ok {
			return &[2]el{x, y}
		}
	}
}

var (
	bnField, blsField = bigOf("21888242871839275222246405745257275088696311157297823662689037894645226208583"),
		bigOf("0x1a0111ea397fe69a4b1ba7b6434bacd764774b84f38512bf6730d2a0f6b0f6241eabfffeb153ffffb9feffffffffaaab")
	bnOrder, blsOrder = bigOf("21888242871839275222246405745257275088548364400416034343698204186575808495617"),
		bigOf("0x73eda753299d7d483339d80809a1d80553bda402fffe5bfeffffffff00000001")
	groups = func() []*group {
		list := []*group{
			{p: bnField, r: bnOrder, b: small(3, 0), size: 32, deg: 1},
			{p: bnField, r: bnOrder, size: 32, deg: 2},
			{p: blsField, r: blsOrder, b: small(4, 0), size: 48, deg: 1},
			{p: blsField, r: blsOrder, b: small(4, 4), size: 48, deg: 2},
		}
		list[1].b = list[1].times(small(3, 0), list[1].inverse(small(9, 1)))
		return list
	}()
	k1 = &group{p: bigOf("0xfffffffffffffffffffffffffffffffffffffffffffffffffffffffefffffc2f"), r: bigOf("0xfffffffffffffffffffffffffffffffebaaedce6af48a03bbfd25e8cd0364141"),
		b: small(7, 0), size: 32, deg: 1}
	k1Base = k1.point(unhex("79be667ef9dcbbac55a06295ce870b07029bfcdb2dce28d959f2815b16f81798483ada7726a3c4655da4fbfc0e1108a8fd17b448a68554199c47d08ffb10d4b8"))
)

// svdw is the map of RFC 9380, section 6.6.1, for the curves of BN254 with
// Z = 1. For the second group it multiplies into the subgroup as in
// "Faster hashing to G2" by Fuentes-Castañeda, Knapp and Rodríguez-Henríquez.
func svdw(g *group, u el) spot {
	z, zero, one := small(1, 0), small(0, 0), small(1, 0)
	c1 := g.curve(z)
	c2 := g.minus(zero, g.inverse(small(2, 0)))
	odd := func(e el) bool { // sgn0
		if e[0].Sign() == 0 {
			return e[1].Bit(0) == 1
		}
		return e[0].Bit(0) == 1
	}
	c3, _ := g.root(g.minus(zero, g.times(c1, small(3, 0))))
	if odd(c3) {
		c3 = g.minus(zero, c3)
	}
	c4 := g.times(g.minus(zero, g.times(small(4, 0), c1)), g.inverse(small(3, 0)))
	t1 := g.times(g.times(u, u), c1)
	t2, t1 := g.plus(one, t1), g.minus(one, t1)
	t3 := g.inverse(g.times(t1, t2))
	t4 := g.times(g.times(g.times(u, t1), t3), c3)
	x3 := g.times(g.times(t2, t2), t3)
	for _, x := range []el{g.minus(c2, t4), g.plus(c2, t4), g.plus(g.times(g.times(x3, x3), c4), z)} {
		y, ok := g.root(g.curve(x))
		if !ok {
			continue
		}
		if odd(y) != odd(u) {
			y = g.minus(zero, y)
		}
		p := spot(&[2]el{x, y})
		if g.deg == 1 {
			return p
		}
		twist := small(9, 1)
		less := new(big.Int).Sub(g.p, big.NewInt(1))
		kx, ky := g.power(twist, new(big.Int).Div(less, big.NewInt(3))), g.power(twist, new(big.Int).Div(less, big.NewInt(2)))
		psi := func(p spot, n int) spot {
			for range n {
				bar := func(e el) el { return g.minus(el{e[0], new(big.Int)}, el{new(big.Int), e[1]}) }
				p = &[2]el{g.times(bar(p[0]), kx), g.times(bar(p[1]), ky)}
			}
			return p
		}
		q := g.multiple(p, big.NewInt(4965661367192848881))
		return g.sum(g.sum(q, psi(g.multiple(q, big.NewInt(3)), 1)), g.sum(psi(q, 2), psi(p, 3)))
	}
	panic("no root")
}

// recovered is the point (s*R - z*G) / r of SEC 1, section 4.1.6.
func recovered(digest []byte, id int, r, s *big.Int) spot {
	x := new(big.Int).Add(r, new(big.Int).Mul(big.NewInt(int64(id>>1)), k1.r))
	y, ok := k1.root(k1.curve(el{x, new(big.Int)}))
	if x.Cmp(k1.p) >= 0 || !ok {
		return nil
	}
	if y[0].Bit(0) != uint(id&1) {
		y[0].Sub(k1.p, y[0])
	}
	over := new(big.Int).ModInverse(r, k1.r)
	z := new(big.Int).Sub(k1.r, new(big.Int).Mod(new(big.Int).SetBytes(digest), k1.r))
	part := func(n *big.Int) *big.Int { n = new(big.Int).Mul(n, over); return n.Mod(n, k1.r) }
	return k1.sum(k1.multiple(&[2]el{{x, new(big.Int)}, y}, part(s)), k1.multiple(k1Base, part(z)))
}

// constants are the repeated hashes of a seed that both field hashes use.
func constants(seed string) func() *big.Int {
	sum := func(b []byte) []byte { h := sha3.NewLegacyKeccak256(); h.Write(b); return h.Sum(nil) }
	now := sum([]byte(seed))
	return func() *big.Int { now = sum(now); return new(big.Int).SetBytes(now) }
}

func fifth(x, p *big.Int) *big.Int { return new(big.Int).Exp(x, big.NewInt(5), p) }

// mimcOf is Miyaguchi-Preneel over a cipher of rounds (m + key + constant)^5.
func mimcOf(p *big.Int, rounds int, data []byte) []byte {
	h := new(big.Int)
	for ; len(data) > 0; data = data[32:] {
		block, next := new(big.Int).SetBytes(data[:32]), constants("seed")
		m := new(big.Int).Set(block)
		for range rounds {
			m = fifth(m.Add(m, h).Add(m, next()), p)
		}
		h.Add(h, m.Add(m, h)).Add(h, block).Mod(h, p)
	}
	return h.FillBytes(make([]byte, 32))
}

// poseidonOf chains the permutation of eprint 2023/323 with two elements, 6
// full and 50 partial rounds.
func poseidonOf(p *big.Int, seed string, data []byte) []byte {
	h := new(big.Int)
	for ; len(data) > 0; data = data[32:] {
		block, next := new(big.Int).SetBytes(data[:32]), constants(seed)
		a, b := new(big.Int).Set(h), new(big.Int).Set(block)
		mix := func(double int64) { // rows 2 1 and 1 2, or 1 3 inside
			both := new(big.Int).Add(a, b)
			a.Add(a, both).Mod(a, p)
			b.Mul(b, big.NewInt(double)).Add(b, both).Mod(b, p)
		}
		mix(1)
		for i := range 56 {
			a = fifth(a.Add(a, next()), p)
			if i < 3 || i >= 53 {
				b = fifth(b.Add(b, next()), p)
				mix(1)
			} else {
				mix(2)
			}
		}
		h.Add(block, b).Mod(h, p)
	}
	return h.FillBytes(make([]byte, 32))
}

// falconOK verifies a compressed deterministic signature as in the Falcon
// specification, section 3.10, with the fixed salt of the deterministic form.
func falconOK(logn int, key, sig, message []byte) bool {
	const q = 12289
	n := 1 << logn
	if len(sig) < 2 || int(sig[0]) != 0xb0|logn || int(key[0]) != logn {
		return false
	}
	bits := func(b []byte) func(int) int {
		at := 0
		return func(n int) int {
			v := 0
			for range n {
				bit := -1 << 20 // past the end
				if at < 8*len(b) {
					bit = int(b[at/8]>>(7-at%8)) & 1
				}
				v, at = v<<1+bit, at+1
			}
			return v
		}
	}
	h, s2 := make([]int, n), make([]int, n)
	next := bits(key[1:])
	for i := range h {
		if h[i] = next(14); h[i] >= q {
			return false
		}
	}
	next, used := bits(sig[2:]), 0
	for i := range s2 {
		sign, low := next(1), next(7)
		for used += 9; next(1) != 1; used++ {
			if low += 128; low > 2047 || used >= 8*len(sig) {
				return false
			}
		}
		if s2[i] = low; sign == 1 {
			if s2[i] = -low; low == 0 {
				return false
			}
		}
	}
	if rest := 8*(len(sig)-2) - used; rest < 0 || rest > 7 || next(rest) != 0 {
		return false
	}
	shake := sha3.NewShake256()
	salt := append([]byte{sig[1], byte(logn)}, "FALCON_DET"...)
	shake.Write(append(salt, make([]byte, 40-len(salt))...))
	shake.Write(message)
	norm := 0
	c := make([]int, n)
	for i := 0; i < n; {
		var two [2]byte
		shake.Read(two[:])
		if w := int(two[0])<<8 | int(two[1]); w < 5*q {
			c[i], i = w%q, i+1
		}
	}
	for i, a := range s2 { // c - s2*h modulo x^n + 1
		norm += a * a
		for j, b := range h {
			if i+j < n {
				c[i+j] -= a * b % q
			} else {
				c[i+j-n] += a * b % q
			}
		}
	}
	for _, x := range c {
		if x = (x%q + q) % q; x > q/2 {
			x -= q
		}
		norm += x * x
	}
	return norm <= map[int]int{9: 34034726, 10: 70265242}[logn]
}
