// Package txns reads transactions, shows them and signs them. What it shows is
// decoded from the bytes that the signature is for, and it leaves nothing out.
package txns

import (
	"bytes"
	"cmp"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/encoding/msgpack"
	"github.com/algorand/go-algorand-sdk/v2/types"
)

// Tx is a transaction and its bytes.
type Tx struct {
	raw    []byte // canonical, so these are the bytes that a signature is for
	txn    types.Transaction
	signed []byte // with its signature, or nil
}

// New takes a transaction that this program made.
func New(tx types.Transaction) (*Tx, error) {
	t := &Tx{raw: msgpack.Encode(tx)}
	return t, t.read()
}

func (t *Tx) read() error {
	if err := msgpack.Decode(t.raw, &t.txn); err != nil {
		return err
	}
	if again := msgpack.Encode(t.txn); !bytes.Equal(again, t.raw) {
		return errors.New("the transaction changes when it is encoded again")
	}
	if n := t.txn.AssetParams.Decimals; n > types.AssetMaxNumberOfDecimals { // each one is a digit to write
		return fmt.Errorf("the asset has %d decimals, and the ledger takes %d at most", n, types.AssetMaxNumberOfDecimals)
	}
	return nil
}

var (
	// ErrBytes is the error for bytes that are no transactions.
	ErrBytes = errors.New("these are no transactions in the encoding of the ledger")
	// ErrSigned and ErrUnsigned are for those with and without a signature.
	ErrSigned   = errors.New("has a signature already")
	ErrUnsigned = errors.New("has no signature")
)

// Unsigned reads one transaction after the other: as goal clerk writes them, or
// without the envelope for the signature.
func Unsigned(data []byte) ([]*Tx, error) {
	return each(data, func(rest []byte) (*Tx, int, error) {
		t, s, n, err := envelope(rest)
		if err == nil {
			if n != len(msgpack.Encode(types.SignedTxn{Txn: s.Txn})) {
				err = ErrSigned
			}
			return t, n, err
		}
		var tx types.Transaction
		if msgpack.NewDecoder(bytes.NewReader(rest)).Decode(&tx) != nil {
			return nil, 0, ErrBytes
		}
		raw := msgpack.Encode(tx)
		if !bytes.HasPrefix(rest, raw) {
			return nil, 0, ErrBytes
		}
		t, err = New(tx)
		return t, len(raw), err
	})
}

// Signed reads one signed transaction after the other.
func Signed(data []byte) ([]*Tx, error) {
	return each(data, func(rest []byte) (*Tx, int, error) {
		t, s, n, err := envelope(rest)
		if err != nil {
			return nil, 0, err
		}
		if n == len(msgpack.Encode(types.SignedTxn{Txn: s.Txn, AuthAddr: s.AuthAddr})) {
			return nil, 0, ErrUnsigned
		}
		t.signed = bytes.Clone(rest[:n])
		return t, n, nil
	})
}

// envelope reads a transaction with its place for a signature. An encoding that
// is not canonical, or that has a field that this program does not know, is an
// error, because what is shown would not be what the bytes say.
func envelope(rest []byte) (*Tx, types.SignedTxn, int, error) {
	var s types.SignedTxn
	if msgpack.NewDecoder(bytes.NewReader(rest)).Decode(&s) != nil || s.Txn.Type == "" {
		return nil, s, 0, ErrBytes
	}
	raw := msgpack.Encode(s)
	if !bytes.HasPrefix(rest, raw) {
		return nil, s, 0, ErrBytes
	}
	t, err := New(s.Txn)
	return t, s, len(raw), err
}

func each(data []byte, next func([]byte) (*Tx, int, error)) (all []*Tx, err error) {
	for len(data) > 0 {
		t, n, err := next(data)
		if err == nil && t.txn.Type == "" {
			err = ErrBytes
		}
		if err != nil {
			if len(all) > 0 {
				err = fmt.Errorf("transaction %d: %w", len(all)+1, err)
			}
			return nil, err
		}
		all, data = append(all, t), data[n:]
	}
	if len(all) == 0 {
		return nil, ErrBytes
	}
	return all, nil
}

// Txn is the transaction as decoded from its bytes.
func (t *Tx) Txn() types.Transaction { return t.txn }

