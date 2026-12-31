package tealtest_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/tealtest"
	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/types"
)

// safe calls the functions of the package closing through testdata/closing.go.
// What they must do comes from the ledger.
type safe struct {
	*testing.T
	node        *tealtest.Node
	app         *tealtest.App
	user, other crypto.Account
}

func (s safe) gives(want any, fees uint64, method string, args ...any) {
	s.Helper()
	got, err := s.app.Do(s.user, fees, method, args...)
	if err != nil || fmt.Sprint(got) != fmt.Sprint(want) {
		s.Errorf("%s: got %v, %v, want %v", method, got, err, want)
	}
}

// fails wants the text of an assertion, or a part of the refusal of the ledger.
func (s safe) fails(why string, fees uint64, method string, args ...any) {
	s.Helper()
	got, err := s.app.Do(s.user, fees, method, args...)
	var f *tealtest.Failure
	if err == nil || !(errors.As(err, &f) && f.Message == why) && !strings.Contains(err.Error(), why) {
		s.Errorf("%s: got %v, want a failure with %q, not %v", method, got, why, err)
	}
}

func TestClosing(t *testing.T) {
	for _, version := range []int{13, 14} {
		t.Run(fmt.Sprint("AVM", version), func(t *testing.T) {
			t.Parallel()
			node := tealtest.StartAVM(t, version)
			contract := tealtest.BuildWith(t, "testdata/closing.go", compiler.Options{AVM: version})
			user, other := node.Account(t, 100_000_000), node.Account(t, 100_000_000)
			for name, check := range map[string]func(safe){"Asset": safe.asset, "Account": safe.account} {
				t.Run(name, func(t *testing.T) {
					check(safe{t, node, must[*tealtest.App](t)(node.Create(contract, user, "create")), user, other})
				})
			}
		})
	}
}

func (s safe) asset() {
	coin, second := s.node.Asset(s, s.user, 1_000), s.node.Asset(s, s.user, 1_000)
	home, to := s.app.Address(), s.other.Address
	s.node.Pay(s, home, 302_000)
	s.gives(nil, 2, "join", coin)
	s.gives(nil, 2, "join", second)
	s.node.Execute(s, s.node.Transfer(s, s.user, home, coin, 300), s.node.Transfer(s, s.user, home, second, 5))
	s.fails("closes to the zero address", 2, "leave", coin, types.Address{}, 0)
	s.fails("receiver error: must optin", 2, "leave", coin, to, 0)
	s.node.Execute(s, s.node.Transfer(s, s.other, to, coin, 0))
	s.fails("too small (needs 1mA more)", 1, "leave", coin, to, 0)
	s.gives(nil, 2, "leave", coin, to, 0)
	if got := s.node.Units(s, to, coin); got != 300 {
		s.Errorf("the receiver has %d units", got)
	}
	if got := s.node.Units(s, home, second); got != 5 {
		s.Errorf("%d units of the other asset are left", got)
	}
	if got := s.node.Balance(s, home); got != 302_000 {
		s.Errorf("the group paid the fee, but the application has %d", got)
	}
	s.fails("asset "+fmt.Sprint(coin)+" not present in account", 2, "leave", coin, to, 0)
	s.gives(nil, 2, "join", coin) // it can come back, here with nothing to give and a fee of its own
	s.gives(nil, 1, "leave", coin, s.user.Address, 1_500)
	if got := s.node.Balance(s, home); got != 300_500 {
		s.Errorf("the application paid 1,500 and has %d", got)
	}
}

func (s safe) account() {
	home, to := s.app.Address(), crypto.GenerateAccount().Address
	s.node.Pay(s, home, 1_000_000)
	s.fails("closes to the zero address", 2, "empty", types.Address{}, 0)
	s.fails("cannot close account to its sender", 2, "empty", home, 0)
	s.fails("too small (needs 1mA more)", 1, "empty", to, 0)
	coin := s.node.Asset(s, s.user, 9)
	s.gives(nil, 2, "join", coin)
	s.fails("1 outstanding assets", 2, "empty", to, 0)
	s.gives(nil, 2, "leave", coin, s.user.Address, 0)
	s.gives(nil, 1, "keep", 1, []byte("x"))
	s.fails("1 boxes", 2, "empty", to, 0)
	before := s.node.Balance(s, home)
	s.fails("overspend", 2, "empty", to, before+1)
	s.gives(nil, 1, "remove", 1)
	s.gives(nil, 1, "empty", to, 2_000)
	if left, got := s.node.Balance(s, home), s.node.Balance(s, to); left != 0 || got != before-2_000 {
		s.Errorf("%d are left, the receiver has %d of %d", left, got, before)
	}
	// The application still answers, and its account can come back.
	s.gives(false, 1, "holds", 1)
	s.node.Pay(s, home, 100_000)
	s.gives(nil, 2, "empty", to, 0)
	if got := s.node.Balance(s, to); got != before+98_000 {
		s.Errorf("the receiver has %d after the second time", got)
	}
}
