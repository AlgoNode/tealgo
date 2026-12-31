//go:build goavm_m0

package logic

import (
	"bytes"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tx "github.com/algorand/go-algorand/data/transactions"
)

// cutCase is one call of a method that slices.go shares with PuyaPy. Go's own
// slices and string functions give the answer, and nil stands for a trap.
type cutCase struct {
	sig    string
	args   [][]byte
	kind   string
	want   any
	site   string
	python any // answer of PuyaPy
}

func cutCases(t *testing.T) (list []cutCase) {
	add := func(sig, kind, site string, want, python any, args ...[]byte) {
		list = append(list, cutCase{method(sig + kind), args, kind, want, site, python})
	}
	text := func(s string) []byte { return encode(t, "string", s) }
	numbers := []byte{}
	for i := range 300 {
		numbers = append(numbers, byte(i))
	}
	for _, n := range []int{0, 1, 5, 300} {
		b, size := numbers[:n], uint64(n)
		bounds := []uint64{0, 1, 2, 4, 5, 6, top}
		if n == 300 {
			bounds = []uint64{0, 1, 255, 256, 299, 300, 301, 4096, 1 << 32, top}
		}
		// python moves both bounds into range and returns nothing in between.
		python := func(i, j uint64) []byte { return b[min(i, j, size):min(j, size)] }
		exact := func(i, j uint64) any {
			if i > j || j > size {
				return nil
			}
			return b[i:j]
		}
		for _, i := range bounds {
			for _, j := range bounds {
				add("cut(byte[],uint64,uint64)", "byte[]", "b[i:j]", exact(i, j), python(i, j), text(string(b)), word(i), word(j))
				add("clip(byte[],uint64,uint64)", "byte[]", "", python(i, j), python(i, j), text(string(b)), word(i), word(j))
			}
			add("head(byte[],uint64)", "byte[]", "b[:j]", exact(0, i), python(0, i), text(string(b)), word(i))
			add("tail(byte[],uint64)", "byte[]", "b[i:]", exact(i, max(i, size)), python(i, size), text(string(b)), word(i))
			var one any
			if i < size {
				one = b[i]
			}
			add("at(byte[],uint64)", "byte", "b[i]", one, one, text(string(b)), word(i))
		}
	}
	for _, n := range []int{0, 2, 3, 6, 7, 8} {
		var want any
		if n >= 7 {
			want = numbers[2:7]
		}
		add("middle(byte[])", "byte[]", "b[2:7]", want, numbers[min(2, n):min(7, n)], text(string(numbers[:n])))
	}
	search := func(all, part string) {
		for _, m := range []struct {
			sig string
			ok  bool
		}{{"starts(string,string)", strings.HasPrefix(all, part)}, {"ends(string,string)", strings.HasSuffix(all, part)},
			{"within(string,string)", strings.Contains(all, part)}, {"find(byte[],byte[])", strings.Contains(all, part)}} {
			add(m.sig, "bool", "", m.ok, m.ok, text(all), text(part))
		}
	}
	for _, x := range [][2]string{{"", ""}, {"", "a"}, {"a", ""}, {"a", "a"}, {"a", "b"}, {"a", "ab"}, {"ab", "b"}, {"aab", "ab"}, {"\x00a", "\x00\x00a"}, {"\x00", "\x00\x00"},
		{"zażółć", "ż"}, {"zażółć", "\xbc"}, {strings.Repeat("ab", 10) + "c", "abc"}, {"abc" + strings.Repeat("ab", 10), "abc"}} {
		search(x[0], x[1])
	}
	rng := rand.New(rand.NewSource(74))
	random := func(most int) string {
		b := make([]byte, rng.Intn(most+1))
		for i := range b {
			b[i] = "ab\x00"[rng.Intn(3)]
		}
		return string(b)
	}
	for range 60 {
		search(random(8), random(3))
	}
	for _, s := range []string{"", "ab", "bc", "abc", "bca", "abca", "abcabc", "xbcaabc"} {
		want := []any{strings.HasPrefix(s, "ab"), strings.HasSuffix(s, "abc"), strings.Contains(s, "bca")}
		add("known(string)", "(bool,bool,bool)", "", want, want, text(s))
	}
	for range 12 {
		xs := []string{random(5), random(5), random(5)}
		sep := random(2)
		add("three(string,string,string,string)", "string", "", strings.Join(xs, sep), strings.Join(xs, sep), text(xs[0]), text(xs[1]), text(xs[2]), text(sep))
	}
	for n := range 6 {
		for _, sep := range []string{"", ", ", strings.Repeat("-", 100)} {
			xs, in := make([]string, n), make([]any, n)
			for i := range xs {
				xs[i] = random(5)
				in[i] = xs[i]
			}
			add("joined(string[],string)", "string", "", strings.Join(xs, sep), strings.Join(xs, sep), encode(t, "string[]", in), text(sep))
			add("joinedBytes(byte[][],byte[])", "byte[]", "", []byte(strings.Join(xs, sep)), []byte(strings.Join(xs, sep)), encode(t, "string[]", in), text(sep))
			if n == 3 {
				add("joinedFixed(byte[][3],byte[])", "byte[]", "", []byte(strings.Join(xs, sep)), []byte(strings.Join(xs, sep)), encode(t, "string[3]", in), text(sep))
			}
		}
	}
	// A value has at most 4,096 bytes in both.
	for _, size := range []int{4095, 4096, 4097, 4100} {
		var want any = uint64(size)
		if size > 4096 {
			want = nil
		}
		in := []any{"a", "b", "c", strings.Repeat("d", size-3-3*1300)}
		add("joinedSize(string[],string)", "uint64", "Join(xs, sep)", want, want, encode(t, "string[]", in), text(strings.Repeat("-", 1300)))
		add("fourSize(string,string)", "uint64", "a + a + a + b", want, want, text(strings.Repeat("a", 1300)), text(strings.Repeat("b", size-3*1300)))
	}
	// The loop that stands for a slice in PuyaPy fails at the first element that
	// is not there, and has nothing to do if the bounds are the wrong way round.
	for _, size := range []uint64{0, 1, 5} {
		xs := []any{uint64(7), uint64(top), uint64(0), uint64(9), uint64(1)}[:size]
		cut := func(i, j uint64) (want, python any) {
			if i <= j && j <= size {
				return xs[i:j], xs[i:j]
			} else if i >= j {
				return nil, xs[:0]
			}
			return nil, nil
		}
		for _, i := range []uint64{0, 1, 4, 5, 6, 1 << 61, top} {
			for _, j := range []uint64{0, 1, 4, 5, 6, 1 << 61, top} {
				want, python := cut(i, j)
				add("some(uint64[],uint64,uint64)", "uint64[]", "xs[i:j]", want, python, encode(t, "uint64[]", xs), word(i), word(j))
			}
			want, python := cut(0, i)
			add("first(uint64[],uint64)", "uint64[]", "xs[:j]", want, python, encode(t, "uint64[]", xs), word(i))
		}
	}
	const row = "(bool,uint16)"
	rows := []any{[]any{true, uint16(1)}, []any{false, uint16(2)}, []any{true, uint16(3)}, []any{false, uint16(65535)}}
	for _, i := range []uint64{0, 1, 3, 4, 5, 1 << 62, top} {
		var want any
		if i <= 4 {
			want = rows[i:]
		}
		add("rest("+row+"[4],uint64)", row+"[]", "xs[i:]", want, rows[min(i, 4):], encode(t, row+"[4]", rows), word(i))
	}
	return list
}

