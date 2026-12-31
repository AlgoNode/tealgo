package tealtest_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/tealtest"
)

const zeroChild = `//tealgo:app
package child

//tealgo:bare create NoOp
func New() {}

//tealgo:method call UpdateApplication
func Update() {}

//tealgo:clear
func Clear() bool { return true }
`

const zeroParent = `//tealgo:app
package parent

var child = Program("child.go")

// Two programs that approve. An update cannot go back to an older version.
const old, yes = FromHex("0a8101"), FromHex("VERSION8101")

type Child interface { Update() }

//tealgo:bare create NoOp
func New() {}

//tealgo:method
func Make() uint64 { itxn.Submit(itxn.ApplicationCall{Program: child, Fee: 0}); return InnerField(0, CreatedApplicationID) }

//tealgo:method
func Embedded(id uint64) {
	itxn.Submit(itxn.ApplicationCall{ApplicationID: id, OnCompletion: 4, Program: child, ApplicationArgs: []bytes{Selector("update()void")}, Fee: 0})
}

//tealgo:method
func TypedEmbedded(id uint64) { Child{ApplicationID: id, OnCompletion: 4, Program: child, Fee: 0}.Update() }

//tealgo:method
func Typed(id uint64) { Child{OnCompletion: 4, ApprovalProgram: yes, ClearStateProgram: yes, Fee: 0, ApplicationID: id}.Update() }

//tealgo:method
func Values(id uint64) { itxn.Submit(itxn.ApplicationCall{ApplicationID: id, OnCompletion: 4, ApprovalProgram: yes, ClearStateProgram: yes, Fee: 0}) }

//tealgo:method
func Pages(id uint64) {
	itxn.Submit(itxn.ApplicationCall{ApprovalProgramPages: []bytes{yes}, ClearStateProgramPages: []bytes{yes}, OnCompletion: 4, ApplicationID: id, Fee: 0})
}

//tealgo:method
func Action(id, action uint64) {
	itxn.Submit(itxn.ApplicationCall{ApplicationID: id, OnCompletion: action, ApprovalProgram: yes, ClearStateProgram: yes, Fee: 0})
}

//tealgo:method
func Plain(id uint64) { itxn.Submit(itxn.ApplicationCall{ApplicationID: id, Fee: 0}) }

//tealgo:method
func PlainTyped(id uint64) { Child{ApplicationID: id, OnCompletion: 4, Fee: 0}.Update() }

//tealgo:method
func Sized(id uint64) { itxn.Submit(itxn.ApplicationCall{ApplicationID: id, GlobalNumUint: 1, ExtraProgramPages: 1, Fee: 0}) }

//tealgo:method
func Named(id, other uint64) { itxn.Submit(itxn.ApplicationCall{ApplicationID: id, Applications: []uint64{other}, Fee: 0}) }

//tealgo:method
func Low(id uint64) {
	InnerBegin(appl)
	InnerSet(ApplicationID, id)
	InnerSet(OnCompletion, 4)
	InnerSet(ApprovalProgram, old)
	InnerSet(ClearStateProgram, old)
	InnerFee(0)
	InnerSubmit()
}

//tealgo:method
func LowEmbedded(id uint64) {
	InnerBegin(appl)
	InnerSet(ApplicationID, id)
	InnerSet(OnCompletion, 4)
	InnerSet(ApprovalProgram, child.Approval())
	InnerSet(ClearStateProgram, child.Clear())
	InnerAppend(ApplicationArgs, Selector("update()void"))
	InnerFee(0)
	InnerSubmit()
}

//tealgo:clear
func Clear() bool { return true }
`