// ID is that of the ledger.
func (t *Tx) ID() string { return crypto.TransactionIDString(t.txn) }

// Bytes has the signature too, or is nil without one.
func (t *Tx) Bytes() []byte { return t.signed }

// Signer signs, such as a key of package keys.
type Signer interface {
	Address() types.Address
	Sign(types.Transaction) (id string, signed []byte, err error)
}

// Sign returns the signed transaction. The signature is checked against the
// bytes that were shown.
func (t *Tx) Sign(key Signer) (*Tx, error) {
	_, signed, err := key.Sign(t.txn)
	if err != nil {
		return nil, err
	}
	all, err := Signed(signed)
	if err != nil || len(all) != 1 || !bytes.Equal(all[0].raw, t.raw) {
		return nil, errors.New("another transaction was signed than the one that was shown")
	}
	var s types.SignedTxn
	if err := msgpack.Decode(signed, &s); err != nil {
		return nil, err
	}
	who := key.Address()
	if !ed25519.Verify(who[:], append([]byte("TX"), t.raw...), s.Sig[:]) {
		return nil, errors.New("the signature is not for the transaction that was shown")
	}
	return all[0], nil
}

// Verify checks the signature of one key or of a multisig account against the
// bytes that were shown. For a program and a key against quantum computers it
// leaves that to the ledger, which also knows which key signs for the sender.
func (t *Tx) Verify() error {
	var s types.SignedTxn
	if err := msgpack.Decode(t.signed, &s); err != nil {
		return err
	}
	who, text := s.AuthAddr, append([]byte("TX"), t.raw...)
	if who.IsZero() {
		who = t.txn.Sender
	}
	if s.Sig != (types.Signature{}) && !ed25519.Verify(who[:], text, s.Sig[:]) ||
		!s.Msig.Blank() && !crypto.VerifyMultisig(who, text, s.Msig) {
		return fmt.Errorf("the signature is not that of %s for this transaction", who)
	}
	return nil
}

// Closes reports what a transaction gives up as a whole: the account or its
// holding of an asset.
func (t *Tx) Closes() bool {
	return !t.txn.CloseRemainderTo.IsZero() || !t.txn.AssetCloseTo.IsZero()
}

// Rekeys reports whether another key signs for the sender afterwards.
func (t *Tx) Rekeys() bool { return !t.txn.RekeyTo.IsZero() }

// Groups splits a list into what the ledger takes together. A group has to be
// complete and in its order, because its ID covers all members.
func Groups(all []*Tx) (groups [][]*Tx, err error) {
	for len(all) > 0 {
		id, n := all[0].txn.Group, 1
		if id != (types.Digest{}) {
			for n < len(all) && all[n].txn.Group == id {
				n++
			}
			members := make([]types.Transaction, n)
			for i, t := range all[:n] {
				members[i] = t.txn
				members[i].Group = types.Digest{}
			}
			real, err := crypto.ComputeGroupID(members)
			if err != nil {
				return nil, err
			}
			if real != id {
				return nil, fmt.Errorf("the group %s is not complete or not in its order: %d of its transactions are here one after the other", base64.StdEncoding.EncodeToString(id[:]), n)
			}
		}
		groups, all = append(groups, all[:n]), all[n:]
	}
	return groups, nil
}

// Algos writes an amount of microALGO.
func Algos(amount uint64) string { return Units(amount, 6) + " ALGO" }

// Units writes an amount with its decimals, all of them.
func Units(amount uint64, decimals uint32) string {
	text := strconv.FormatUint(amount, 10)
	if decimals == 0 {
		return text
	}
	if n := int(decimals); len(text) <= n {
		text = strings.Repeat("0", n+1-len(text)) + text
	}
	at := len(text) - int(decimals)
	return text[:at] + "." + text[at:]
}

// Names says more about what the bytes only have as numbers. Each may be nil.
type Names struct {
	Account func(types.Address) string // a name, or empty
	Asset   func(uint64) (unit string, decimals uint32, ok bool)
	Network func(genesis types.Digest) string
}