func TestM1Slices(t *testing.T) {
	fixture(t, "slices", func(w *world, c *compiled) {
		create := w.create(0, 0, 0, 0, "")
		create.ExtraProgramPages = 1 // for the build without the optimizer
		w.ends(c, "approve", "", create)
		traps := 0
		for _, x := range cutCases(t) {
			if x.want == nil {
				traps++
				w.ends(c, "trap", x.site, w.app(1, x.sig, x.args...))
				continue
			}
			sameLogs(t, w.ends(c, "approve", "", w.app(1, x.sig, x.args...)), ret(t, x.kind, x.want))
		}
		t.Logf("%d of %d calls trap", traps, len(w.records)-1)
	})
}

// PuyaPy gives the same answers, except that a slice there moves bounds into
// range where TealGo traps, and that a loop over an array ends at once if the
// bounds are the wrong way round.
func TestM1PuyaSlices(t *testing.T) {
	dir := os.Getenv("M1_PUYA")
	if dir == "" {
		t.Skip("m1/run.sh found no PuyaPy")
	}
	load := func(name string) []byte { b, e := os.ReadFile(filepath.Join(dir, name)); check(t, e); return b }
	c := built(t, "slices")
	cost := [2]map[string][]int{{}, {}}
	other := 0
	for arm, code := range []pair{{load("Slices.approval.bin"), load("Slices.clear.bin")}, c.pair} {
		w := open(t, []string{"PuyaPy", "TealGo"}[arm], code)
		defer w.l.Close()
		create := w.create(0, 0, 0, 0, "")
		create.ExtraProgramPages = 1
		w.must("create", create)
		for i, x := range cutCases(t) {
			want := x.python
			if arm == 1 {
				want = x.want
			} else if (x.want == nil) != (want == nil) {
				other++
			}
			r := w.run(fmt.Sprint(i), w.app(1, x.sig, x.args...))
			if (r.FailureMessage == "") != (want != nil) {
				t.Fatalf("%s case %d %s: %s", w.arm, i, x.site, r.FailureMessage)
			}
			if want != nil {
				sameLogs(t, r, ret(t, x.kind, want))
			}
			if x.want != nil {
				cost[arm][x.sig] = append(cost[arm][x.sig], w.records[len(w.records)-1].Cost)
			}
		}
	}
	for _, sig := range []string{"cut(byte[],uint64,uint64)byte[]", "head(byte[],uint64)byte[]", "tail(byte[],uint64)byte[]", "middle(byte[])byte[]", "at(byte[],uint64)byte",
		"clip(byte[],uint64,uint64)byte[]", "starts(string,string)bool", "ends(string,string)bool", "within(string,string)bool", "find(byte[],byte[])bool",
		"known(string)(bool,bool,bool)", "three(string,string,string,string)string", "joined(string[],string)string",
		"joinedSize(string[],string)uint64", "fourSize(string,string)uint64", "joinedBytes(byte[][],byte[])byte[]", "joinedFixed(byte[][3],byte[])byte[]",
		"some(uint64[],uint64,uint64)uint64[]", "first(uint64[],uint64)uint64[]", "rest((bool,uint16)[4],uint64)(bool,uint16)[]"} {
		var most, sum [2]int
		for arm := range cost {
			for _, n := range cost[arm][method(sig)] {
				most[arm], sum[arm] = max(most[arm], n), sum[arm]+n
			}
		}
		t.Logf("cost of %s with PuyaPy and TealGo: peak %d and %d, sum %d and %d", sig, most[0], most[1], sum[0], sum[1])
	}
	t.Logf("puya-slices: %d groups, %d of them with another answer, bytes %d vs %d", len(cutCases(t)), other, len(load("Slices.approval.bin")), len(c.pair.approval))
}

