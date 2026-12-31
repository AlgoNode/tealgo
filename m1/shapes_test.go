//go:build goavm_m0

package logic

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/big"
	"math/rand"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/algorand/avm-abi/abi"

	tx "github.com/algorand/go-algorand/data/transactions"
)

type wireNode struct {
	Kind string
	N    int
	Of   []*wireNode
	Wire string
}

type wireStep struct{ Field, Index int }

// sample makes a random value in the form that the ABI package encodes.
func (n *wireNode) sample(r *rand.Rand, most int) any {
	some := func(k int) []byte { b := make([]byte, k); r.Read(b); return b }
	list := func(k int) []any {
		out := []any{}
		for range k {
			out = append(out, n.Of[0].sample(r, most))
		}
		return out
	}
	switch n.Kind {
	case "bool":
		return r.Intn(2) == 1
	case "uint":
		if n.Wire == "byte" {
			return some(1)[0]
		}
		b := new(big.Int).SetBytes(some(n.N / 8))
		return b.Rsh(b, uint(r.Intn(2)*r.Intn(n.N)))
	case "address":
		return some(32)
	case "bytes":
		return some(r.Intn(most + 1))
	case "string":
		return string(some(r.Intn(most + 1)))
	case "array":
		return list(n.N)
	case "list":
		if n.Of[0].Kind == "bool" {
			return list(r.Intn(3*most + 1))
		}
		return list(r.Intn(most + 1))
	}
	out := []any{}
	for _, f := range n.Of {
		out = append(out, f.sample(r, most))
	}
	return out
}

// graft replaces one part of x by the same part of y. It reports false when an
// index is out of bounds.
func graft(x, y any, path []wireStep, index [2]uint64) (any, bool) {
	if len(path) == 0 {
		return y, true
	}
	at := uint64(path[0].Field)
	if k := path[0].Index; k > 0 {
		at = index[k-1]
	}
	xs, ys := x.([]any), y.([]any)
	if at >= uint64(len(xs)) || at >= uint64(len(ys)) {
		return nil, false
	}
	part, ok := graft(xs[at], ys[at], path[1:], index)
	out := append([]any{}, xs...)
	out[at] = part
	return out, ok
}

// gap moves all tails back by one byte, so that every offset is still in order.
func (n *wireNode) gap(raw []byte) []byte {
	var heads []int
	at, flags := 0, 0
	members := n.Of
	if n.Kind == "array" || n.Kind == "list" {
		count := n.N
		if n.Kind == "list" {
			at, count = 2, int(raw[0])<<8+int(raw[1])
		}
		members = nil
		for range count {
			members = append(members, n.Of[0])
		}
	}
	for _, m := range members {
		if m.Kind == "bool" {
			if flags%8 == 0 {
				at++
			}
			flags++
			continue
		}
		flags = 0
		k, e := abi.TypeOf(m.Wire)
		if e != nil {
			panic(e)
		}
		if size, e := k.ByteLen(); e == nil {
			at += size
		} else {
			heads = append(heads, at)
			at += 2
		}
	}
	for _, h := range heads {
		if raw[h+1]++; raw[h+1] == 0 {
			raw[h]++
		}
	}
	return append(raw[:at:at], append([]byte{0}, raw[at:]...)...)
}

