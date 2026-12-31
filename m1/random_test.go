//go:build goavm_m0

package logic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	tx "github.com/algorand/go-algorand/data/transactions"
)

// Generated programs carry logs computed without the compiler.
func TestM1Random(t *testing.T) {
	dirs, e := filepath.Glob(filepath.Join(os.Getenv("M1_BUILD"), "random*"))
	check(t, e)
	if len(dirs) == 0 {
		t.Fatal("no generated programs")
	}
	selector := method("run(uint64,uint64,bool)(uint64,bool)")
	// Each shard owns a ledger.
	const shards = 8
	var traps, calls atomic.Int64
	t.Run("shards", func(t *testing.T) {
		for i := range shards {
			t.Run(strconv.Itoa(i), func(t *testing.T) {
				t.Parallel()
				var mine []string
				for j := i; j < len(dirs); j += shards {
					mine = append(mine, dirs[j])
				}
				w := runRandom(t, selector, mine, &traps, &calls)
				for i := range w.records {
					r := &w.records[i]
					r.Signed, r.Trace = nil, nil // too large to keep
					// The state digest covers the programs of all earlier shard members.
					r.Result.Before, r.Result.After = "", ""
				}
				save(t, "TestM1Random-"+strconv.Itoa(i), w.records)
			})
		}
	})
	t.Logf("%d programs, %d calls, %d expected traps", len(dirs), calls.Load(), traps.Load())
	if traps.Load() == 0 || traps.Load() == calls.Load() {
		t.Fatal("generator lost one outcome")
	}
}

func runRandom(t *testing.T, selector string, dirs []string, traps, calls *atomic.Int64) *world {
	var w *world
	for _, dir := range dirs {
		name := filepath.Base(dir)
		data, e := os.ReadFile(filepath.Join(dir, "calls.json"))
		check(t, e)
		var list []struct {
			Args, Logs   []string
			Trap, Reject bool
		}
		check(t, json.Unmarshal(data, &list))
		c := built(t, name)
		if w == nil {
			w = open(t, "TealGo", c.pair)
			t.Cleanup(w.l.Close)
		}
		w.code, w.id = c.pair, 0
		create := w.create(0, 0, 0, 0, "")
		if strings.HasPrefix(name, "random-forms") {
			create = w.create(5, 1, 0, 0, "")
		}
		create.ExtraProgramPages = 3
		w.must(name, create)
		for i, call := range list {
			var args [][]byte
			for _, a := range call.Args {
				args = append(args, unhex(a))
			}
			// Three bare calls pool enough budget for the largest program.
			group := []tx.Transaction{w.app(1, selector, args...), w.app(1, ""), w.app(2, ""), w.app(3, "")}
			for strings.HasPrefix(name, "random-") && len(group) < 16 {
				group = append(group, w.app(1+len(group)%3, "")) // nested loops over arrays take more
			}
			r := w.run(name, group...)
			calls.Add(1)
			last := &w.records[len(w.records)-1]
			outcome := last.Result.Outcome
			if call.Trap {
				traps.Add(1)
				if outcome != "trap" {
					t.Fatalf("%s call %d: %s, want trap: %s", name, i, outcome, r.FailureMessage)
				}
				last.Result.Site = c.site(t, failurePC(*last))
				continue
			}
			if call.Reject {
				if outcome != "false" {
					t.Fatalf("%s call %d: %s, want reject: %s", name, i, outcome, r.FailureMessage)
				}
				continue
			}
			if outcome != "approve" {
				t.Fatalf("%s call %d: %s", name, i, r.FailureMessage)
			}
			var got []string
			for _, l := range logs(r) {
				got = append(got, hexOf(l))
			}
			if strings.Join(got, ",") != strings.Join(call.Logs, ",") {
				t.Fatalf("%s call %d: logs %v, want %v", name, i, got, call.Logs)
			}
		}
	}
	return w
}
