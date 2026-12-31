//go:build goavm_m0

package logic

import (
	"math/big"
	"math/rand"
	"strings"
	"testing"

	tx "github.com/algorand/go-algorand/data/transactions"
)

func pow2(n uint) *big.Int { return new(big.Int).Lsh(big.NewInt(1), n) }

func whole(b []byte) *big.Int { return new(big.Int).SetBytes(b) }

func TestM1Numbers(t *testing.T) {
	fixture(t, "numbers", func(w *world, c *compiled) {
		create := w.create(0, 0, 0, 0, "")
		create.ExtraProgramPages = 2
		w.ends(c, "approve", "", create)
		// Idle calls lend budget to the wide operations.
		run := func(outcome string, call tx.Transaction, want ...string) {
			t.Helper()
			lend := w.app(2, method("scale(uint256,uint256,uint256)uint256"), whole([]byte{1}).FillBytes(make([]byte, 32)), make([]byte, 32), whole([]byte{1}).FillBytes(make([]byte, 32)))
			r := w.ends(c, outcome, "", call, lend)
			if outcome == "approve" {
				sameLogs(t, r, want...)
			}
		}
		rng := rand.New(rand.NewSource(56))
		kinds := "(byte,uint8,uint16,uint32,uint64,uint128,uint256,uint512)"
		widths := []int{1, 1, 2, 4, 8, 16, 32, 64}
		echo := method("echo" + kinds + kinds)
		for round := range 6 {
			var args [][]byte
			out := "\x15\x1f\x7c\x75"
			for _, n := range widths {
				b := make([]byte, n)
				switch round {
				case 0:
				case 1:
					for i := range b {
						b[i] = 255
					}
				default:
					rng.Read(b)
				}
				args, out = append(args, b), out+string(b)
			}
			run("approve", w.app(1, echo, args...), out)
			for i := range widths { // one byte less or more must trap
				short, long := append([][]byte(nil), args...), append([][]byte(nil), args...)
				short[i], long[i] = args[i][1:], append([]byte{0}, args[i]...)
				if round == 0 {
					run("trap", w.app(1, echo, short...))
					run("trap", w.app(1, echo, long...))
				}
			}
		}

		// Narrow accepts leading zeros and checks the value alone.
		narrow := method("narrow(uint64,byte[])void")
		for op, bits := range []uint{8, 16, 32, 64, 128, 256, 512} {
			for _, zeros := range []int{0, 1, 70} {
				for _, n := range []*big.Int{new(big.Int), big.NewInt(1), new(big.Int).Sub(pow2(bits), big.NewInt(1)), pow2(bits), new(big.Int).Rand(rng, pow2(bits)), pow2(bits + 80)} {
					b := append(make([]byte, zeros), n.Bytes()...)
					call := w.app(1, narrow, word(uint64(op)), encode(t, "string", string(b)))
					if uint(n.BitLen()) > bits {
						run("trap", call)
						continue
					}
					want := string(n.Bytes())
					if bits > 64 {
						want = string(n.FillBytes(make([]byte, bits/8)))
					}
					run("approve", call, want)
				}
			}
		}

		convert := method("convert(uint256,uint32)(uint64,uint128,uint512,uint16,uint256)")
		for _, x := range []*big.Int{new(big.Int), big.NewInt(77), new(big.Int).Sub(pow2(64), big.NewInt(1)), pow2(64), pow2(128), pow2(255)} {
			for _, y := range []int64{0, 65535, 65536} {
				call := w.app(1, convert, x.FillBytes(make([]byte, 32)), big.NewInt(y).FillBytes(make([]byte, 4)))
				if x.BitLen() > 64 || y > 65535 {
					run("trap", call)
					continue
				}
				run("approve", call, ret(t, "(uint64,uint128,uint512,uint16,uint256)", []any{x.Uint64(), x, x, uint16(y), big.NewInt(y)}))
			}
		}

		flags := func(on ...bool) string {
			kind := "(" + strings.TrimSuffix(strings.Repeat("bool,", len(on)), ",") + ")"
			var vs []any
			for _, v := range on {
				vs = append(vs, v)
			}
			return ret(t, kind, vs)
		}
		six := func(x, y *big.Int) []bool {
			n := x.Cmp(y)
			return []bool{n == 0, n != 0, n < 0, n <= 0, n > 0, n >= 0}
		}
		order := method("order(uint16,uint16,uint256,uint256)(" + strings.Repeat("bool,", 11) + "bool)")
		for _, v := range [][4]*big.Int{{big.NewInt(1), big.NewInt(1), pow2(200), pow2(200)}, {big.NewInt(255), big.NewInt(256), pow2(8), pow2(255)}, {big.NewInt(65535), new(big.Int), pow2(130), pow2(129)}} {
			call := w.app(1, order, v[0].FillBytes(make([]byte, 2)), v[1].FillBytes(make([]byte, 2)), v[2].FillBytes(make([]byte, 32)), v[3].FillBytes(make([]byte, 32)))
			run("approve", call, flags(append(six(v[0], v[1]), six(v[2], v[3])...)...))
		}
		literals := method("literals(uint8,uint512)(bool,bool,bool,bool,bool)")
		huge := new(big.Int).Add(pow2(511), big.NewInt(1))
		for _, x := range []int64{6, 7, 199, 200, 201} {
			for _, y := range []*big.Int{huge, pow2(511), pow2(64), new(big.Int).Add(pow2(64), big.NewInt(1))} {
				call := w.app(1, literals, []byte{byte(x)}, y.FillBytes(make([]byte, 64)))
				run("approve", call, flags(x < 7, x >= 200, x == 200, y.Cmp(huge) == 0, y.Cmp(pow2(64)) > 0))
			}
		}
		ones := new(big.Int).Sub(pow2(128), big.NewInt(1))
		run("approve", w.app(1, method("placed(uint256)(uint8,uint256,byte,uint512)"), make([]byte, 32)), ret(t, "(uint8,uint256,byte,uint512)", []any{uint8(7), ones, byte(8), huge}))
		scale := method("scale(uint256,uint256,uint256)uint256")
		for range 12 {
			a, b, d := new(big.Int).Rand(rng, pow2(256)), new(big.Int).Rand(rng, pow2(256)), new(big.Int).Rand(rng, pow2(uint(1+rng.Intn(256))))
			call := w.app(1, scale, a.FillBytes(make([]byte, 32)), b.FillBytes(make([]byte, 32)), d.FillBytes(make([]byte, 32)))
			if d.Sign() == 0 {
				run("trap", call)
				continue
			}
			q := new(big.Int).Mul(a, b)
			if q.Quo(q, d); q.BitLen() > 256 {
				run("trap", call)
			} else {
				run("approve", call, ret(t, "uint256", q))
			}
		}
	})
}

