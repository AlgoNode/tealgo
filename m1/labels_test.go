//go:build goavm_m0

package logic

import (
	"fmt"
	"testing"

	tx "github.com/algorand/go-algorand/data/transactions"
)

// One match instruction holds 255 labels. These contracts have 260 methods and
// a switch with 520 cases, so they need two and three.
func TestM1Labels(t *testing.T) {
	c := built(t, "methods")
	w := open(t, "TealGo", c.pair)
	defer w.l.Close()
	deploy := func(name string) {
		w.code, w.id = built(t, name).pair, 0
		create := w.create(0, 0, 0, 0, "")
		create.ExtraProgramPages = 3
		w.must(name, create)
	}
	calls := 0
	ask := func(signature string, want uint64, args ...[]byte) {
		t.Helper()
		calls++
		group := []tx.Transaction{w.app(1, method(signature), args...)}
		if len(args) > 0 {
			// A match costs two units for each label, so cheaper calls lend budget.
			for sender := range 3 {
				group = append(group, w.app(sender, method(signature), word(0)))
			}
		}
		r := w.run(signature, group...)
		if out := w.records[len(w.records)-1].Result.Outcome; out != "approve" {
			t.Fatalf("%s: %s %s", signature, out, r.FailureMessage)
		}
		if got := logs(r); len(got) != 1 || string(got[0]) != string(word(want)) {
			t.Fatalf("%s: logs %x, want %d", signature, got, want)
		}
	}
	deploy("methods")
	for i := range uint64(260) {
		ask(fmt.Sprintf("m%d()void", i), i)
	}
	w.run("unknown", w.app(1, method("m260()void")))
	if out := w.records[len(w.records)-1].Result.Outcome; out != "trap" {
		t.Fatal("unknown method:", out)
	}
	deploy("cases")
	for _, x := range []uint64{0, 1, 254, 255, 256, 509, 510, 511, 519} {
		ask("pick(uint64)void", x*7+1, word(x))
	}
	for _, x := range []uint64{520, 1 << 40} {
		ask("pick(uint64)void", 0, word(x))
	}
	t.Logf("%d programs, %d calls", 2, calls)
}
