//go:build goavm_m0

package logic

import (
	"fmt"
	"math/big"
	"math/rand"
	"os"
	"path/filepath"
	"testing"

	"github.com/algorand/go-algorand/data/basics"
	tx "github.com/algorand/go-algorand/data/transactions"
)

// widthCalls exercises one contract of m1/widths. The model is math/big and the
// reference ABI package. The site of a call is empty or names what must fail.
// Arguments are decoded by generated code, which has the place of the package.
func widthCalls(t *testing.T, part int, call func(site, want, sig string, args ...[]byte)) {
	one, rng := big.NewInt(1), rand.New(rand.NewSource(int64(73+part)))
	for bits := 128*part + 8; bits <= 128*part+128; bits += 8 {
		size, top := bits/8, new(big.Int).Sub(pow2(uint(bits)), one)
		some := func() *big.Int { return new(big.Int).Rand(rng, pow2(uint(bits))) }
		near := some()
		pairs := [][2]*big.Int{{new(big.Int), new(big.Int)}, {new(big.Int), one}, {one, new(big.Int)}, {top, top}, {new(big.Int).Sub(top, one), top},
			{top, pow2(uint(bits) - 1)}, {new(big.Int).Rsh(top, 1), pow2(uint(bits) - 1)}, {near, near}, {some(), some()}}
		integer, fixed := fmt.Sprintf("uint%d", bits), fmt.Sprintf("ufixed%dx%d", bits, bits*5/16)
		for _, kind := range []string{integer, fixed} {
			sig := fmt.Sprintf("u%d(%s,%s)(%s,bool,bool,bool)", bits, kind, kind, kind)
			if kind == fixed {
				sig = fmt.Sprintf("f%d(%s,%s)(%s,bool,bool)", bits, kind, kind, kind)
			}
			out := sig[1+len(fmt.Sprint(bits))+2+2*len(kind)+1:]
			for _, p := range pairs {
				order := p[0].Cmp(p[1])
				answer := []any{p[1], order == 0, order < 0, p[0].Cmp(top) == 0}
				if kind == fixed {
					answer = append(answer[:2], answer[3])
				}
				call("", ret(t, out, answer), sig, encode(t, kind, p[0]), encode(t, kind, p[1]))
			}
			good := encode(t, kind, near)
			for _, bad := range [][]byte{{}, good[1:], append([]byte{0}, good...), append(good[:size:size], 0)} {
				call("package widths", "", sig, bad, good)
				call("package widths", "", sig, good, bad)
			}
		}
		sig := fmt.Sprintf("n%d(uint512)%s", bits, integer)
		for _, n := range []*big.Int{new(big.Int), one, near, top, pow2(uint(bits)), new(big.Int).Add(pow2(uint(bits)), near), new(big.Int).Sub(pow2(512), one)} {
			if n.BitLen() > 512 {
				continue
			}
			site, want := fmt.Sprintf("Narrow[%s](x)", integer), ""
			if n.BitLen() <= bits {
				site, want = "", ret(t, integer, n)
			}
			call(site, want, sig, n.FillBytes(make([]byte, 64)))
		}
	}
}

// Every width keeps its values, orders them and refuses everything else.
func TestM1Widths(t *testing.T) {
	fixture(t, "widths0", func(w *world, c *compiled) {
		for part := range 4 {
			if part > 0 {
				c = built(t, fmt.Sprint("widths", part))
				w.code, w.id = c.pair, 0
			}
			create := w.create(0, 0, 0, 0, "")
			create.ExtraProgramPages = 3
			w.ends(c, "approve", "", create)
			widthCalls(t, part, func(site, want, sig string, args ...[]byte) {
				t.Helper()
				if site != "" {
					w.ends(c, "trap", site, w.app(1, method(sig), args...))
					return
				}
				sameLogs(t, w.ends(c, "approve", "", w.app(1, method(sig), args...)), want)
			})
		}
	})
}

// puyaPair loads a PuyaPy build, if there is one.
func puyaPair(t *testing.T, name string) pair {
	dir := os.Getenv("M1_PUYA")
	if dir == "" {
		t.Skip("m1/run.sh found no PuyaPy")
	}
	load := func(part string) []byte {
		b, e := os.ReadFile(filepath.Join(dir, name+part))
		check(t, e)
		return b
	}
	return pair{load(".approval.bin"), load(".clear.bin")}
}

