//go:build goavm_m0

package logic

import (
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tx "github.com/algorand/go-algorand/data/transactions"
)

type tag struct {
	id uint64
	on bool
}

// step is what one byte of ops does to a Go slice. A last value is popped into
// used. It returns false where the contract must fail.
func step[T any](xs *[]T, op byte, one T, two [2]T, used func(T)) bool {
	switch op / 64 {
	case 0:
		*xs = append(*xs, one)
	case 1:
		if len(*xs) == 0 {
			return false
		}
		used((*xs)[len(*xs)-1])
		*xs = slices.Clone((*xs)[:len(*xs)-1])
	case 2:
		*xs = append(slices.Clone(*xs), *xs...)
	default:
		*xs = append(*xs, two[:]...)
	}
	return true
}

// boxed turns elements into the values that the ABI codec takes.
func boxed[T any](xs []T, wrap func(T) any) []any {
	out := []any{}
	for _, x := range xs {
		out = append(out, wrap(x))
	}
	return out
}

// growing calls every method of growing.go and says what Go slices make of it.
// The site is the source text that must fail, or empty. PuyaPy 5.8.1 and 5.10.1
// fail when pop or extend leaves an array of texts empty, since their library
// routine reads the first offset anyway. For puya those calls are left out.
func growing(t *testing.T, w *world, puya bool, call func(site string, want []string, group ...tx.Transaction)) {
	lend := method("lend()void")
	pooled := func(a tx.Transaction) []tx.Transaction {
		group := []tx.Transaction{a}
		for i := range 15 {
			group = append(group, w.app(i%9+1, lend))
		}
		return group
	}
	call("", nil, pooled(w.app(1, lend))...) // its cost is what the pool adds to the rest
	run := func(site, signature, results string, want any, args ...[]byte) {
		t.Helper()
		var logs []string
		if site == "" {
			logs = []string{ret(t, results, want)}
		}
		call(site, logs, pooled(w.app(1, method(signature+results), args...))...)
	}
	const number, pair = "uint64", "(uint64,uint64)"
	id := func(x uint64) any { return x }
	list := func(xs ...uint64) []byte { return encode(t, "uint64[]", boxed(xs, id)) }

	for _, x := range []uint64{0, 1, 2, 3, 4, 1000, 1 << 63, 1<<64 - 1} {
		n := uint64(0)
		for y := x; y > 1; y /= 2 {
			n++
		}
		run("", "halve(uint64)", number, n, word(x))
	}
	for _, n := range []uint64{0, 1, 2, 3, 10, 41} {
		left, laps := n, uint64(0)
		for i := uint64(0); i < left; i++ {
			if left--; i%3 != 1 {
				laps += i
			}
		}
		run("", "meet(uint64)", pair, []any{left, laps}, word(n))
	}
	for _, n := range []uint64{0, 1, 2, 9, 100, 127} {
		var xs []uint64
		for i := range n {
			xs = append(xs, i*i)
		}
		run("", "squares(uint64)", "uint64[]", boxed(xs, id), word(n))
	}
	for _, laps := range [][2]uint64{{1, 0}, {2, 1}, {3, 7}, {27, 111}} {
		x, n := laps[0], laps[1]
		run("", "collatz(uint64,uint64)", number, n, word(x), word(n))
		if n > 0 {
			run("too long", "collatz(uint64,uint64)", number, n, word(x), word(n-1))
		}
	}
	var xs []uint64
	sum := uint64(0)
	for n := range uint64(13) {
		site := ""
		if n > 10 {
			site = "ten at most"
		}
		run(site, "total(uint64[])", number, sum, list(xs...))
		more := slices.Concat(xs, xs)
		if n > 0 {
			more[n-1] *= 2
		}
		run("", "twice(uint64[])", "uint64[]", boxed(more, id), list(xs...))
		xs, sum = append(xs, n*n+1), sum+n*n+1
	}
	for _, texts := range [][]string{nil, {""}, {"a"}, {"", "bc", "", "def"}, {strings.Repeat("x", 300), "y", strings.Repeat("z", 400)}} {
		n := uint64(0)
		for i, text := range texts {
			n += uint64(i * len(text))
		}
		run("", "letters(string[])", "(uint64,byte[])", []any{n, []byte(strings.Join(texts, ""))},
			encode(t, "string[]", boxed(texts, func(s string) any { return s })))
	}
	for _, n := range []int{0, 1, 7, 8, 9, 16, 17, 100} {
		var on []bool
		laps := uint64(0)
		for i := range n {
			if on = append(on, i*i%7 < 3); on[i] {
				laps += uint64(i) + 1
			}
		}
		run("", "count(bool[])", number, laps, encode(t, "bool[]", boxed(on, func(b bool) any { return b })))
	}

	rng := rand.New(rand.NewSource(71))
	for lap := range 240 {
		ops := make([]byte, rng.Intn(12))
		doubles := 0
		if lap%4 == 2 { // PuyaPy needs many units for each text
			ops = ops[:len(ops)*2/3]
		}
		for i := range ops {
			ops[i] = byte(rng.Intn(256))
			if rng.Intn(3) == 0 {
				ops[i] = 64 + ops[i]%64 // enough of them to run empty
			}
			if ops[i]/64 == 2 {
				if doubles++; doubles > 2 {
					ops[i] = 255
				}
			}
		}
		size, sum, ok := rng.Intn(9), uint64(0), true
		arg := encode(t, "byte[]", ops)
		site := func() string {
			if ok {
				return ""
			}
			return "Pop(xs)"
		}
		switch lap % 4 {
		case 0:
			xs := []uint64{}
			for range size {
				xs = append(xs, rng.Uint64()>>8)
			}
			first := list(xs...)
			for i, op := range ops {
				ok = ok && step(&xs, op, uint64(op), [2]uint64{uint64(i), sum}, func(x uint64) { sum += x })
			}
			run(site(), "words(byte[],uint64[])", "(uint64[],uint64)", []any{boxed(xs, id), sum}, arg, first)
		case 1:
			wrap := func(b bool) any { return b }
			xs := []bool{}
			for range size {
				xs = append(xs, rng.Intn(2) == 0)
			}
			first := encode(t, "bool[]", boxed(xs, wrap))
			for i, op := range ops {
				ok = ok && step(&xs, op, op%2 == 1, [2]bool{true, i%2 == 0}, func(on bool) {
					if on {
						sum++
					}
				})
			}
			run(site(), "flags(byte[],bool[])", "(bool[],uint64)", []any{boxed(xs, wrap), sum}, arg, first)
		case 2:
			wrap := func(s string) any { return s }
			xs, all := []string{}, ""
			for range size / 2 {
				xs = append(xs, strings.Repeat("t", rng.Intn(12)))
			}
			first, emptied := encode(t, "string[]", boxed(xs, wrap)), false
			for i, op := range ops {
				// The contract cuts texts out of ops, which are no letters.
				ok = ok && step(&xs, op, string(ops[:int(op)%(i+1)]), [2]string{all, "b"}, func(s string) { all += s })
				emptied = emptied || len(xs) == 0
			}
			if emptied && puya {
				continue
			}
			run(site(), "texts(byte[],string[])", "(string[],byte[])", []any{boxed(xs, wrap), []byte(all)}, arg, first)
		default:
			wrap := func(g tag) any { return []any{g.id, g.on} }
			xs := []tag{}
			for range size {
				xs = append(xs, tag{rng.Uint64() >> 8, rng.Intn(2) == 0})
			}
			first := encode(t, "(uint64,bool)[]", boxed(xs, wrap))
			for i, op := range ops {
				ok = ok && step(&xs, op, tag{uint64(op), i%2 == 0}, [2]tag{{uint64(i), true}, {sum, false}}, func(g tag) {
					if g.on {
						sum += g.id
					}
				})
			}
			run(site(), "tags(byte[],(uint64,bool)[])", "((uint64,bool)[],uint64)", []any{boxed(xs, wrap), sum}, arg, first)
		}
	}

	// The largest arrays that fit in 4,096 bytes, and one element more.
	for _, n := range []uint64{500, 510, 511} {
		run("", "many(uint64)", pair, []any{n, (n-1)%4 + 1}, word(n))
	}
	run("append(xs, rest...)", "many(uint64)", pair, nil, word(512))
	for _, n := range []uint64{0, 1, 4090} {
		run("", "wide(uint64)", number, n+6, word(n))
	}
	run("append([]string{}, AsString(ZeroBytes(n)))", "wide(uint64)", number, nil, word(4091))
	for _, n := range []uint64{0, 1, 8} {
		run("", "full(uint64)", number, 8*4093+n, word(n))
	}
	run("append(xs, true)", "full(uint64)", number, nil, word(9))

	order := func(n uint64) tx.Transaction { return w.app(1, method("order(uint64)uint64"), word(n)) }
	call("", []string{"array", string(word(1)), string(word(7)), string(word(1)), string(word(2)), string(word(1)), ret(t, number, uint64(1))}, order(7))
	call("n/say(n)", nil, order(0))
}