// labels are for the fields of a transaction by their names in the encoding.
var labels = map[string]string{
	"type": "type", "snd": "from", "rcv": "to", "amt": "amount", "close": "close to", "fee": "fee", "fv": "first round", "lv": "last round",
	"gen": "genesis", "gh": "network", "note": "note", "grp": "group", "lx": "lease", "rekey": "rekey to",
	"xaid": "asset", "aamt": "amount", "arcv": "to", "aclose": "close to", "asnd": "taken from", "caid": "asset", "apar": "asset values",
	"faid": "asset", "fadd": "account", "afrz": "frozen", "apid": "application", "apan": "action", "apaa": "arguments", "apat": "accounts",
	"apas": "assets", "apfa": "applications", "apbx": "boxes", "apap": "approval program", "apsu": "clear program", "apgs": "global state", "apls": "local state",
	"apep": "extra pages", "votekey": "vote key", "selkey": "selection key", "votefst": "vote first", "votelst": "vote last", "votekd": "key dilution", "nonpart": "never online",
}

// roles are the values of an asset by their names in the encoding.
var roles = map[string]string{
	"m": "manager", "r": "reserve", "f": "freeze", "c": "clawback", "t": "total", "dc": "decimals", "df": "frozen by default", "un": "unit", "an": "name", "au": "URL", "am": "hash of metadata",
}

// first is the order of the fields that matter most. The others follow by name.
var first = []string{"type", "snd", "asnd", "rcv", "arcv", "xaid", "caid", "faid", "apid", "apan", "amt", "aamt", "close", "aclose", "rekey", "fee", "gh"}

// kinds are the names of the types for people.
var kinds = map[types.TxType]string{
	types.PaymentTx: "payment", types.AssetTransferTx: "asset transfer", types.AssetConfigTx: "asset configuration", types.AssetFreezeTx: "asset freeze",
	types.ApplicationCallTx: "application call", types.KeyRegistrationTx: "key registration", types.StateProofTx: "state proof",
}

// actions are those of an application call.
var actions = []string{"NoOp", "OptIn", "CloseOut", "ClearState", "UpdateApplication", "DeleteApplication"}

// Alarms are the lines for what costs an account or most of its funds, and for
// what gives control away or cannot be taken back.
func (t *Tx) Alarms(n Names) (all []string) {
	if to := t.txn.RekeyTo; !to.IsZero() {
		all = append(all, fmt.Sprintf("REKEY: from then on only %s can sign for %s", n.account(to), n.account(t.txn.Sender)))
	}
	if to := t.txn.CloseRemainderTo; !to.IsZero() {
		all = append(all, fmt.Sprintf("CLOSES THE ACCOUNT %s: all that is left goes to %s", n.account(t.txn.Sender), n.account(to)))
	}
	if to := t.txn.AssetCloseTo; !to.IsZero() {
		all = append(all, fmt.Sprintf("CLOSES THE HOLDING of asset %d of %s: all that is left goes to %s", t.txn.XferAsset, n.account(t.txn.Sender), n.account(to)))
	}
	if t.txn.Type == types.AssetConfigTx && t.txn.ConfigAsset != 0 && t.txn.AssetParams == (types.AssetParams{}) {
		all = append(all, fmt.Sprintf("DESTROYS THE ASSET %d", t.txn.ConfigAsset))
	}
	if p := t.txn.AssetParams; t.txn.Type == types.AssetConfigTx && p != (types.AssetParams{}) {
		var who []string
		others := false
		for _, one := range []struct {
			name string
			of   types.Address
		}{{"manager", p.Manager}, {"reserve", p.Reserve}, {"freeze", p.Freeze}, {"clawback", p.Clawback}} {
			text := "nobody from then on"
			if !one.of.IsZero() {
				text = n.account(one.of)
				others = others || one.of != t.txn.Sender && one.name != "reserve" // the reserve can do nothing
			}
			who = append(who, one.name+" "+text)
		}
		if t.txn.ConfigAsset != 0 {
			all = append(all, fmt.Sprintf("CHANGES WHO CONTROLS THE ASSET %d: %s", t.txn.ConfigAsset, strings.Join(who, ", ")))
		} else if others {
			all = append(all, "GIVES OTHERS CONTROL OF THE NEW ASSET: "+strings.ReplaceAll(strings.Join(who, ", "), " from then on", ""))
		}
	}
	if id := t.txn.ApplicationID; t.txn.Type == types.ApplicationCallTx {
		switch t.txn.OnCompletion {
		case types.UpdateApplicationOC:
			all = append(all, fmt.Sprintf("REPLACES THE PROGRAM of application %d: the new one decides about its funds and its state", id))
		case types.DeleteApplicationOC:
			all = append(all, fmt.Sprintf("DELETES THE APPLICATION %d: nobody can reach what it still holds", id))
		case types.ClearStateOC:
			all = append(all, fmt.Sprintf("CLEARS THE LOCAL STATE of %s in application %d, also if its program does not agree", n.account(t.txn.Sender), id))
		}
	}
	if t.txn.Nonparticipation {
		all = append(all, fmt.Sprintf("NEVER ONLINE AGAIN: %s can never take part in the consensus", n.account(t.txn.Sender)))
	}
	if t.txn.Fee > highFee {
		all = append(all, "HIGH FEE: "+Algos(uint64(t.txn.Fee)))
	}
	return all
}