// largeModel gives the logs of one numbers.math call. Legacy operands longer
// than 64 bytes trap at the operation that consumes them.
func largeModel(op uint64, x, y []byte, old bool) (out []string, ok bool) {
	a, b := whole(x), whole(y)
	fits := func(vs ...[]byte) bool {
		for _, v := range vs {
			if old && len(v) > 64 {
				return false
			}
		}
		return true
	}
	bit := func(on ...bool) {
		for _, v := range on {
			out = append(out, map[bool]string{false: "\x00", true: "\x01"}[v])
		}
	}
	if op == 5 {
		return []string{string(new(big.Int).Sqrt(a).Bytes())}, fits(x)
	}
	if !fits(x, y) {
		return nil, false
	}
	n := a.Cmp(b)
	var r *big.Int
	switch op {
	case 0:
		r = new(big.Int).Add(a, b)
	case 1:
		if n < 0 {
			return nil, false
		}
		r = new(big.Int).Sub(a, b)
	case 2:
		r = new(big.Int).Mul(a, b)
	case 3, 4:
		if b.Sign() == 0 {
			return nil, false
		}
		q, m := new(big.Int).QuoRem(a, b, new(big.Int))
		r = map[uint64]*big.Int{3: q, 4: m}[op]
	case 6:
		bit(n == 0, n != 0, n < 0, n <= 0, n > 0, n >= 0)
		return out, true
	case 7:
		sum := new(big.Int).Add(a, b)
		if !fits(sum.Bytes(), y) {
			return nil, false
		}
		product := new(big.Int).Mul(sum, b)
		if n >= 0 || !fits(product.Bytes()) {
			return nil, false
		}
		q := new(big.Int).Quo(product, new(big.Int).Sub(b, a))
		if !fits(q.Bytes()) {
			return nil, false
		}
		r = q.Mod(q, b)
	default:
		bit(n == 0, n < 0, n <= 0)
		return out, true
	}
	return []string{string(r.Bytes())}, true
}

func TestM1LargeMath(t *testing.T) {
	fixture(t, "numbers", func(w *world, c *compiled) {
		create := w.create(0, 0, 0, 0, "")
		create.ExtraProgramPages = 2
		w.ends(c, "approve", "", create)
		math := method("math(uint64,byte[],byte[],bool)void")
		fill := func(n int, b byte) []byte { return []byte(strings.Repeat(string([]byte{b}), n)) }
		rng := rand.New(rand.NewSource(57))
		some := func(n int) []byte { b := make([]byte, n); rng.Read(b); return b }
		zero := func(n int, b []byte) []byte { return append(make([]byte, n), b...) }
		pairs := [][2][]byte{{nil, nil}, {{1}, nil}, {nil, {1}}, {{0, 0, 5}, {5}}, {{2}, {0, 9}}, {{255}, {1}}, {fill(64, 255), fill(64, 255)}, {fill(64, 255), {1}},
			{zero(1, some(64)), some(3)}, {some(3), zero(1, some(64))}, {some(65), some(65)}, {zero(60, []byte{7}), zero(60, []byte{9})}, {some(31), zero(1, some(32))}, {some(40), zero(24, fill(41, 200))}, {some(90), some(17)}}
		for range 4 {
			pairs = append(pairs, [2][]byte{some(rng.Intn(66)), some(rng.Intn(66))})
		}
		approved, trapped := 0, 0
		for op := range uint64(9) {
			for _, p := range pairs {
				for _, old := range []bool{false, true} {
					flag := []byte{0}
					if old {
						flag[0] = 128
					}
					call := w.app(1, math, word(op), encode(t, "string", string(p[0])), encode(t, "string", string(p[1])), flag)
					lend := w.app(2, math, word(1), encode(t, "string", ""), encode(t, "string", ""), []byte{0})
					want, ok := largeModel(op, p[0], p[1], old)
					if !ok {
						trapped++
						w.ends(c, "trap", "", call, lend)
						continue
					}
					approved++
					r := w.ends(c, "approve", "", call, lend)
					sameLogs(t, r, want...)
				}
			}
		}
		t.Logf("%d approved, %d trapped", approved, trapped)
	})
}