func TestM1Growing(t *testing.T) {
	fixture(t, "growing", func(w *world, c *compiled) {
		create := w.create(0, 0, 0, 0, "")
		create.ExtraProgramPages = 2
		w.ends(c, "approve", "", create)
		growing(t, w, false, func(site string, want []string, group ...tx.Transaction) {
			t.Helper()
			if site != "" {
				w.ends(c, "trap", site, group...)
				return
			}
			sameLogs(t, w.ends(c, "approve", "", group...), want...)
		})
		// PuyaPy refuses a loop that nothing leaves. Here the budget ends it.
		w.ends(c, "budget", "", w.app(1, method("spin()void")))
		// Every byte of an array counts, also after it was changed.
		for _, bad := range [][]byte{{0}, {0, 1}, {0, 1, 0}, append(encode(t, "uint64[]", []any{uint64(1)}), 0)} {
			w.ends(c, "trap", "", w.app(1, method("total(uint64[])uint64"), bad))
		}
	})
}

// PuyaPy's DynamicArray and loops do the same, failures included.
func TestM1PuyaGrowing(t *testing.T) {
	dir := os.Getenv("M1_PUYA")
	if dir == "" {
		t.Skip("m1/run.sh found no PuyaPy")
	}
	load := func(name string) []byte { b, e := os.ReadFile(filepath.Join(dir, name)); check(t, e); return b }
	costs := [2]map[string]int{{}, {}}
	arm := -1
	runs := both(t, "growing", pair{load("Growing.approval.bin"), load("Growing.clear.bin")}, built(t, "growing"), func(w *world) {
		arm++
		create := w.create(0, 0, 0, 0, "")
		create.ExtraProgramPages = 2
		w.must("create", create)
		growing(t, w, true, func(site string, want []string, group ...tx.Transaction) {
			t.Helper()
			r := w.run(site, group...)
			if (r.FailureMessage == "") != (site == "") {
				t.Fatalf("%s %x %q: %s", w.arm, group[0].ApplicationArgs, site, r.FailureMessage)
			}
			if site == "" {
				sameLogs(t, r, want...)
				cost := w.records[len(w.records)-1].Cost
				if len(costs[arm]) == 0 {
					costs[arm]["pool"] = cost / 16 * 15
				}
				costs[arm][string(group[0].ApplicationArgs[0])] += cost - costs[arm]["pool"]
			}
		})
	}, func(a record) string { return a.Name })
	for _, sig := range []string{"halve(uint64)uint64", "meet(uint64)(uint64,uint64)", "squares(uint64)uint64[]", "collatz(uint64,uint64)uint64",
		"total(uint64[])uint64", "twice(uint64[])uint64[]", "letters(string[])(uint64,byte[])", "count(bool[])uint64",
		"words(byte[],uint64[])(uint64[],uint64)", "flags(byte[],bool[])(bool[],uint64)", "texts(byte[],string[])(string[],byte[])",
		"tags(byte[],(uint64,bool)[])((uint64,bool)[],uint64)", "many(uint64)(uint64,uint64)", "wide(uint64)uint64", "full(uint64)uint64"} {
		at := string(unhex(method(sig)))
		t.Logf("%s costs %d vs %d in all calls", sig, costs[0][at], costs[1][at])
	}
	t.Logf("growing: %d groups, bytes %v vs %v", len(runs[0].Steps), runs[0].Sizes, runs[1].Sizes)
}