// highFee is where a fee gets a warning, 0.1 ALGO. A usual one is 0.001 ALGO.
const highFee = 100_000

// Brief says in one line what the transaction does.
func (t *Tx) Brief(n Names) string {
	from := " from " + n.account(t.txn.Sender)
	asset := func(id types.AssetIndex, amount uint64) string {
		if n.Asset != nil {
			if unit, decimals, ok := n.Asset(uint64(id)); ok {
				return strings.TrimSpace(Units(amount, decimals)+" "+Text(unit)) + fmt.Sprintf(" (asset %d)", id)
			}
		}
		return fmt.Sprintf("%d of the smallest unit of asset %d", amount, id)
	}
	switch tx := t.txn; {
	case tx.Type == types.PaymentTx:
		return Algos(uint64(tx.Amount)) + " to " + n.account(tx.Receiver) + from
	case tx.Type == types.AssetTransferTx && !tx.AssetSender.IsZero():
		return "take " + asset(tx.XferAsset, tx.AssetAmount) + " from " + n.account(tx.AssetSender) + " for " + n.account(tx.AssetReceiver)
	case tx.Type == types.AssetTransferTx && tx.AssetAmount == 0 && !tx.AssetCloseTo.IsZero():
		return fmt.Sprintf("opt out of asset %d", tx.XferAsset) + from
	case tx.Type == types.AssetTransferTx && tx.AssetAmount == 0 && tx.AssetReceiver == tx.Sender:
		return fmt.Sprintf("opt in to asset %d", tx.XferAsset) + from
	case tx.Type == types.AssetTransferTx:
		return asset(tx.XferAsset, tx.AssetAmount) + " to " + n.account(tx.AssetReceiver) + from
	case tx.Type == types.AssetConfigTx && tx.ConfigAsset == 0:
		return fmt.Sprintf("make the asset %q (%q), %s units", tx.AssetParams.AssetName, tx.AssetParams.UnitName, Units(tx.AssetParams.Total, tx.AssetParams.Decimals)) + from
	case tx.Type == types.ApplicationCallTx && tx.ApplicationID != 0:
		return fmt.Sprintf("call application %d", tx.ApplicationID) + from
	}
	return Text(cmp.Or(kinds[t.txn.Type], string(t.txn.Type))) + from
}

// Show writes every field of the transaction, one in a line.
func (t *Tx) Show(n Names) (string, error) {
	fields := map[string]any{}
	if err := msgpack.Decode(t.raw, &fields); err != nil {
		return "", err
	}
	var out strings.Builder
	line := func(label, text string) { fmt.Fprintf(&out, "  %-16s %s\n", label, text) }
	order := slices.Clone(first)
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		if !slices.Contains(order, name) {
			order = append(order, name)
		}
	}
	// Zeros are not in the encoding.
	switch t.txn.Type {
	case types.PaymentTx:
		fields["amt"], fields["rcv"] = uint64(t.txn.Amount), t.txn.Receiver[:]
	case types.AssetTransferTx:
		fields["aamt"], fields["arcv"] = t.txn.AssetAmount, t.txn.AssetReceiver[:]
	case types.ApplicationCallTx:
		fields["apan"], fields["apid"] = uint64(t.txn.OnCompletion), uint64(t.txn.ApplicationID)
	case types.AssetFreezeTx:
		fields["afrz"] = t.txn.AssetFrozen
	}
	fields["fee"] = uint64(t.txn.Fee)
	for _, name := range order {
		if v, ok := fields[name]; ok {
			text, err := t.value(name, v, n)
			if err != nil {
				return "", err
			}
			line(cmp.Or(labels[name], strconv.Quote(name)), text)
		}
	}
	line("ID", t.ID())
	return out.String(), nil
}

