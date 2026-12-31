package tealtest_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/tealtest"
	"github.com/algorand/go-algorand-sdk/v2/client/v2/common/models"
	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/transaction"
	"github.com/algorand/go-algorand-sdk/v2/types"
)

const smartFile = "../stdlib/testdata/smartasa.go"

// setup is a configuration in the order of the arguments of ARC-20.
type setup struct {
	total                              uint64
	decimals                           uint32
	defaultFrozen                      bool
	unit, name, url                    string
	hash                               []byte
	manager, reserve, freeze, clawback types.Address
}

func (c setup) args() []any {
	return []any{c.total, c.decimals, c.defaultFrozen, c.unit, c.name, c.url, c.hash, c.manager, c.reserve, c.freeze, c.clawback}
}

type smart struct {
	t     *testing.T
	node  *tealtest.Node
	app   *tealtest.App
	asset uint64
}

func (s smart) call(from crypto.Account, about []types.Address, method string, args ...any) (any, [][]byte, error) {
	s.t.Helper()
	p := must[transaction.AddMethodCallParams](s.t)(s.app.Params(from, method, args...))
	p.SuggestedParams.Fee = 2000
	if method == "asset_create" {
		p.SuggestedParams.Fee = 3000 // one more for the budget
	}
	for _, who := range append([]types.Address{from.Address}, about...) {
		p.BoxReferences = append(p.BoxReferences, box("frozen", who))
	}
	if s.asset != 0 {
		p.ForeignAssets = []uint64{s.asset}
	}
	r, err := s.app.Send(p)
	if err != nil {
		return nil, nil, err
	}
	return r.ReturnValue, r.TransactionInfo.Logs, nil
}

// fails wants a refusal with its message.
func (s smart) fails(what, message string, err error) {
	s.t.Helper()
	var f *tealtest.Failure
	if !errors.As(err, &f) || f.Message != message {
		s.t.Errorf("%s: want %q, got %v", what, message, err)
	}
}

func (s smart) ok(what string, err error) {
	s.t.Helper()
	if err != nil {
		s.t.Errorf("%s: %v", what, err)
	}
}

func (s smart) params() models.AssetParams {
	s.t.Helper()
	return must[models.Asset](s.t)(s.node.Algod.GetAssetByID(s.asset).Do(context.Background())).Params
}

func (s smart) held(who types.Address) uint64 {
	s.t.Helper()
	info, err := s.node.Algod.AccountAssetInformation(who.String(), s.asset).Do(context.Background())
	if err != nil {
		s.t.Fatal(err)
	}
	return info.AssetHolding.Amount
}

// send signs a plain transaction, such as an opt-in.
func (s smart) send(from crypto.Account, tx types.Transaction, err error) error {
	s.t.Helper()
	if err != nil {
		s.t.Fatal(err)
	}
	_, signed, err := crypto.SignTransaction(from.PrivateKey, tx)
	if err != nil {
		s.t.Fatal(err)
	}
	_, err = s.node.Algod.SendRawTransaction(signed).Do(context.Background())
	return err
}

func (s smart) suggested() types.SuggestedParams {
	s.t.Helper()
	return must[types.SuggestedParams](s.t)(s.node.Algod.SuggestedParams().Do(context.Background()))
}

func (s smart) optIn(who crypto.Account) {
	s.t.Helper()
	tx, err := transaction.MakeAssetAcceptanceTxn(who.Address.String(), nil, s.suggested(), s.asset)
	s.ok("opt in", s.send(who, tx, err))
}

func TestSmartASA(t *testing.T) {
	for _, version := range []int{13, 14} {
		for _, frozen := range []bool{false, true} {
			t.Run(fmt.Sprintf("AVM%d/%v", version, frozen), func(t *testing.T) {
				t.Parallel()
				testSmart(t, version, frozen)
			})
		}
	}
}

