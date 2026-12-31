package tealtest_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/tealtest"
)

const zeroSource = `//tealgo:app
package zero

//tealgo:bare create NoOp
func New() {}

//tealgo:method
func Make() uint64 { itxn.Submit(itxn.AssetConfig{Total: 5, Manager: app.Address, Fee: 0}); return InnerField(0, CreatedAssetID) }

//tealgo:method
func Destroy(id uint64) { itxn.Submit(itxn.AssetConfig{Asset: id, Fee: 0}) }

//tealgo:method
func Change(id uint64) {
	itxn.Submit(itxn.AssetConfig{Asset: id, Manager: app.Address, Reserve: Zero(), Freeze: Zero(), Clawback: Zero(), Fee: 0})
}

//tealgo:method
func Low(id uint64) { InnerBegin(acfg); InnerSet(ConfigAsset, id); InnerFee(0); InnerSubmit() }

//tealgo:clear
func Clear() bool { return true }
`

// The node takes the asset 0 from a program if the call lists it, which every
// caller can do, and makes a new asset. A literal that names an asset does not.
func TestAssetOfZero(t *testing.T) {
	const message = "Asset is zero, which would create an asset"
	file := filepath.Join(t.TempDir(), "zero.go")
	if err := os.WriteFile(file, []byte(zeroSource), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, version := range []int{14, 13} {
		for _, plain := range []bool{false, true} {
			t.Run(strconv.Itoa(version)+map[bool]string{true: " not optimized"}[plain], func(t *testing.T) {
				node := tealtest.StartAVM(t, version)
				app, err := node.Create(tealtest.BuildWith(t, file, compiler.Options{AVM: version, Plain: plain}), node.Faucet, "")
				if err != nil {
					t.Fatal(err)
				}
				node.Execute(t, node.Payment(t, node.Faucet, app.Address(), 1_000_000))
				id, err := app.Do(node.Faucet, 2000, "make")
				if err != nil {
					t.Fatal(err)
				}
				for _, c := range []struct {
					method string
					id     uint64
					listed bool
					fails  string
					assets int
				}{
					{"destroy", 0, false, message, 1}, {"destroy", 0, true, message, 1}, {"change", 0, false, message, 1}, {"change", 0, true, message, 1},
					{"low", 0, false, "unavailable Asset 0", 1}, {"low", 0, true, "", 2},
					{"change", id.(uint64), true, "", 2}, {"destroy", id.(uint64), true, "", 1},
				} {
					p, err := app.Params(node.Faucet, c.method, c.id)
					if err != nil {
						t.Fatal(err)
					}
					p.SuggestedParams.Fee = 2000
					if c.listed {
						p.ForeignAssets = []uint64{c.id}
					}
					_, err = app.Send(p)
					var f *tealtest.Failure
					if (err != nil) != (c.fails != "") || err != nil && (!errors.As(err, &f) || !strings.Contains(err.Error(), c.fails) || c.fails == message && f.Message != message) {
						t.Errorf("%+v: %v", c, err)
					}
					info, err := node.Algod.AccountInformation(app.Address().String()).Do(context.Background())
					if err != nil || len(info.CreatedAssets) != c.assets {
						t.Errorf("%+v: %d assets, %v", c, len(info.CreatedAssets), err)
					}
				}
			})
		}
	}
}