// Values of random types must survive being taken apart and rebuilt, and the
// strict decoder must accept exactly what the reference ABI package writes.
func TestM1Shapes(t *testing.T) {
	dirs, e := filepath.Glob(filepath.Join(os.Getenv("M1_BUILD"), "shape*"))
	check(t, e)
	if len(dirs) == 0 {
		t.Fatal("no generated types")
	}
	const shards = 8
	var good, bad, swaps, misses, poor atomic.Int64
	t.Run("shards", func(t *testing.T) {
		for i := range shards {
			t.Run(strconv.Itoa(i), func(t *testing.T) {
				t.Parallel()
				var w *world
				for j := i; j < len(dirs); j += shards {
					name := filepath.Base(dirs[j])
					data, e := os.ReadFile(filepath.Join(dirs[j], "calls.json"))
					check(t, e)
					var plan struct {
						Type  *wireNode
						Paths [][]wireStep
					}
					check(t, json.Unmarshal(data, &plan))
					c := built(t, name)
					if w == nil {
						w = open(t, "TealGo", c.pair)
						defer w.l.Close()
					}
					w.code, w.id = c.pair, 0
					create := w.create(0, 0, 0, 0, "")
					create.ExtraProgramPages = 3
					w.must(name, create)
					rng := rand.New(rand.NewSource(int64(j)))
					wire := plan.Type.Wire
					kind, e := abi.TypeOf(wire)
					check(t, e)
					// Thirteen bare calls pool enough budget for the loops.
					run := func(what, want, sel string, args ...[]byte) {
						t.Helper()
						group := []tx.Transaction{w.app(1, sel, args...)}
						for k := range 13 {
							group = append(group, w.app(1+k%3, ""))
						}
						for k := range group {
							group[k].Note = []byte{byte(k)}
						}
						r := w.run(name, group...)
						outcome := w.records[len(w.records)-1].Result.Outcome
						if want == "" {
							if outcome != "trap" || strings.Contains(r.FailureMessage, "cost budget") {
								t.Fatalf("%s %s %s: %s, want trap: %s: %x", name, wire, what, outcome, r.FailureMessage, args)
							}
							return
						}
						if strings.Contains(r.FailureMessage, "cost budget") {
							poor.Add(1) // says nothing about the value
							return
						}
						if outcome != "approve" {
							t.Fatalf("%s %s %s: %s: %x", name, wire, what, r.FailureMessage, args)
						}
						if got := logs(r); len(got) != 1 || got[0] != want {
							t.Fatalf("%s %s %s: %x, want %x", name, wire, what, got, want)
						}
					}
					encoded := func() (any, []byte) {
						for most := 5; ; {
							v := plan.Type.sample(rng, most)
							b, e := kind.Encode(v)
							check(t, e)
							if len(b) < 420 {
								return v, b
							}
							most = max(0, most-1)
						}
					}
					const prefix = "\x15\x1f\x7c\x75"
					copied := method("copied(" + wire + ")" + wire)
					for range 4 {
						_, raw := encoded()
						run("copied", prefix+string(raw), copied, raw)
						good.Add(1)
						// Damaged input is fine only if it is canonical again.
						for range 6 {
							broken := append([]byte{}, raw...)
							at := rng.Intn(len(broken))
							if rng.Intn(3) == 0 {
								at = len(broken) - 1
							}
							switch rng.Intn(6) {
							case 0:
								broken[at] ^= 1 << rng.Intn(8)
							case 1:
								broken = append(broken[:at], broken[at+1:]...)
							case 2:
								broken = append(broken, byte(rng.Intn(2)))
							case 3:
								broken = broken[:at]
							case 5:
								broken = plan.Type.gap(broken)
							case 4:
								// Offsets and counts are small numbers near the front.
								broken[min(at, 1+2*rng.Intn(4))] += byte(1 + rng.Intn(3))
							}
							want := ""
							if canonical(kind, broken) {
								want = prefix + string(broken)
							}
							run("damaged", want, copied, broken)
							if want == "" {
								bad.Add(1)
							} else {
								good.Add(1)
							}
						}
						for on := range 2 {
							v, raw := encoded()
							results := fmt.Sprintf("(%s,bool,bool,%s)", wire, wire)
							run("several", ret(t, results, []any{v, on == 1, on == 0, v}),
								method("several("+wire+",bool)"+results), raw, encode(t, "bool", on == 1))
						}
					}
					for k, path := range plan.Paths {
						sel := method(fmt.Sprintf("swap%d(%s,%s,uint64,uint64)%s", k, wire, wire, wire))
						for try := range 8 {
							x, a := encoded()
							y, b := encoded()
							index := [2]uint64{uint64(rng.Intn(4)), uint64(rng.Intn(3))}
							if try == 7 {
								index[0] = 1<<63 + uint64(rng.Intn(3)) // overflows when scaled
							}
							want := ""
							if v, ok := graft(x, y, path, index); ok {
								out, e := kind.Encode(v)
								check(t, e)
								want = prefix + string(out)
								swaps.Add(1)
							} else {
								misses.Add(1)
							}
							run("swap", want, sel, a, b, word(index[0]), word(index[1]))
						}
					}
				}
			})
		}
	})
	t.Logf("%d programs, %d values accepted, %d refused, %d updates, %d out of bounds, %d over budget", len(dirs), good.Load(), bad.Load(), swaps.Load(), misses.Load(), poor.Load())
	if min(good.Load(), bad.Load(), swaps.Load(), misses.Load()) == 0 || poor.Load() > good.Load()/20 {
		t.Fatal("generator lost one outcome")
	}
}

func canonical(kind abi.Type, raw []byte) (ok bool) {
	defer func() {
		if recover() != nil { // the reference decoder panics on some short input
			ok = false
		}
	}()
	v, e := kind.Decode(raw)
	if e != nil {
		return false
	}
	again, e := kind.Encode(v)
	return e == nil && bytes.Equal(again, raw)
}