// The same contracts built with PuyaPy give the same results and failures.
func TestM1PuyaWidths(t *testing.T) {
	for part := range 4 {
		name := fmt.Sprint("widths", part)
		runs := both(t, "puya-"+name, puyaPair(t, fmt.Sprint("Widths", part)), built(t, name), func(w *world) {
			create := w.create(0, 0, 0, 0, "")
			create.ExtraProgramPages = 3
			w.must("create", create)
			widthCalls(t, part, func(site, want, sig string, args ...[]byte) {
				t.Helper()
				r := w.run(site, w.app(1, method(sig), args...))
				if (r.FailureMessage == "") != (site == "") {
					t.Fatalf("%s %s %q %x: %s", w.arm, sig, site, args, r.FailureMessage)
				}
				if site == "" {
					sameLogs(t, r, want)
				}
			})
		}, func(a record) string { return a.Name })
		t.Logf("puya-%s: %d groups, bytes %v vs %v", name, len(runs[0].Steps), runs[0].Sizes, runs[1].Sizes)
		save(t, "M1-puya-"+name, runs)
	}
}

// offer is the model of a box of the fixed fixture.
type offer struct {
	amount, price, until uint64
	open                 bool
	note                 string
}

func (o *offer) encoded(t *testing.T) string {
	return string(encode(t, "(uint40,ufixed64x6,uint48,bool,string)", []any{o.amount, o.price, o.until, o.open, o.note}))
}

// priceList runs random and extreme calls next to a model in plain integers.
// The site of a call is empty or the source text that must fail. The other
// program answers its inner calls.
func priceList(t *testing.T, w *world, other pair, call func(site string, want []string, group ...tx.Transaction)) {
	create := w.create(0, 0, 0, 0, "")
	copied := create
	copied.ApprovalProgram, copied.ClearStateProgram = other.approval, other.clear
	code := w.code
	w.code = pair{} // the record shows this program as it is
	peer := w.must("peer", copied).Txns[0].Txn.ApplyData.ApplicationID
	w.id, w.code = 0, code
	w.must("create", create)
	w.must("fund", w.pay(0, 100_000_000))
	fund := w.pay(0, 100_000_000)
	fund.Receiver = peer.Address()
	w.must("fund peer", fund)
	const million, most40, most64 = 1_000_000, 1<<40 - 1, 1<<64 - 1
	most72 := new(big.Int).Sub(pow2(72), big.NewInt(1))
	rng := rand.New(rand.NewSource(74))
	ids := []uint64{0, 1, 255, 65536, 1<<24 - 1}
	name := func(id uint64) string { return "o" + string(encode(t, "uint24", id)) }
	for _, id := range ids {
		w.boxes = append(w.boxes, name(id))
	}
	offers := map[basics.AppIndex]map[uint64]*offer{w.id: {}, peer: {}}
	pick := func(vs ...uint64) uint64 { return vs[rng.Intn(len(vs))] }
	send := func(sig string, id uint64, args ...[]byte) tx.Transaction {
		a := w.app(1, method(sig), args...)
		a.Fee.Raw, a.ForeignApps = 2000, []basics.AppIndex{peer}
		a.Boxes = []tx.BoxRef{{Name: []byte(name(id))}, {Index: 1, Name: []byte(name(id))}}
		return a
	}
	priced := func(id, price uint64) string {
		return string(unhex(method("Priced(uint24,ufixed64x6)"))) + string(encode(t, "(uint24,ufixed64x6)", []any{id, price}))
	}
	rates := func(a, b, c *big.Int) []any { return []any{a, b, c} }
	halved := func(site string, want []any, at uint64, rate *big.Int) (string, []string) {
		if at > 2 {
			return site, nil
		}
		want = append([]any{}, want...)
		want[at] = rate
		want[2] = new(big.Int).Rsh(want[2].(*big.Int), 1)
		return "", []string{ret(t, "ufixed72x9[3]", want)}
	}
	for range 700 {
		id := pick(ids...)
		id24 := encode(t, "uint24", id)
		o := offers[w.id][id]
		switch rng.Intn(9) {
		case 0, 1, 2:
			n := offer{amount: pick(0, 1, most40-1, most40, rng.Uint64()>>24), until: pick(0, 1<<48-1, rng.Uint64()>>16), note: "abc"[:rng.Intn(4)],
				price: pick(0, 9999, 10_000, 10_001, million, 999*million+999_998, 999*million+999_999, 1000*million, most64, uint64(rng.Intn(1000*million)))}
			n.open = n.price != 999_999_999
			a := send("list(uint24,uint40,ufixed64x6,uint48,string)void", id, id24, encode(t, "uint40", n.amount), encode(t, "ufixed64x6", n.price), encode(t, "uint48", n.until), encode(t, "string", n.note))
			target := w.id
			if rng.Intn(3) == 0 {
				target, a.ApplicationID, a.Boxes = peer, peer, a.Boxes[:1]
			}
			switch {
			case id == 0 || n.amount == 0:
				call("empty", nil, a)
			case n.price < 10_000 || n.price >= 1000*million:
				call("price", nil, a)
			default:
				offers[target][id] = &n
				call("", []string{priced(id, n.price)}, a)
			}
		case 3, 4:
			a := send("quote(uint24)(ufixed64x6,uint40)", id, id24)
			missing, closed := "offers[id]", "closed"
			if rng.Intn(2) == 0 {
				a = send("ask(uint64,uint24)(ufixed64x6,uint40)", id, word(uint64(peer)), id24)
				o, missing = offers[peer][id], "Market{ApplicationID: market, Fee: 0}.Quote(id)"
				closed = missing
			}
			switch {
			case o == nil:
				call(missing, nil, a)
			case !o.open:
				call(closed, nil, a)
			default:
				call("", []string{ret(t, "(ufixed64x6,uint40)", []any{o.price, o.amount})}, a)
			}
		case 5:
			tokens := pick(0, 1, most40, rng.Uint64()>>uint(24+rng.Intn(20)))
			a := send("cost(uint24,uint40)uint64", id, id24, encode(t, "uint40", tokens))
			if o == nil {
				call("offers[id]", nil, a)
			} else if sum := new(big.Int).Mul(new(big.Int).SetUint64(tokens), new(big.Int).SetUint64(o.price)); !sum.IsUint64() {
				call("Narrow[uint64](tokens) * Scaled(offers[id].Price)", nil, a)
			} else {
				call("", []string{ret(t, "uint64", sum)}, a)
			}
		case 6:
			up := pick(0, 1, most64, uint64(rng.Intn(million)))
			a := send("lift(uint24,uint64)ufixed64x6", id, id24, word(up))
			switch {
			case o == nil:
				call("offers[id]", nil, a)
			case up > most64-o.price:
				call("Scaled(offer.Price) + millionths", nil, a)
			case o.amount == most40:
				call("Narrow[uint40](Narrow[uint64](offer.Amount) + 1)", nil, a)
			default:
				o.price, o.amount = o.price+up, o.amount+1
				call("", []string{priced(id, o.price), ret(t, "ufixed64x6", o.price)}, a)
			}
		case 7:
			some := func() *big.Int { return new(big.Int).Rand(rng, pow2(uint(1+rng.Intn(72)))) }
			list, rate, at := rates(some(), some(), some()), some(), pick(0, 1, 2, 3, most64)
			site, want := halved("rates[at]", list, at, rate)
			call(site, want, send("add(ufixed72x9[3],ufixed72x9,uint64)ufixed72x9[3]", id, encode(t, "ufixed72x9[3]", list), encode(t, "ufixed72x9", rate), word(at)))
		default:
			rate, at := new(big.Int).Rand(rng, pow2(72)), pick(0, 1, 2, 3)
			site, want := halved("Market{ApplicationID: market, Fee: 0}.Add([3]ufixed72x9{1.5, rate, 4_722_366_482_869.645213695}, 0.000000001, at)",
				rates(big.NewInt(1_500_000_000), rate, most72), at, big.NewInt(1))
			call(site, want, send("relay(uint64,ufixed72x9,uint64)ufixed72x9[3]", id, word(uint64(peer)), encode(t, "ufixed72x9", rate), word(at)))
		}
		if o := offers[w.id][id]; o != nil && string(w.box(name(id))) != o.encoded(t) || o == nil && w.box(name(id)) != nil {
			t.Fatalf("box %d holds %x", id, w.box(name(id)))
		}
	}
}

