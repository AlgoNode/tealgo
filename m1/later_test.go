//go:build goavm_m0

package logic

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tx "github.com/algorand/go-algorand/data/transactions"
)

// The contract later.go is also a program of Go. later.json has what each
// method logs there for every pair of numbers below 4, or "fail". TestLaterAsInGo
// of the compiler writes that file and keeps it up to date.
func TestM1Later(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(os.Getenv("GOAVM_ROOT"), "m1/testdata/later.json"))
	check(t, err)
	var all map[string][]string
	check(t, json.Unmarshal(data, &all))
	name := "later"
	if m := os.Getenv("M1_MUTANT"); m != "" {
		name = m
	}
	fixture(t, name, func(w *world, c *compiled) {
		create := w.create(0, 0, 0, 0, method("set_up()void"))
		create.ExtraProgramPages = 3
		w.ends(c, "approve", "", create)
		lend := w.app(9, method("lend()void"))
		calls, failed := 0, 0
		for _, m := range slices.Sorted(maps.Keys(all)) {
			signature := strings.ToLower(m[:1]) + m[1:] + "(uint64,uint64)void"
			for k, want := range all[m] {
				group := []tx.Transaction{w.app(1, method(signature), word(uint64(k/4)), word(uint64(k%4)))}
				for i := range 7 {
					more := lend
					more.Sender = w.addrs[i%8+1]
					more.Note = word(uint64(i))
					group = append(group, more)
				}
				calls++
				if want == "fail" {
					failed++
					w.ends(c, "trap", "", group...)
					continue
				}
				var logs []string
				if want != "" {
					for _, log := range strings.Split(want, ",") {
						logs = append(logs, string(unhex(log)))
					}
				}
				sameLogs(t, w.ends(c, "approve", "", group...), logs...)
			}
		}
		if len(all) == 0 || failed == 0 || failed == calls {
			t.Fatalf("%d calls of %d methods, %d of them fail", calls, len(all), failed)
		}
	})
}
