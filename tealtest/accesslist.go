package tealtest

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/algorand/go-algorand-sdk/v2/client/v2/common/models"
	"github.com/algorand/go-algorand-sdk/v2/transaction"
	"github.com/algorand/go-algorand-sdk/v2/types"
)

// MaxAccess is the number of references that an access list can hold.
const MaxAccess = 16

// WithAccess returns the call with an access list, the newer alternative to the
// separate lists of accounts, applications, assets and boxes. The node simulates
// the call and tells what it uses, so the state must be the one that the call
// will find. References that p has already stay. If the contract refuses the
// simulated call, the error is a *Failure.
//
// A method with a parameter of type account, asset or application cannot be
// called with an access list.
func (a *App) WithAccess(p transaction.AddMethodCallParams) (transaction.AddMethodCallParams, error) {
	p.UseAccess = true
	// A call without any reference follows the rules of the separate lists, so the
	// first round can find less than the call needs. The next one finds the rest.
	var most uint64
	for more := true; more; {
		used, err := a.unnamed(p, true)
		if err != nil {
			return p, err
		}
		more = name(&p, used)
		most = 0
		for _, u := range used {
			most += u.ExtraBoxRefs
		}
	}
	if len(p.ForeignAccounts)+len(p.ForeignApps)+len(p.ForeignAssets)+len(p.BoxReferences)+len(p.Holdings)+len(p.Locals) == 0 {
		p = withEmpty(p, 1) // else it would have no access list
	}
	// Each reference to a box, also to none, lets the group read and write 2,048
	// bytes. For writes the node counts only the separate list of boxes and so asks
	// for too many. The strict rules tell how many the call needs.
	for n := uint64(0); ; n++ {
		full := withEmpty(p, n)
		if _, err := a.unnamed(full, false); err == nil || n == most {
			return full, err
		}
	}
}

// withEmpty returns the call with n more empty box references.
func withEmpty(p transaction.AddMethodCallParams, n uint64) transaction.AddMethodCallParams {
	p.BoxReferences = append(slices.Clip(p.BoxReferences), make([]types.AppBoxReference, n)...)
	return p
}

// unnamed simulates one call. If allowed, it can use what it has no reference
// for, and the result tells what that was.
func (a *App) unnamed(p transaction.AddMethodCallParams, allowed bool) ([]models.SimulateUnnamedResourcesAccessed, error) {
	var group transaction.AtomicTransactionComposer
	if err := Add(&group, p); err != nil {
		return nil, err
	}
	built, err := group.BuildGroup()
	if err != nil {
		return nil, err
	}
	if n := len(built[len(built)-1].Txn.Access); n > MaxAccess {
		return nil, fmt.Errorf("the call needs %d references, but an access list holds %d", n, MaxAccess)
	}
	done, err := group.Simulate(context.Background(), a.Node.Algod, models.SimulateRequest{AllowUnnamedResources: allowed})
	if err != nil {
		return nil, err
	}
	result := done.SimulateResponse.TxnGroups[0]
	if result.FailureMessage != "" {
		err := errors.New(result.FailureMessage)
		if a.ID == 0 {
			return nil, a.Node.explain(err, a.Contract)
		}
		return nil, a.Node.Explain(err)
	}
	used := []models.SimulateUnnamedResourcesAccessed{result.UnnamedResourcesAccessed}
	for _, tx := range result.TxnResults {
		used = append(used, tx.UnnamedResourcesAccessed)
	}
	return used, nil
}

// name adds references for what was used and reports whether there was anything.
func name(p *transaction.AddMethodCallParams, all []models.SimulateUnnamedResourcesAccessed) (more bool) {
	account := func(address string) string {
		if address == p.Sender.String() {
			return "" // needs no reference of its own
		}
		return address
	}
	// The slices can belong to the caller.
	p.ForeignAccounts, p.ForeignApps, p.ForeignAssets = slices.Clip(p.ForeignAccounts), slices.Clip(p.ForeignApps), slices.Clip(p.ForeignAssets)
	p.Holdings, p.Locals, p.BoxReferences = slices.Clip(p.Holdings), slices.Clip(p.Locals), slices.Clip(p.BoxReferences)
	for _, used := range all {
		more = more || len(used.Accounts)+len(used.Apps)+len(used.Assets)+len(used.AssetHoldings)+len(used.AppLocals)+len(used.Boxes) > 0
		p.ForeignAccounts = append(p.ForeignAccounts, used.Accounts...)
		p.ForeignApps = append(p.ForeignApps, used.Apps...)
		p.ForeignAssets = append(p.ForeignAssets, used.Assets...)
		for _, h := range used.AssetHoldings {
			p.Holdings = append(p.Holdings, types.AppHoldingRef{Asset: h.Asset, Address: account(h.Account)})
		}
		for _, l := range used.AppLocals {
			p.Locals = append(p.Locals, types.AppLocalsRef{App: l.App, Address: account(l.Account)})
		}
		for _, b := range used.Boxes {
			p.BoxReferences = append(p.BoxReferences, types.AppBoxReference{AppID: b.App, Name: b.Name})
		}
	}
	return more
}