func TestM1Fixed(t *testing.T) {
	fixture(t, "fixed", func(w *world, c *compiled) {
		good, bad := 0, 0
		priceList(t, w, c.pair, func(site string, want []string, group ...tx.Transaction) {
			t.Helper()
			if site != "" {
				bad++
				w.ends(c, "trap", site, group...)
				return
			}
			good++
			sameLogs(t, w.ends(c, "approve", "", group...), want...)
		})
		if min(good, bad) < 100 {
			t.Fatal(good, "accepted and", bad, "refused")
		}
	})
}

func TestM1PuyaFixed(t *testing.T) {
	original, c := puyaPair(t, "Fixed"), built(t, "fixed")
	runs := both(t, "puya-fixed", original, c, func(w *world) {
		priceList(t, w, c.pair, func(site string, want []string, group ...tx.Transaction) {
			t.Helper()
			r := w.run(site, group...)
			if (r.FailureMessage == "") != (site == "") {
				t.Fatalf("%s %q: %s", w.arm, site, r.FailureMessage)
			}
			if site == "" {
				sameLogs(t, r, want...)
			}
		})
	}, func(a record) string { return a.Name })
	peak, total := [2]int{}, [2]int{}
	for i := range runs {
		for _, step := range runs[i].Steps {
			peak[i] = max(peak[i], step.Cost)
			total[i] += step.Cost
		}
	}
	t.Logf("puya-fixed: %d groups, bytes %v vs %v, peak cost %v, total cost %v", len(runs[0].Steps), runs[0].Sizes, runs[1].Sizes, peak, total)
	save(t, "M1-puya-fixed", runs)
}
