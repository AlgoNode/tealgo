//go:build goavm_m0

package logic

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/algorand/go-algorand/data/basics"
	tx "github.com/algorand/go-algorand/data/transactions"
)

// routeList is a contract of m1/routers.
type routeList struct {
	Miss, Action string
	Routes       []struct {
		Name, Signature string
		Args            int
		Trailing        bool
		Allowed         [2]uint
	}
}

// answer follows section 3 of the specification: selector, phase and action,
// then the number of arguments. It returns the outcome and the route.
func (r *routeList) answer(phase int, action tx.OnCompletion, selector string, args int) (outcome, route string) {
	refused := map[string]string{"trap": "trap", "reject": "false"}
	for _, x := range r.Routes {
		allows := x.Allowed[phase]>>action&1 != 0
		switch {
		case args == 0 && x.Signature == "" && allows:
			return "approve", x.Name
		case args == 0 || x.Signature == "" || string(unhex(method(x.Signature))) != selector:
		case !allows:
			return refused[r.Action], ""
		case args < x.Args || args > x.Args && !x.Trailing:
			return "trap", ""
		default:
			return "approve", x.Name
		}
	}
	return refused[r.Miss], ""
}

// Every route of random contracts under every action, for a creation and a
// call, with the right and wrong numbers of arguments and strange selectors.
// Nothing is committed, so all calls see the same state.
func TestM1Routers(t *testing.T) {
	dirs, e := filepath.Glob(filepath.Join(os.Getenv("M1_BUILD"), "route[0-9]*"))
	check(t, e)
	if len(dirs) == 0 {
		t.Fatal("no generated contracts")
	}
	const shards = 4
	var approved, calls atomic.Int64
	t.Run("shards", func(t *testing.T) {
		for i := range shards {
			t.Run(strconv.Itoa(i), func(t *testing.T) {
				t.Parallel()
				var w *world
				for j := i; j < len(dirs); j += shards {
					name := filepath.Base(dirs[j])
					c := built(t, name)
					if w == nil {
						w = open(t, "TealGo", c.pair)
						defer w.l.Close()
					}
					w.code, w.id = c.pair, 0
					// The first program lets account 3 opt in.
					w.setup("txn ApplicationID\nbnz ready\n", 0, 0)
					in := w.app(3, "")
					in.OnCompletion = tx.OptInOC
					w.must("opt in", in)
					w.update()
					w.records = slices.Delete(w.records, len(w.records)-3, len(w.records))
					n, ok := routeCalls(t, w, c, name)
					calls.Add(n)
					approved.Add(ok)
				}
				save(t, "TestM1Routers-"+strconv.Itoa(i), w.records)
			})
		}
	})
	t.Logf("%d routers, %d calls, %d approved", len(dirs), calls.Load(), approved.Load())
}

func routeCalls(t *testing.T, w *world, c *compiled, name string) (calls, approved int64) {
	var model routeList
	check(t, json.Unmarshal(buildFile(t, name, "calls.json"), &model))
	type first struct {
		selector string
		args     []int
	}
	list := []first{{"", []int{0}}, {"\x00\x01\x02\x03", []int{1, 2}}, {"", []int{1}}}
	for _, r := range model.Routes {
		if r.Signature == "" {
			continue
		}
		s := string(unhex(method(r.Signature)))
		counts := []int{r.Args}
		for _, n := range []int{1, r.Args - 1, r.Args + 1} {
			if n > 0 && n <= 16 && !slices.Contains(counts, n) {
				counts = append(counts, n)
			}
		}
		// The last two are what a program could confuse with the selector.
		list = append(list, first{s, counts}, first{s[:3], []int{r.Args}}, first{s + string(rune(r.Args)), []int{1, r.Args}})
	}
	for phase := range 2 {
		for _, action := range []tx.OnCompletion{tx.NoOpOC, tx.OptInOC, tx.CloseOutOC, tx.UpdateApplicationOC, tx.DeleteApplicationOC} {
			for _, x := range list {
				for _, n := range x.args {
					a := w.app(1, "")
					if phase == 1 {
						a = w.create(0, 0, 0, 0, "")
					} else if action == tx.CloseOutOC {
						a = w.app(3, "")
					}
					a.OnCompletion, a.ApplicationArgs = action, nil
					if action == tx.UpdateApplicationOC {
						a.ApprovalProgram, a.ClearStateProgram = w.code.approval, w.code.clear
					}
					for k := range n {
						arg := []byte{0} // a valid uint8
						if k == 0 {
							arg = []byte(x.selector)
						}
						a.ApplicationArgs = append(a.ApplicationArgs, arg)
					}
					target := []basics.AppIndex{w.id, 0}[phase]
					what := fmt.Sprintf("%s phase %d action %d selector %x args %d", name, phase, action, x.selector, n)
					signed := w.sign([]tx.Transaction{a})
					res, e := w.simulate(signed)
					check(t, e)
					r := res.TxnGroups[0]
					got := observe(target, w.code, what, signed, r, w.now(), "", "")
					outcome, route := model.answer(phase, action, x.selector, n)
					if got.Result.Outcome != outcome {
						t.Fatalf("%s: %s, want %s: %s", what, got.Result.Outcome, outcome, r.FailureMessage)
					}
					switch outcome {
					case "approve":
						approved++
						sameLogs(t, r, route)
					case "trap":
						if got.Result.Site = c.site(t, failurePC(got)); got.Result.Site != "package "+name {
							t.Fatalf("%s failed at %q", what, got.Result.Site)
						}
					}
					calls++
					got.Trace, got.Signed = nil, nil
					w.records = append(w.records, got)
				}
			}
		}
	}
	return calls, approved
}
