package compiler

import (
	"fmt"
	"strings"
	"testing"
)

type swapLeg struct{ N, M uint64 }

type swapRow struct {
	A    uint64
	Xs   []uint64
	Legs [3]swapLeg
	On   [9]bool
	S    [2]string
}

const swapTop = `
type Leg struct { N, M uint64 }
type Row struct { A uint64; Xs []uint64; Legs [3]Leg; On [9]bool; S [2]string }
func next(n uint64) uint64 { Log(Itob(n)); return n % 3 }
func two(n uint64) (uint64, uint64) { return n + 1, n + 2 }
func (r *Row) turn(i uint64) { r.A, r.Xs[i] = r.Xs[i], r.A; r.S[0], r.S[1] = r.S[1], r.S[0] }
`

func (r *swapRow) turn(i uint64) {
	r.A, r.Xs[i] = r.Xs[i], r.A
	r.S[0], r.S[1] = r.S[1], r.S[0]
}

// An assignment to several fields and elements evaluates the indexes and the
// values in the order of the source and then writes from left to right.
func TestSwapAsInGo(t *testing.T) {
	const body = `r := Row{A: 7, Xs: []uint64{10, 20, 30}, Legs: [3]Leg{{1, 2}, {3, 4}, {5, 6}}, S: [2]string{"a", "bcd"}}
xs := []uint64{1, 2, 3}
xs[i], xs[j] = xs[j], xs[i]
xs[next(i)], xs[next(j+3)] = next(4), next(5)
i, xs[i] = xs[i], i
Log(Itob(i))
i %= 3
xs[xs[0]%3], xs[0] = 8, 9
xs[1], xs[1] = xs[2], xs[0]
r.Xs[i], r.Xs[j], r.A = r.A, r.Xs[i], r.Xs[j]
r.Legs[i], r.Legs[j] = r.Legs[j], r.Legs[i]
r.Legs[i].N, r.Legs[j].M = r.Legs[j].M, r.Legs[i].N
r.On[i+6], r.On[j] = true, r.On[i+6]
r.S[1], r.S[0] = r.S[0] + "-", r.S[1]
r.turn(j)
r.A, r.Legs[2].N = two(r.A)
xs[2], _ = r.A, xs[0]
for k := range 3 { r.Xs[k], xs[k] = xs[k], r.Xs[k] }
for _, v := range xs { Log(Itob(v)) }
for _, v := range r.Xs { Log(Itob(v)) }
for _, v := range r.Legs { Log(Itob(v.N)); Log(Itob(v.M)) }
for _, v := range r.On { Log(Encode(v)) }
Log(Itob(r.A))
Log(bytes(r.S[0]) + "," + bytes(r.S[1]))`
	call := runs(t, swapTop, "i, j uint64", body, "run(uint64,uint64)void")
	model := func(i, j uint64) (logs []string, ok bool) {
		defer func() { ok = recover() == nil }()
		log := func(n uint64) { logs = append(logs, bigEndian(n)) }
		next := func(n uint64) uint64 { log(n); return n % 3 }
		two := func(n uint64) (uint64, uint64) { return n + 1, n + 2 }
		r := swapRow{A: 7, Xs: []uint64{10, 20, 30}, Legs: [3]swapLeg{{1, 2}, {3, 4}, {5, 6}}, S: [2]string{"a", "bcd"}}
		xs := []uint64{1, 2, 3}
		xs[i], xs[j] = xs[j], xs[i]
		xs[next(i)], xs[next(j+3)] = next(4), next(5)
		i, xs[i] = xs[i], i
		log(i)
		i %= 3
		xs[xs[0]%3], xs[0] = 8, 9
		xs[1], xs[1] = xs[2], xs[0]
		r.Xs[i], r.Xs[j], r.A = r.A, r.Xs[i], r.Xs[j]
		r.Legs[i], r.Legs[j] = r.Legs[j], r.Legs[i]
		r.Legs[i].N, r.Legs[j].M = r.Legs[j].M, r.Legs[i].N
		r.On[i+6], r.On[j] = true, r.On[i+6]
		r.S[1], r.S[0] = r.S[0]+"-", r.S[1]
		r.turn(j)
		r.A, r.Legs[2].N = two(r.A)
		xs[2], _ = r.A, xs[0]
		for k := range 3 {
			r.Xs[k], xs[k] = xs[k], r.Xs[k]
		}
		for _, v := range xs {
			log(v)
		}
		for _, v := range r.Xs {
			log(v)
		}
		for _, v := range r.Legs {
			log(v.N)
			log(v.M)
		}
		for _, v := range r.On {
			logs = append(logs, boolean(v))
		}
		log(r.A)
		return append(logs, r.S[0]+","+r.S[1]), true
	}
	for i := range uint64(4) {
		for j := range uint64(4) {
			want, ok := model(i, j)
			if !ok {
				want = nil
			}
			logs, fine := call(bigEndian(i), bigEndian(j))
			logged(t, fmt.Sprintf("%d and %d", i, j), want, logs, fine)
		}
	}
}

// With storage in the same statement the order is the same.
func TestSwapPairs(t *testing.T) {
	const top = "var total = Global[uint64](\"t\")\nvar stored = BoxMap[uint64, Position](\"r\")\n"
	comparePairs(t, []pair{
		{"storage", top, "p.A, total = total, p.A", top, "a, b := total.Must(), p.A\np.A = a\ntotal.Set(b)"},
		{"part of a box", top, "stored.Part(x).A, p.A = p.A, stored.Part(x).A", top, "a, b := p.A, stored.Part(x).A\nstored.Part(x).A = a\np.A = b"},
	})
}

func TestRejectSwap(t *testing.T) {
	const apart = "E_TYPE: one target can be a part of another one: write two statements"
	refusals(t, []struct{ at, body, reason string }{
		{"xs[0]", "xs, xs[0] = xs[1:], 5", apart},
		{"row.P =", "row.P.X, row.P = 1, p", apart},
		{"row.P.X, p", "row, row.P.X, p.X = row, 1, 2", apart},
		{"p = 1", "p.X, p = 1, row.P", apart},
		{"p.X, z", "p.X, z := 1, 2", "E_TYPE: expected a name: assign to fields and elements with ="},
		{"Z,", "p.Z, x = 1, 2", "E_TYPE: Point has no field Z: it has X, Y, On"},
		{"2", "p.X, p.On = 1, 2", "E_TYPE: want bool, got uint64, compare it as in x != 0"},
		{"p.X = 1", "p.X = 1, 2", "E_TYPE: 1 names for 2 values"},
		{"data[0]", "data[0], data[1] = data[1], data[0]", "E_TYPE: bytes cannot be changed in place: use SetByte or Replace"},
	}, func(body string) string { return strings.Replace(hinted, "%s", body, 1) })
}