// The node takes the application 0 from a program if the call lists it. With
// programs it makes a new application then, if that accepts the call. A literal
// that names an application does not come that far. Without programs the node
// refuses the zero itself.
func TestApplicationOfZero(t *testing.T) {
	const message = "ApplicationID is zero, which would create an application"
	for _, version := range []int{14, 13} {
		dir := t.TempDir()
		for name, text := range map[string]string{"go.mod": "module example.com/zero\n", "child.go": zeroChild,
			"parent.go": strings.ReplaceAll(zeroParent, "VERSION", fmt.Sprintf("%02x", version))} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		for _, plain := range []bool{false, true} {
			t.Run(strconv.Itoa(version)+map[bool]string{true: " not optimized"}[plain], func(t *testing.T) {
				node := tealtest.StartAVM(t, version)
				app, err := node.Create(tealtest.BuildWith(t, filepath.Join(dir, "parent.go"), compiler.Options{AVM: version, Plain: plain}), node.Faucet, "")
				if err != nil {
					t.Fatal(err)
				}
				node.Execute(t, node.Payment(t, node.Faucet, app.Address(), 2_000_000))
				made, err := app.Do(node.Faucet, 2000, "make")
				if err != nil {
					t.Fatal(err)
				}
				id := made.(uint64)
				const listed, unavailable, empty, notUpdate = true, "unavailable App 0", "invalid program (empty)", "programs may only be specified during application creation or update"
				for _, c := range []struct {
					method string
					args   []any
					listed bool
					fails  string
					more   uint64 // applications that the call creates
				}{
					{"embedded", []any{0}, listed, message, 0}, {"embedded", []any{0}, false, message, 0}, {"typedEmbedded", []any{0}, listed, message, 0}, {"typedEmbedded", []any{0}, false, message, 0},
					{"typed", []any{0}, listed, message, 0}, {"values", []any{0}, listed, message, 0}, {"values", []any{0}, false, message, 0}, {"pages", []any{0}, listed, message, 0},
					{"action", []any{0, 4}, listed, message, 0}, {"action", []any{0, 0}, listed, message, 0},
					// Without programs.
					{"plain", []any{0}, listed, empty, 0}, {"plain", []any{0}, false, unavailable, 0}, {"plainTyped", []any{0}, listed, empty, 0}, {"plainTyped", []any{0}, false, unavailable, 0},
					{"sized", []any{0}, listed, empty, 0}, {"sized", []any{0}, false, unavailable, 0},
					// The low-level operations do what the ledger does.
					{"low", []any{0}, listed, "", 1}, {"low", []any{0}, false, unavailable, 0}, {"lowEmbedded", []any{0}, listed, "logic eval error", 0}, {"lowEmbedded", []any{0}, false, unavailable, 0},
					// An application that exists.
					{"action", []any{id, 0}, listed, notUpdate, 0}, {"action", []any{id, 5}, listed, notUpdate, 0},
					{"embedded", []any{id}, listed, "", 0}, {"typedEmbedded", []any{id}, listed, "", 0}, {"typed", []any{id}, listed, "", 0}, {"values", []any{id}, listed, "", 0}, {"pages", []any{id}, listed, "", 0},
					{"action", []any{id, 4}, listed, "", 0}, {"plain", []any{id}, listed, "", 0}, {"plainTyped", []any{id}, listed, empty, 0}, {"named", []any{id, 0}, listed, "", 0},
				} {
					before, err := node.Algod.AccountInformation(app.Address().String()).Do(context.Background())
					if err != nil {
						t.Fatal(err)
					}
					p, err := app.Params(node.Faucet, c.method, c.args...)
					if err != nil {
						t.Fatal(err)
					}
					p.SuggestedParams.Fee = 2000
					if c.listed {
						p.ForeignApps = []uint64{0, id}
					}
					_, err = app.Send(p)
					var f *tealtest.Failure
					if (err != nil) != (c.fails != "") || err != nil && !strings.Contains(err.Error(), c.fails) || c.fails == message && (!errors.As(err, &f) || f.Message != message) {
						t.Errorf("%+v: %v", c, err)
					}
					after, err := node.Algod.AccountInformation(app.Address().String()).Do(context.Background())
					if err != nil || after.MinBalance != before.MinBalance+c.more*100_000 || uint64(len(after.CreatedApps)) != uint64(len(before.CreatedApps))+c.more {
						t.Errorf("%+v: %d and %d applications, minimum balance %d and %d, %v", c, len(before.CreatedApps), len(after.CreatedApps), before.MinBalance, after.MinBalance, err)
					}
				}
			})
		}
	}
}