func (t *Tx) value(name string, v any, n Names) (string, error) {
	number, isNumber := v.(uint64)
	if i, ok := v.(int64); ok && i >= 0 {
		number, isNumber = uint64(i), true
	}
	data, isData := v.([]byte)
	switch {
	case name == "type":
		return Text(cmp.Or(kinds[t.txn.Type], string(t.txn.Type))), nil
	case name == "gh":
		if n.Network != nil {
			if known := n.Network(t.txn.GenesisHash); known != "" {
				return known, nil
			}
		}
		return "unknown, with the genesis " + base64.StdEncoding.EncodeToString(data), nil
	case isNumber && (name == "amt" || name == "fee"):
		return Algos(number), nil
	case isNumber && name == "aamt" && n.Asset != nil:
		if unit, decimals, ok := n.Asset(uint64(t.txn.XferAsset)); ok {
			return strings.TrimSpace(Units(number, decimals)+" "+Text(unit)) + fmt.Sprintf(" (%d of the smallest unit)", number), nil
		}
	case isNumber && name == "apan" && number < uint64(len(actions)):
		return actions[number], nil
	case isNumber && name == "apid" && number == 0:
		return "a new one", nil
	case isData && len(data) == 32 && (slices.Contains([]string{"snd", "rcv", "close", "rekey", "arcv", "aclose", "asnd", "fadd"}, name)):
		return n.account(types.Address(data)), nil
	case isData && name == "note" && utf8.Valid(data):
		return strconv.Quote(string(data)), nil
	}
	return show(name, v)
}

// texts are the fields with names and addresses for people. The encoding does
// not tell them from other bytes.
var texts = []string{"gen", "an", "un", "au"}

// show writes the other values as JSON. Bytes are in base64, and 32 of them can
// be an address, so that is there too.
func show(name string, v any) (string, error) {
	var out bytes.Buffer
	e := json.NewEncoder(&out)
	e.SetEscapeHTML(false)
	err := e.Encode(tidy(name, v))
	return Text(strings.TrimSpace(out.String())), err
}

func tidy(name string, v any) any {
	switch v := v.(type) {
	case []byte:
		if slices.Contains(texts, name) && utf8.Valid(v) {
			return string(v)
		}
		text := base64.StdEncoding.EncodeToString(v)
		if len(v) == 32 {
			text += " = " + types.Address(v).String()
		}
		return text
	case []any:
		list := make([]any, len(v))
		for i := range v {
			list[i] = tidy(name, v[i])
		}
		return list
	case map[string]any:
		m := map[string]any{}
		for k, one := range v {
			m[within(name, k)] = tidy(k, one)
		}
		return m
	case map[any]any:
		m := map[string]any{}
		for k, one := range v {
			key, isData := k.([]byte)
			if !isData {
				key = fmt.Append(nil, k)
			}
			m[within(name, string(key))] = tidy(string(key), one)
		}
		return m
	}
	return v
}

// within is the name for people of a value inside of a field.
func within(field, name string) string {
	if field == "apar" {
		return cmp.Or(roles[name], name)
	}
	return name
}

func (n Names) account(a types.Address) string {
	if n.Account != nil {
		if name := n.Account(a); name != "" {
			return a.String() + " (" + name + ")"
		}
	}
	return a.String()
}

func plain(text string) bool {
	return utf8.ValidString(text) && !strings.ContainsFunc(text, func(r rune) bool { return !unicode.IsPrint(r) })
}

// Text is a text of somebody else for the terminal. If it has a character that
// can move the cursor or hide a line, it is quoted.
func Text(text string) string {
	if plain(text) {
		return text
	}
	return strconv.QuoteToGraphic(text)
}