func TestM1Pieces(t *testing.T) {
	fixture(t, "pieces", func(w *world, c *compiled) {
		create := w.create(0, 0, 0, 0, "")
		create.ExtraProgramPages = 1
		w.ends(c, "approve", "", create)
		text := func(b []byte) []byte { return encode(t, "string", string(b)) }
		digits := []byte("0123456789")

		order := method("order(byte[],uint64,uint64)byte[]")
		n := func(x uint64) string { return string(word(x)) }
		sameLogs(t, w.ends(c, "approve", "", w.app(1, order, text(digits), word(2), word(9))), n(0), n(2), n(9), ret(t, "byte[]", digits[2:9]))
		for _, x := range [][2]uint64{{3, 2}, {0, 10}, {10, 10}, {top, 0}, {top, top}} {
			r := w.ends(c, "trap", "Extract(b, seen(0), 9)[seen(i):seen(j)]", w.app(1, order, text(digits), word(x[0]), word(x[1])))
			sameLogs(t, r, n(0), n(x[0]), n(x[1])) // both bounds before the check
		}
		w.ends(c, "trap", "Extract(b, seen(0), 9)", w.app(1, order, text(digits[:8]), word(9), word(0)))

		fixed := method("fixed(byte[])void")
		for _, size := range []int{3, 4, 5, 200, 201, 299, 300, 320} {
			b := bytes.Repeat([]byte("abcdefg"), 60)[:size]
			call := w.app(1, fixed, text(b))
			arg := text(b)
			want := []string{string(b[3:]), string(b[1:3]) + string(b[:2])}
			site := map[int]string{3: "b[4:4]", 4: "b[5:end]", 201: "b[250:257]", 299: "b[254:300]"}[size]
			if site != "" {
				r := w.ends(c, "trap", site, call)
				sameLogs(t, r, append(want, string(arg[:2])+string(arg[2:4])+"nst")[:map[int]int{3: 0, 4: 3, 201: 2, 299: 2}[size]]...)
				continue
			}
			if size > 200 {
				want = append(want, string(b[250:257])+string(b[255:])+string(b[254:300]), string(b[256:])+string(b[256:260]), n(255_256))
			}
			want = append(want, string(arg[:2])+string(arg[2:4])+"nst", string(b[5:]), n(2*uint64(size)))
			sameLogs(t, w.ends(c, "approve", "", call), want...)
		}

		reversed := method("reversed(byte[],bool)byte[]")
		w.ends(c, "trap", "b[3:2]", w.app(1, reversed, text(digits), encode(t, "bool", true)))
		w.ends(c, "trap", "b[2:3]", w.app(1, reversed, text(digits[:2]), encode(t, "bool", false)))
		sameLogs(t, w.ends(c, "approve", "", w.app(1, reversed, text(digits), encode(t, "bool", false))), ret(t, "byte[]", digits[2:3]))

		some := method("some(uint64[],uint64,uint64)uint64[]")
		for _, size := range []uint64{0, 1, 4} {
			xs := []any{uint64(7), uint64(top), uint64(9), uint64(0)}[:size]
			for _, i := range []uint64{0, 1, 3, 4, 5, 1 << 61, top} {
				for _, j := range []uint64{0, 1, 3, 4, 5, 1 << 61, top} {
					call := w.app(1, some, encode(t, "uint64[]", xs), word(i), word(j))
					if i > j || j > size {
						w.ends(c, "trap", "xs[i:j]", call)
						continue
					}
					sameLogs(t, w.ends(c, "approve", "", call), ret(t, "uint64[]", xs[i:j]))
				}
			}
		}

		const row = "(bool,uint16)"
		rows := []any{[]any{true, uint16(1)}, []any{false, uint16(2)}, []any{true, uint16(3)}, []any{false, uint16(4)}}
		for i := range 6 {
			call := w.app(1, method("pairs("+row+"[4],uint64)("+row+"[],"+row+"[],"+row+"[])"), encode(t, row+"[4]", rows), word(uint64(i)))
			if i > 4 {
				w.ends(c, "trap", "xs[i:]", call)
				continue
			}
			sameLogs(t, w.ends(c, "approve", "", call), ret(t, "("+row+"[],"+row+"[],"+row+"[])", []any{rows[i:], rows[:i], rows[1:3]}))
		}
		key := []byte("abcdefghijklmnopqrstuvwxyz012345")
		for _, i := range []uint64{0, 1, 31, 32} {
			sameLogs(t, w.ends(c, "approve", "", w.app(1, method("key(byte[32],uint64)byte[]"), key, word(i))), ret(t, "byte[]", append(key[i:len(key):len(key)], "cd"...)))
		}
		w.ends(c, "trap", "k[i:]", w.app(1, method("key(byte[32],uint64)byte[]"), key, word(33)))

		for _, x := range [][2]string{{"", ""}, {"ab", ""}, {"ab", "ab"}, {"ab", "cab"}, {"cab", "ab"}, {"xay", "a"}} {
			a, b := []byte(x[0]), []byte(x[1])
			one := func(f func(a, b []byte) bool) bool { return f(a, b) != f(b, a) }
			odd := one(bytes.HasPrefix) || one(bytes.HasSuffix) || one(bytes.Contains)
			sameLogs(t, w.ends(c, "approve", "", w.app(1, method("other(byte[],byte[])(byte[],string,byte[],bool)"), text(a), text(b)), w.app(2, "")),
				ret(t, "(byte[],string,byte[],bool)", []any{[]byte(x[0] + "--" + x[1]), "", a, odd}))
		}

		// The separator stands twice between four bytes. The result may have 4096.
		large := method("large(uint64)uint64")
		sameLogs(t, w.ends(c, "approve", "", w.app(1, large, word(2046))), ret(t, "uint64", uint64(4096)))
		w.ends(c, "trap", `Join([2]bytes{a, b}, "--")`, w.app(1, large, word(2047))) // the first use names the routine

		// A budget of 16 calls searches about 800 bytes. An early end costs less.
		var group []tx.Transaction
		for range 15 {
			group = append(group, w.app(2, ""))
		}
		for _, size := range []uint64{0, 1, 800} {
			for _, last := range []bool{false, true} {
				call := w.app(1, method("search(uint64,bool)bool"), word(size), encode(t, "bool", last))
				sameLogs(t, w.ends(c, "approve", "", append([]tx.Transaction{call}, group...)...), ret(t, "bool", last))
			}
		}
	})
}

