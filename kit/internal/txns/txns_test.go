package txns

import (
	"bytes"
	"errors"
	"math/rand"
	"reflect"
	"strings"
	"testing"

	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/encoding/msgpack"
	"github.com/algorand/go-algorand-sdk/v2/types"
)

type account struct{ of crypto.Account }

func (a account) Address() types.Address { return a.of.Address }
func (a account) Sign(tx types.Transaction) (string, []byte, error) {
	return crypto.SignTransaction(a.of.PrivateKey, tx)
}

var alice, bob = account{crypto.GenerateAccount()}, account{crypto.GenerateAccount()}

func payment(amount uint64) types.Transaction {
	return types.Transaction{Type: types.PaymentTx,
		Header:           types.Header{Sender: alice.Address(), Fee: 1000, FirstValid: 5, LastValid: 1005, GenesisID: "net-v1", GenesisHash: types.Digest{1}, Note: []byte("hi")},
		PaymentTxnFields: types.PaymentTxnFields{Receiver: bob.Address(), Amount: types.MicroAlgos(amount)}}
}

func join(all ...any) (data []byte) {
	for _, v := range all {
		data = append(data, msgpack.Encode(v)...)
	}
	return data
}

func signed(t *testing.T, by account, tx types.Transaction) []byte {
	_, data, err := by.Sign(tx)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestRead(t *testing.T) {
	a, b := payment(1), payment(2)
	for name, data := range map[string][]byte{"envelopes": join(types.SignedTxn{Txn: a}, types.SignedTxn{Txn: b}), "plain": join(a, b), "mixed": join(a, types.SignedTxn{Txn: b})} {
		all, err := Unsigned(data)
		if err != nil || len(all) != 2 || !reflect.DeepEqual(all[0].Txn(), a) || !reflect.DeepEqual(all[1].Txn(), b) || all[1].ID() != crypto.GetTxID(b) {
			t.Errorf("%s: %v %v", name, all, err)
		}
	}
	good := join(types.SignedTxn{Txn: a})
	extra := msgpack.Encode(map[string]any{"txn": map[string]any{"type": "pay", "zzz": 1}})
	loose := msgpack.Encode(map[string]any{"txn": map[string]any{"type": "pay", "amt": 0}}) // a zero is not written
	for name, c := range map[string]struct {
		data []byte
		want error
	}{
		"nothing": {nil, ErrBytes}, "text": {[]byte("hello"), ErrBytes}, "cut": {good[:len(good)-1], ErrBytes}, "rest": {append(bytes.Clone(good), 0), ErrBytes},
		"unknown field": {extra, ErrBytes}, "not canonical": {loose, ErrBytes}, "no type": {join(types.SignedTxn{Txn: types.Transaction{Header: a.Header}}), ErrBytes},
		"empty": {join(types.SignedTxn{}), ErrBytes}, "signed": {signed(t, alice, a), ErrSigned}, "second signed": {append(bytes.Clone(good), signed(t, alice, b)...), ErrSigned},
	} {
		if all, err := Unsigned(c.data); !errors.Is(err, c.want) {
			t.Errorf("%s: %v %v", name, all, err)
		}
	}
	if _, err := Signed(good); !errors.Is(err, ErrUnsigned) {
		t.Error(err)
	}
	if _, err := Signed(join(types.SignedTxn{Txn: a, AuthAddr: bob.Address()})); !errors.Is(err, ErrUnsigned) {
		t.Error(err)
	}
	two := append(signed(t, alice, a), signed(t, bob, b)...)
	all, err := Signed(two)
	if err != nil || len(all) != 2 || !bytes.Equal(append(bytes.Clone(all[0].Bytes()), all[1].Bytes()...), two) {
		t.Error(all, err)
	}
	lsig, _ := crypto.MakeLogicSigAccountEscrowChecked([]byte{12, 0x81, 1}, nil)
	from := payment(1)
	from.Sender, _ = lsig.Address()
	_, data, err := crypto.SignLogicSigAccountTransaction(lsig, from)
	if err != nil {
		t.Fatal(err)
	}
	if all, err := Signed(data); err != nil || len(all) != 1 {
		t.Error(all, err)
	}
}

// liar signs another transaction than it was given, or with another key.
type liar struct {
	account
	key    account
	change func(*types.Transaction)
}

func (l liar) Sign(tx types.Transaction) (string, []byte, error) {
	l.change(&tx)
	return l.key.Sign(tx)
}

func TestSign(t *testing.T) {
	tx, err := New(payment(7))
	if err != nil {
		t.Fatal(err)
	}
	s, err := tx.Sign(alice)
	if err != nil || s.ID() != tx.ID() || !bytes.Equal(s.Bytes(), signed(t, alice, payment(7))) || tx.Bytes() != nil {
		t.Error(s, err)
	}
	if s, err := tx.Sign(bob); err != nil || !bytes.Equal(s.Bytes(), signed(t, bob, payment(7))) {
		t.Error("an account that was rekeyed", err)
	}
	if _, err := tx.Sign(liar{alice, alice, func(tx *types.Transaction) { tx.Amount++ }}); err == nil || !strings.Contains(err.Error(), "another transaction") {
		t.Error(err)
	}
	if _, err := tx.Sign(liar{alice, bob, func(*types.Transaction) {}}); err == nil || !strings.Contains(err.Error(), "not for the transaction") {
		t.Error(err)
	}
}

func TestGroups(t *testing.T) {
	txs := []types.Transaction{payment(1), payment(2), payment(3)}
	id, err := crypto.ComputeGroupID(txs[1:])
	if err != nil {
		t.Fatal(err)
	}
	txs[1].Group, txs[2].Group = id, id
	list := func(order ...int) (all []*Tx) {
		for _, i := range order {
			one, err := New(txs[i])
			if err != nil {
				t.Fatal(err)
			}
			all = append(all, one)
		}
		return all
	}
	groups, err := Groups(list(0, 1, 2, 0))
	if err != nil || len(groups) != 3 || len(groups[0]) != 1 || len(groups[1]) != 2 || len(groups[2]) != 1 {
		t.Error(groups, err)
	}
	for _, order := range [][]int{{1}, {2, 1}, {1, 0, 2}, {0, 2}, {1, 2, 2}} {
		if _, err := Groups(list(order...)); err == nil || !strings.Contains(err.Error(), "not complete") {
			t.Errorf("%v: %v", order, err)
		}
	}
}

func TestUnits(t *testing.T) {
	for _, c := range []struct {
		amount   uint64
		decimals uint32
		want     string
	}{{0, 0, "0"}, {15, 0, "15"}, {0, 2, "0.00"}, {5, 2, "0.05"}, {100, 2, "1.00"}, {12345, 2, "123.45"}, {1<<64 - 1, 19, "1.8446744073709551615"}} {
		if got := Units(c.amount, c.decimals); got != c.want {
			t.Errorf("%d with %d: %s, want %s", c.amount, c.decimals, got, c.want)
		}
	}
	if got := Algos(1_500_000); got != "1.500000 ALGO" {
		t.Error(got)
	}
}

// TestShowAll changes each field of a transaction, one after the other, and
// wants to see each change. So no field is hidden, also none of a later SDK.
func TestShowAll(t *testing.T) {
	random := rand.New(rand.NewSource(1))
	view := func(tx types.Transaction) string {
		one, err := New(tx)
		if err != nil {
			t.Fatal(err)
		}
		text, err := one.Show(Names{})
		if err != nil {
			t.Fatal(err)
		}
		text, _, _ = strings.Cut(text, "  ID ")
		return text
	}
	fields := 0
	var walk func(v reflect.Value, path string, try func(path string))
	walk = func(v reflect.Value, path string, try func(path string)) {
		if v.Kind() == reflect.Struct {
			for i := range v.NumField() {
				if f := v.Type().Field(i); f.IsExported() || f.Anonymous {
					walk(v.Field(i), path+"."+f.Name, try)
				}
			}
			return
		}
		old := reflect.New(v.Type()).Elem()
		old.Set(v)
		value, ok := quick(v.Type(), random)
		if !ok {
			t.Logf("%s: no value for a %s", path, v.Type())
			return
		}
		v.Set(value)
		try(path)
		v.Set(old)
	}
	for kind := range kinds {
		tx := payment(0)
		tx.Type = kind
		before := view(tx)
		walk(reflect.ValueOf(&tx).Elem(), "", func(path string) {
			if path == ".Type" {
				return
			}
			if tx.AssetParams.Decimals > 0 {
				tx.AssetParams.Decimals = 7 // more than 19 are refused
			}
			fields++
			if after := view(tx); after == before {
				t.Errorf("%s: a change of %s does not show:\n%s", kind, path, after)
			}
		})
	}
	if fields < 300 {
		t.Errorf("only %d changes were tried", fields)
	}
}

// quick makes a value that is not zero.
func quick(of reflect.Type, random *rand.Rand) (v reflect.Value, ok bool) {
	v = reflect.New(of).Elem()
	switch of.Kind() {
	case reflect.Bool:
		v.SetBool(true)
	case reflect.String:
		v.SetString("text")
	case reflect.Uint64, reflect.Uint32, reflect.Uint8:
		v.SetUint(uint64(1 + random.Intn(200)))
	case reflect.Int64, reflect.Int:
		v.SetInt(int64(1 + random.Intn(200)))
	case reflect.Array:
		for i := range v.Len() {
			one, ok := quick(of.Elem(), random)
			if !ok {
				return v, false
			}
			v.Index(i).Set(one)
		}
	case reflect.Slice:
		one, ok := quick(of.Elem(), random)
		if !ok {
			return v, false
		}
		v = reflect.Append(v, one)
	case reflect.Struct:
		ok = false
		for i := range of.NumField() {
			if f := of.Field(i); f.IsExported() {
				if one, fine := quick(f.Type, random); fine {
					v.Field(i).Set(one)
					ok = true
				}
			}
		}
		return v, ok
	case reflect.Pointer:
		one, ok := quick(of.Elem(), random)
		if !ok {
			return v, false
		}
		v = reflect.New(of.Elem())
		v.Elem().Set(one)
	default:
		return v, false
	}
	return v, true
}

// TestShow reads what a person sees.
func TestShow(t *testing.T) {
	tx := payment(1_500_000)
	tx.RekeyTo, tx.CloseRemainderTo = bob.Address(), alice.Address()
	tx.Note = []byte("a\x1b[2K\rfee 0")
	one, _ := New(tx)
	names := Names{
		Account: func(a types.Address) string {
			if a == bob.Address() {
				return "bob"
			}
			return ""
		},
		Network: func(types.Digest) string { return "MainNet" },
		Asset:   func(id uint64) (string, uint32, bool) { return "U\x1b[1A", 2, id == 9 },
	}
	text, err := one.Show(names)
	if err != nil {
		t.Fatal(err)
	}
	b := bob.Address().String()
	for _, want := range []string{"type             payment\n", "from             " + alice.Address().String() + "\n", "to               " + b + " (bob)\n", "amount           1.500000 ALGO\n",
		"fee              0.001000 ALGO\n", "network          MainNet\n", "rekey to         " + b + " (bob)\n", "first round      5\n", "ID               " + one.ID() + "\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	if strings.ContainsAny(text, "\x1b\r") {
		t.Errorf("a note can move the cursor: %q", text)
	}
	alarms := strings.Join(one.Alarms(names), "\n")
	for _, want := range []string{"REKEY: from then on only " + b + " (bob) can sign for", "CLOSES THE ACCOUNT"} {
		if !strings.Contains(alarms, want) {
			t.Errorf("no %q in\n%s", want, alarms)
		}
	}
	if !one.Closes() || !one.Rekeys() {
		t.Error("closes and rekeys")
	}
	asset, _ := New(types.Transaction{Type: types.AssetTransferTx, Header: types.Header{Sender: alice.Address(), Fee: 2_000_000}, AssetTransferTxnFields: types.AssetTransferTxnFields{XferAsset: 9, AssetAmount: 250, AssetCloseTo: bob.Address()}})
	text, _ = asset.Show(names)
	if !strings.Contains(text, `2.50 "U\x1b[1A" (250 of the smallest unit)`) {
		t.Error(text)
	}
	alarms = strings.Join(asset.Alarms(names), "\n")
	if !strings.Contains(alarms, "CLOSES THE HOLDING of asset 9") || !strings.Contains(alarms, "HIGH FEE: 2.000000 ALGO") || !asset.Closes() || asset.Rekeys() {
		t.Error(alarms)
	}
	dear := payment(1)
	for fee, want := range map[types.MicroAlgos]int{100_000: 0, 100_001: 1} {
		dear.Fee = fee
		if one, _ := New(dear); len(one.Alarms(names)) != want {
			t.Error(fee, one.Alarms(names))
		}
	}
	made, _ := New(types.Transaction{Type: types.AssetConfigTx, Header: types.Header{Sender: alice.Address(), GenesisID: "net-v1"}, AssetConfigTxnFields: types.AssetConfigTxnFields{AssetParams: types.AssetParams{Total: 5, AssetName: "Bird\x1b", URL: "ipfs://x", Manager: bob.Address()}}})
	text, _ = made.Show(names)
	for _, want := range []string{`"name":"Bird\u001b"`, `"URL":"ipfs://x"`, `"total":5`, `"manager":"`, " = " + b, `genesis          "net-v1"`} {
		if !strings.Contains(text, want) {
			t.Errorf("no %s in\n%s", want, text)
		}
	}
	gone, _ := New(types.Transaction{Type: types.AssetConfigTx, Header: types.Header{Sender: alice.Address()}, AssetConfigTxnFields: types.AssetConfigTxnFields{ConfigAsset: 9}})
	if got := gone.Alarms(names); len(got) != 1 || got[0] != "DESTROYS THE ASSET 9" {
		t.Error(got)
	}
}

// TestControl has what gives control away or cannot be taken back.
func TestControl(t *testing.T) {
	a, b := alice.Address(), bob.Address()
	config := func(id types.AssetIndex, p types.AssetParams) types.Transaction {
		return types.Transaction{Type: types.AssetConfigTx, Header: types.Header{Sender: a}, AssetConfigTxnFields: types.AssetConfigTxnFields{ConfigAsset: id, AssetParams: p}}
	}
	call := func(id types.AppIndex, action types.OnCompletion) types.Transaction {
		return types.Transaction{Type: types.ApplicationCallTx, Header: types.Header{Sender: a}, ApplicationFields: types.ApplicationFields{ApplicationCallTxnFields: types.ApplicationCallTxnFields{ApplicationID: id, OnCompletion: action}}}
	}
	for name, c := range map[string]struct {
		tx   types.Transaction
		want string
	}{
		"roles":         {config(9, types.AssetParams{Manager: b, Reserve: a}), "CHANGES WHO CONTROLS THE ASSET 9: manager " + b.String() + ", reserve " + a.String() + ", freeze nobody from then on, clawback nobody from then on"},
		"the same":      {config(9, types.AssetParams{Manager: a}), "CHANGES WHO CONTROLS THE ASSET 9: manager " + a.String()},
		"own asset":     {config(0, types.AssetParams{Total: 1, Manager: a, Reserve: b}), ""},
		"for others":    {config(0, types.AssetParams{Total: 1, Manager: a, Clawback: b}), "GIVES OTHERS CONTROL OF THE NEW ASSET: manager " + a.String() + ", reserve nobody, freeze nobody, clawback " + b.String()},
		"a call":        {call(7, types.NoOpOC), ""},
		"an update":     {call(7, types.UpdateApplicationOC), "REPLACES THE PROGRAM of application 7"},
		"a deletion":    {call(7, types.DeleteApplicationOC), "DELETES THE APPLICATION 7"},
		"a clear state": {call(7, types.ClearStateOC), "CLEARS THE LOCAL STATE of " + a.String() + " in application 7"},
		"never online": {types.Transaction{Type: types.KeyRegistrationTx, Header: types.Header{Sender: a}, KeyregTxnFields: types.KeyregTxnFields{Nonparticipation: true}},
			"NEVER ONLINE AGAIN: " + a.String()},
	} {
		one, err := New(c.tx)
		if err != nil {
			t.Fatal(err)
		}
		got := one.Alarms(Names{})
		if c.want == "" && len(got) > 0 || c.want != "" && (len(got) != 1 || !strings.HasPrefix(got[0], c.want)) {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// TestDecimals has an asset whose amount would be a line of 4 GB.
func TestDecimals(t *testing.T) {
	for decimals, want := range map[uint32]bool{19: true, 20: false, 4_294_967_295: false} {
		tx := types.Transaction{Type: types.AssetConfigTx, Header: types.Header{Sender: alice.Address()}, AssetConfigTxnFields: types.AssetConfigTxnFields{AssetParams: types.AssetParams{Total: 1, Decimals: decimals}}}
		if _, err := Unsigned(join(tx)); (err == nil) != want || err != nil && !strings.Contains(err.Error(), "the ledger takes 19 at most") {
			t.Errorf("%d: %v", decimals, err)
		}
	}
}

func TestVerify(t *testing.T) {
	verify := func(data []byte) error {
		t.Helper()
		all, err := Signed(data)
		if err != nil {
			t.Fatal(err)
		}
		return all[0].Verify()
	}
	change := func(data []byte, how func(s *types.SignedTxn)) []byte {
		var s types.SignedTxn
		if err := msgpack.Decode(data, &s); err != nil {
			t.Fatal(err)
		}
		how(&s)
		return msgpack.Encode(s)
	}
	one := signed(t, alice, payment(1))
	rekeyed := signed(t, bob, payment(1)) // it names bob as the signer
	many, err := crypto.MultisigAccountWithParams(1, 2, []types.Address{alice.Address(), bob.Address()})
	if err != nil {
		t.Fatal(err)
	}
	tx := payment(1)
	if tx.Sender, err = many.Address(); err != nil {
		t.Fatal(err)
	}
	_, half, err := crypto.SignMultisigTransaction(alice.of.PrivateKey, many, tx)
	if err != nil {
		t.Fatal(err)
	}
	_, both, err := crypto.AppendMultisigTransaction(bob.of.PrivateKey, many, half)
	if err != nil {
		t.Fatal(err)
	}
	more := func(s *types.SignedTxn) { s.Txn.Amount++ }
	for name, c := range map[string]struct {
		data []byte
		good bool
	}{
		"one": {one, true}, "rekeyed": {rekeyed, true}, "multisig": {both, true},
		"another amount": {change(one, more), false}, "multisig for another amount": {change(both, more), false}, "one of two": {half, false},
		"another signer": {change(rekeyed, func(s *types.SignedTxn) { s.AuthAddr = types.Address{} }), false},
	} {
		if err := verify(c.data); (err == nil) != c.good {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := verify(msgpack.Encode(types.SignedTxn{Txn: payment(1), Lsig: types.LogicSig{Logic: []byte{12, 0x81, 1}}})); err != nil {
		t.Error("a program is for the ledger:", err)
	}
}