func testSmart(t *testing.T, version int, defaultFrozen bool) {
	const limit = 1000
	node := tealtest.StartAVM(t, version)
	contract := tealtest.BuildWith(t, smartFile, compiler.Options{AVM: version})
	var who [7]crypto.Account
	for i := range who {
		who[i] = node.Account(t, 100_000_000)
	}
	creator, manager, reserve, freezer, clawback, alice := who[0], who[1], who[2], who[3], who[4], who[5]
	app := must[*tealtest.App](t)(node.Create(contract, creator, "create", limit))
	node.Pay(t, app.Address(), 10_000_000)
	s := smart{t: t, node: node, app: app}
	c := setup{5000, 6, defaultFrozen, "UNIT", "The name", "https://example.com", bytes.Repeat([]byte{3}, 32),
		manager.Address, reserve.Address, freezer.Address, clawback.Address}

	// Creation.
	_, _, err := s.call(alice, nil, "asset_create", c.args()...)
	s.fails("create by another", "only the creator", err)
	_, _, err = s.call(creator, nil, "asset_destroy", 0)
	s.fails("destroy before there is an asset", "not the asset of this application", err)
	for what, change := range map[string]func(*setup){
		"decimals": func(c *setup) { c.decimals = 20 }, "unit": func(c *setup) { c.unit = "123456789" }, "name": func(c *setup) { c.name = strings.Repeat("n", 33) },
		"url": func(c *setup) { c.url = strings.Repeat("u", 97) }, "hash": func(c *setup) { c.hash = c.hash[1:] },
	} {
		bad := c
		change(&bad)
		_, _, err := s.call(creator, nil, "asset_create", bad.args()...)
		s.fails("create with a wrong "+what, "a field is too long or out of range", err)
	}
	id, _, err := s.call(creator, nil, "asset_create", c.args()...)
	if err != nil {
		t.Fatal(err)
	}
	s.asset = id.(uint64)
	self := app.Address().String()
	p := s.params()
	if want := fmt.Sprintf("smart-asa-app-id:%d", app.ID); p.Url != want || p.Total != math.MaxUint64 || p.Decimals != 6 || !p.DefaultFrozen || p.Name != c.name || p.UnitName != c.unit ||
		p.Manager != self || p.Reserve != self || p.Freeze != self || p.Clawback != self || p.Creator != self {
		t.Fatalf("%+v, want URL %s", p, want)
	}
	_, _, err = s.call(creator, nil, "asset_create", c.args()...)
	s.fails("second asset", "the application had an asset already", err)

	config := func() {
		t.Helper()
		got, _, err := s.call(alice, nil, "get_asset_config", s.asset)
		if want := flat(c.args()); err != nil || flat(got) != want {
			t.Errorf("config %s, want %s: %v", flat(got), want, err)
		}
	}
	config()

	// Another asset is refused by every method.
	other := s
	tx, err := transaction.MakeAssetCreateTxn(alice.Address.String(), nil, s.suggested(), 10, 0, false, "", "", "", "", "X", "X", "", "")
	s.ok("another asset", s.send(alice, tx, err))
	info := must[models.Account](t)(node.Algod.AccountInformation(alice.Address.String()).Do(context.Background()))
	other.asset = info.CreatedAssets[0].Index
	for method, args := range map[string][]any{
		"asset_config": c.args(), "get_asset_config": nil, "asset_transfer": {1, alice.Address, manager.Address}, "asset_freeze": {true}, "account_freeze": {alice.Address, true},
		"get_asset_is_frozen": nil, "get_account_is_frozen": {alice.Address}, "asset_destroy": nil, "get_circulating_supply": nil, "arc62_get_circulating_supply": nil,
	} {
		_, _, err := other.call(creator, []types.Address{alice.Address, manager.Address}, method, append([]any{other.asset}, args...)...)
		other.fails(method, "not the asset of this application", err)
	}

	// The model of ARC-20.
	places := []types.Address{app.Address()}
	held := map[types.Address]uint64{}
	for _, x := range who {
		s.optIn(x)
		places = append(places, x.Address)
	}
	frozen, marked := false, map[types.Address]bool{}
	for _, x := range places {
		marked[x] = defaultFrozen
	}
	issued := uint64(0)
	audit := func(step int) {
		t.Helper()
		for _, x := range places[1:] {
			if got := s.held(x); got != held[x] {
				t.Fatalf("step %d: %s holds %d, want %d", step, x, got, held[x])
			}
			got, _, err := s.call(alice, []types.Address{x}, "get_account_is_frozen", s.asset, x)
			if err != nil || got != marked[x] {
				t.Fatalf("step %d: %s frozen %v, want %v: %v", step, x, got, marked[x], err)
			}
		}
		got, _, err := s.call(alice, nil, "get_asset_is_frozen", s.asset)
		if err != nil || got != frozen {
			t.Fatalf("step %d: frozen %v, want %v: %v", step, got, frozen, err)
		}
		for _, method := range []string{"get_circulating_supply", "arc62_get_circulating_supply"} {
			if got, _, err := s.call(alice, nil, method, s.asset); err != nil || got != issued {
				t.Fatalf("step %d: %s %v, want %d: %v", step, method, got, issued, err)
			}
		}
	}
	r := rand.New(rand.NewSource(int64(version)))
	outcomes := map[string]int{}
	for step := range 300 {
		caller := who[r.Intn(len(who))]
		kind, refusal := "transfer", ""
		var logs [][]byte
		var err error
		switch pick := r.Intn(12); {
		case pick == 0: // the whole asset, mostly to unfreeze it
			kind = "freeze"
			if r.Intn(4) > 0 {
				caller = freezer
			}
			on := r.Intn(4) == 0
			_, logs, err = s.call(caller, nil, "asset_freeze", s.asset, on)
			if caller.Address != freezer.Address {
				refusal = "only the freeze address"
			} else {
				frozen = on
				one(t, logs, "AssetFrozen(uint64,bool)", itob(s.asset), flagByte(on))
			}
		case pick <= 3:
			kind = "account"
			if r.Intn(4) > 0 {
				caller = freezer
			}
			x, on := places[1+r.Intn(len(who))], r.Intn(4) == 0
			_, logs, err = s.call(caller, []types.Address{x}, "account_freeze", s.asset, x, on)
			if caller.Address != freezer.Address {
				refusal = "only the freeze address"
			} else {
				marked[x] = on
				one(t, logs, "AccountFrozen(uint64,address,bool)", itob(s.asset), x[:], flagByte(on))
			}
		default:
			from, to := places[r.Intn(len(places))], places[r.Intn(len(places))]
			switch r.Intn(6) {
			case 0:
				caller, from = reserve, app.Address()
			case 1:
				caller, from, to = reserve, reserve.Address, app.Address()
			case 2:
				caller = clawback
			case 3, 4:
				from = caller.Address
			}
			amount := uint64(r.Intn(limit * 3 / 2))
			if r.Intn(4) == 0 {
				amount = held[from]
			}
			own := caller.Address == from
			switch {
			case own && from != reserve.Address && amount > limit:
				refusal = "above the limit of one transfer"
			case from == app.Address() && (caller.Address != reserve.Address || to == app.Address()), to == app.Address() && (caller.Address != reserve.Address || !own):
				refusal = "only the reserve issues and redeems"
			case from == app.Address() && issued+amount > c.total:
				refusal = "more units than the total"
			case from == app.Address() && (frozen || marked[reserve.Address] || marked[to]), to == app.Address() && (frozen || marked[from]):
				refusal = "the asset or an account is frozen"
			case from == app.Address(), to == app.Address(), caller.Address == clawback.Address:
			case !own:
				refusal = "only the sender or the clawback address"
			case frozen || marked[from] || marked[to]:
				refusal = "the asset or an account is frozen"
			}
			kind = map[bool]string{true: "issue", false: "transfer"}[from == app.Address()]
			if to == app.Address() {
				kind = "redeem"
			} else if caller.Address == clawback.Address && !own && from != app.Address() {
				kind = "clawback"
			}
			_, logs, err = s.call(caller, []types.Address{from, to}, "asset_transfer", s.asset, amount, from, to)
			if refusal == "" && from != app.Address() && amount > held[from] {
				// The node refuses this one, not the contract.
				if err == nil || !strings.Contains(err.Error(), "underflow") {
					t.Fatalf("step %d: %d of %d units: %v", step, amount, held[from], err)
				}
				outcomes["too much"]++
				continue
			}
			if refusal == "" {
				if from == app.Address() {
					issued += amount
				} else {
					held[from] -= amount
				}
				if to == app.Address() {
					issued -= amount
				} else {
					held[to] += amount
				}
				if err == nil {
					one(t, logs, "AssetTransferred(uint64,address,address,address,uint64)", itob(s.asset), caller.Address[:], from[:], to[:], itob(amount))
				}
			}
		}
		outcomes[kind+" "+refusal]++
		if refusal != "" {
			s.fails(fmt.Sprintf("step %d, %s", step, kind), refusal, err)
		} else if err != nil {
			t.Fatalf("step %d, %s: %v", step, kind, err)
		}
		if step%50 == 49 {
			audit(step)
		}
	}
	for _, want := range []string{"issue ", "issue only the reserve issues and redeems", "issue the asset or an account is frozen", "issue more units than the total",
		"redeem ", "redeem only the reserve issues and redeems", "clawback ", "transfer ", "transfer only the sender or the clawback address", "transfer the asset or an account is frozen",
		"transfer above the limit of one transfer", "freeze ", "freeze only the freeze address", "account ", "account only the freeze address", "too much"} {
		if outcomes[want] == 0 {
			t.Errorf("%q never happened: %v", want, outcomes)
		}
	}

	// A box exists only for a state that is not the default.
	boxes := must[models.BoxesResponse](t)(node.Algod.GetApplicationBoxes(app.ID).Do(context.Background()))
	apart := 0
	for _, x := range places[1:] {
		if marked[x] != defaultFrozen {
			apart++
		}
	}
	if len(boxes.Boxes) != apart {
		t.Errorf("%d boxes for %d accounts", len(boxes.Boxes), apart)
	}

	// The reserve can issue the total and not one unit more.
	_, _, err = s.call(freezer, nil, "asset_freeze", s.asset, false)
	s.ok("unfreeze", err)
	_, _, err = s.call(freezer, []types.Address{alice.Address}, "account_freeze", s.asset, alice.Address, false)
	s.ok("unfreeze an account", err)
	_, _, err = s.call(freezer, []types.Address{reserve.Address}, "account_freeze", s.asset, reserve.Address, false)
	s.ok("unfreeze the reserve", err)
	_, _, err = s.call(reserve, []types.Address{alice.Address}, "asset_transfer", s.asset, c.total-issued+1, app.Address(), alice.Address)
	s.fails("one unit too much", "more units than the total", err)
	_, _, err = s.call(reserve, []types.Address{alice.Address}, "asset_transfer", s.asset, c.total-issued, app.Address(), alice.Address)
	s.ok("the last units", err)
	frozen, marked[alice.Address], marked[reserve.Address] = false, false, false
	held[alice.Address] += c.total - issued
	issued = c.total
	audit(300)

	// In a plain transfer a zero sender stands for the application.
	_, _, err = s.call(clawback, []types.Address{alice.Address}, "asset_transfer", s.asset, 0, types.Address{}, alice.Address)
	s.fails("clawback from nobody", "only the sender or the clawback address", err)

	// Holders cannot move the asset without the application.
	_, _, err = s.call(clawback, nil, "asset_transfer", s.asset, held[alice.Address], alice.Address, manager.Address)
	s.ok("clawback of everything", err)
	held[manager.Address] += held[alice.Address]
	held[alice.Address] = 0
	tx, err = transaction.MakeAssetTransferTxn(manager.Address.String(), alice.Address.String(), 1, nil, s.suggested(), "", s.asset)
	if err := s.send(manager, tx, err); err == nil || !strings.Contains(err.Error(), "frozen") {
		t.Error("a plain transfer:", err)
	}
	// Closing the asset to its creator redeems.
	tx, err = transaction.MakeAssetTransferTxn(manager.Address.String(), self, 0, nil, s.suggested(), self, s.asset)
	s.ok("close to the application", s.send(manager, tx, err))
	issued -= held[manager.Address]
	if got, _, err := s.call(alice, nil, "get_circulating_supply", s.asset); err != nil || got != issued {
		t.Errorf("supply %v after a holder closed, want %d: %v", got, issued, err)
	}

	// Configuration.
	set := func(from crypto.Account, change func(*setup)) (setup, error) {
		next := c
		change(&next)
		_, _, err := s.call(from, nil, "asset_config", append([]any{s.asset}, next.args()...)...)
		return next, err
	}
	_, err = set(reserve, func(*setup) {})
	s.fails("config by another", "only the manager", err)
	_, err = set(manager, func(c *setup) { c.defaultFrozen = !c.defaultFrozen })
	s.fails("another default", "default_frozen cannot change", err)
	if issued == 0 {
		t.Fatal("nothing is issued")
	}
	_, err = set(manager, func(c *setup) { c.total = issued - 1 })
	s.fails("total below the supply", "more units than the total", err)
	_, err = set(manager, func(c *setup) { c.name = strings.Repeat("n", 33) })
	s.fails("config with a long name", "a field is too long or out of range", err)
	c, err = set(manager, func(c *setup) {
		c.total, c.decimals, c.unit, c.name, c.url, c.hash = issued, 2, "", "New", "", nil
		c.manager, c.reserve, c.freeze, c.clawback = alice.Address, types.Address{}, types.Address{}, types.Address{}
	})
	s.ok("config", err)
	config()
	for what, change := range map[string]func(*setup){
		"reserve": func(c *setup) { c.reserve = alice.Address }, "freeze": func(c *setup) { c.freeze = alice.Address }, "clawback": func(c *setup) { c.clawback = alice.Address },
	} {
		_, err := set(alice, change)
		s.fails(what+" again", "a role that was given up stays empty", err)
	}
	_, _, err = s.call(freezer, nil, "asset_freeze", s.asset, true)
	s.fails("former freeze address", "only the freeze address", err)
	_, _, err = s.call(reserve, nil, "asset_transfer", s.asset, 0, app.Address(), reserve.Address)
	s.fails("former reserve", "only the reserve issues and redeems", err)
	c, err = set(alice, func(c *setup) { c.manager = types.Address{} })
	s.ok("no manager", err)
	config()
	_, err = set(alice, func(*setup) {})
	s.fails("former manager", "only the manager", err)

	// Destruction.
	_, _, err = s.call(creator, nil, "asset_destroy", 0)
	s.fails("destroy the asset 0", "not the asset of this application", err)
	_, _, err = s.call(alice, nil, "asset_destroy", s.asset)
	s.fails("destroy by another", "only the creator", err)
	_, _, err = s.call(creator, nil, "asset_destroy", s.asset)
	s.fails("destroy with units", "units are still issued", err)
	for _, x := range who {
		if x.Address != manager.Address {
			tx, err = transaction.MakeAssetTransferTxn(x.Address.String(), self, 0, nil, s.suggested(), self, s.asset)
			s.ok("close", s.send(x, tx, err))
		}
	}
	_, _, err = s.call(creator, nil, "asset_destroy", s.asset)
	s.ok("destroy", err)
	if _, err := node.Algod.GetAssetByID(s.asset).Do(context.Background()); err == nil {
		t.Error("the asset is still there")
	}
	_, _, err = s.call(alice, nil, "get_circulating_supply", s.asset)
	s.fails("after the end", "not the asset of this application", err)
	_, _, err = s.call(creator, nil, "asset_create", c.args()...)
	s.fails("a new asset", "the application had an asset already", err)
}

func itob(n uint64) []byte { return binary.BigEndian.AppendUint64(nil, n) }

func flagByte(on bool) []byte {
	if on {
		return []byte{0x80}
	}
	return []byte{0}
}

// one wants exactly this event.
func one(t *testing.T, logs [][]byte, signature string, fields ...[]byte) {
	t.Helper()
	sum := sha512256(signature)
	want := append(sum[:4:4], bytes.Join(fields, nil)...)
	if len(logs) != 1 || !bytes.Equal(logs[0], want) {
		t.Errorf("logs %x, want %x", logs, want)
	}
}

// flat prints values so that arrays and slices of bytes look alike.
func flat(v any) string {
	parts := []string{}
	switch x := v.(type) {
	case types.Address:
		return flat(x[:])
	case []byte:
		for _, b := range x {
			parts = append(parts, fmt.Sprint(b))
		}
	case []any:
		for _, y := range x {
			parts = append(parts, flat(y))
		}
	default:
		return fmt.Sprint(v)
	}
	return "[" + strings.Join(parts, " ") + "]"
}