// TestM1LongestJoin is a test of its own, because the number of inner calls that
// buy the budget depends on the prices of the program version.
func TestM1LongestJoin(t *testing.T) {
	fixture(t, "pieces", func(w *world, c *compiled) {
		create := w.create(0, 0, 0, 0, "")
		create.ExtraProgramPages = 1
		w.ends(c, "approve", "", create)
		text := func(b []byte) []byte { return encode(t, "string", string(b)) }
		// A fixed array has no count in front, so 1,024 empty texts fit into a value.
		// The harness compares each cost with the manifest, which must count them all.
		w.must("fund", w.pay(0, 10_000_000))
		call := func(sig string, args ...[]byte) tx.Transaction {
			a := w.app(1, method(sig), args...)
			a.Fee.Raw = 200_000
			for range 8 {
				a.Boxes = append(a.Boxes, tx.BoxRef{Name: []byte("wide")})
			}
			return a
		}
		w.ends(c, "approve", "", call("fill()void"))
		if got := w.box("wide"); len(got) != 4096 {
			t.Fatal(len(got))
		}
		for _, sep := range []string{"", "ab"} {
			r := w.ends(c, "approve", "", call("ahead(uint64)void", word(90_000)), call("widest(byte[])uint64", text([]byte(sep))))
			if got := r.Txns[1].Txn.EvalDelta.Logs; len(got) != 1 || got[0] != ret(t, "uint64", uint64(1023*len(sep))) {
				t.Fatalf("%q", got)
			}
		}
		// A separator of five bytes makes 5,115.
		w.ends(c, "trap", "", call("ahead(uint64)void", word(90_000)), call("widest(byte[])uint64", text([]byte("abcde"))))
	})
}
