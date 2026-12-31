package tealtest

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/algorand/go-algorand-sdk/v2/abi"
	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/transaction"
	"github.com/algorand/go-algorand-sdk/v2/types"
)

// State is what an application has when a test starts.
type State struct {
	Values  Values            // of the global state and of boxes
	Local   []Member          // the accounts that have opted in
	Assets  map[uint64]uint64 // the units that the application holds, from the account that prepares it
	Balance uint64            // in microAlgos, or zero for the least that the ledger takes
}

// Values has a value for each variable in the storage of a contract, by the
// name in the source or the one in its ARC-56 file. They are written as the
// arguments of a method: a record is a []any. A map has Entries.
type Values map[string]any

// Entries are the keys and values of a map in storage: {{ann.Address, 5}}.
type Entries [][2]any

// Member is an account with its local state, which can be empty.
type Member struct {
	Account crypto.Account
	Values  Values
}

// setter creates the application in place of the contract, writes and lets
// itself be replaced. Its operations take keys and values as they are stored.
const setter = `//tealgo:app global=1,1 local=1,1
package setter

//tealgo:bare create NoOp
func Create() {}

//tealgo:bare call OptIn
func Join() {}

//tealgo:bare call UpdateApplication
func Replace() {}

//tealgo:method
func GlobalUint(key bytes, value uint64) { GPut(key, value) }

//tealgo:method
func GlobalBytes(key bytes, value bytes) { GPut(key, value) }

//tealgo:method
func LocalUint(key bytes, value uint64) { LPut(txn.Sender, key, value) }

//tealgo:method
func LocalBytes(key bytes, value bytes) { LPut(txn.Sender, key, value) }

//tealgo:method
func WriteBox(name bytes, size uint64, start uint64, data bytes) {
	_ = BoxCreate(name, size)
	BoxReplace(name, start, data)
}

//tealgo:method
func Hold(id uint64) {
	itxn.Submit(itxn.AssetTransfer{Asset: id, Receiver: app.Address, Amount: 0, Fee: 0})
}

//tealgo:clear
func Clear() bool { return true }
`

const (
	perCall  = 1_900 // bytes of a box in one call, whose arguments have 2,048
	perBox   = 2_048 // bytes of a box that one reference lets a group use
	perGroup = 16
	least    = 100_000 // microAlgos for an account, and for each asset
)

// Prepare creates an application that has a state already, as if calls had made
// it. The account becomes its creator. No code of the contract runs: a small
// program of this package creates the application with the schema of the
// contract, writes the state and is then replaced by the contract, byte for
// byte. So the version of the application is 1 and not 0. It is an error if a
// name is not in the storage of the contract or a value does not fit its type.
//
// It works on private networks only.
func (n *Node) Prepare(c *Contract, from crypto.Account, state State) (*App, error) {
	a := &App{Contract: c, Node: n}
	create, err := a.Params(from, "")
	if err != nil {
		return nil, err
	}
	if err := notPublic(create.SuggestedParams); err != nil {
		return nil, err
	}
	stored, err := c.storage()
	if err != nil {
		return nil, err
	}
	rows, err := stored.rows(state.Values, "global", "box")
	if err != nil {
		return nil, err
	}
	need := uint64(len(state.Assets)) * least
	for _, r := range rows {
		if r.scope == "box" {
			need += 2_500 + 400*uint64(len(r.key)+len(r.bytes))
		}
	}
	if need > 0 || state.Balance > 0 {
		need += least
	}
	if state.Balance == 0 {
		state.Balance = need
	} else if state.Balance < need {
		return nil, fmt.Errorf("the balance %d is less than the %d that the ledger demands for this state", state.Balance, need)
	}
	local := make([][]row, len(state.Local))
	for i, m := range state.Local {
		if local[i], err = stored.rows(m.Values, "local"); err != nil {
			return nil, err
		}
	}

	writes, err := compile("setter.go", []byte(setter), compiler.Options{AVM: c.Target.Version})
	if err != nil {
		return nil, err
	}
	s := &App{Contract: writes, Node: n}
	create.ApprovalProgram, create.ClearProgram = s.Files["approval.bin"], s.Files["clear.bin"]
	if _, err := s.Send(create); err != nil {
		return nil, err
	}

	q := &queue{app: s}
	if state.Balance > 0 {
		tx, err := transaction.MakePaymentTxn(from.Address.String(), s.Address().String(), state.Balance, n.note(), "", create.SuggestedParams)
		q.add("the balance", transaction.TransactionWithSigner{Txn: tx, Signer: create.Signer}, err)
	}
	for _, r := range rows {
		q.write(from, r)
	}
	for i, m := range state.Local {
		p, err := s.Params(m.Account, "")
		p.OnComplete = types.OptInOC
		q.call("the opt-in of "+m.Account.Address.String(), p, err)
		for _, r := range local[i] {
			q.write(m.Account, r)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(state.Assets)) {
		what := fmt.Sprintf("the asset %d", id)
		p, err := s.Params(from, "hold", id)
		p.ForeignAssets = []uint64{id}
		p.SuggestedParams.Fee *= 2
		q.call(what, p, err)
		if units := state.Assets[id]; units > 0 {
			tx, err := transaction.MakeAssetTransferTxn(from.Address.String(), s.Address().String(), units, n.note(), create.SuggestedParams, "", id)
			q.add(what, transaction.TransactionWithSigner{Txn: tx, Signer: create.Signer}, err)
		}
	}
	replace, err := s.Params(from, "")
	replace.OnComplete = types.UpdateApplicationOC
	replace.ApprovalProgram, replace.ClearProgram = c.Files["approval.bin"], c.Files["clear.bin"]
	q.call("the programs", replace, err)
	if q.send(); q.err != nil {
		return nil, q.err
	}
	return n.Attach(c, s.ID), nil
}

// notPublic returns an error on a network that anybody can use.
func notPublic(sp types.SuggestedParams) error {
	for name, hash := range public {
		if base64.StdEncoding.EncodeToString(sp.GenesisHash) == hash {
			return fmt.Errorf("this is for tests on a private network, not for %s", name)
		}
	}
	return nil
}

// queue sends calls in groups. After an error it does nothing.
type queue struct {
	app   *App
	group transaction.AtomicTransactionComposer
	names []string // what the transactions of the group are for
	err   error
}

func (q *queue) add(what string, tx transaction.TransactionWithSigner, err error) {
	q.put(what, err, func() error { return q.group.AddTransaction(tx) })
}

func (q *queue) call(what string, p transaction.AddMethodCallParams, err error) {
	q.put(what, err, func() error { return Add(&q.group, p) })
}

func (q *queue) put(what string, err error, add func() error) {
	if q.err == nil && q.group.Count() == perGroup {
		q.send()
	}
	if q.err != nil {
		return
	}
	if err == nil {
		err = add()
	}
	if err != nil {
		q.err = fmt.Errorf("%s: %w", what, err)
	}
	if !slices.Contains(q.names, what) {
		q.names = append(q.names, what)
	}
}

func (q *queue) send() {
	if q.err != nil {
		return
	}
	if _, err := q.group.Execute(q.app.Node.Algod, context.Background(), 4); err != nil {
		q.err = fmt.Errorf("the node refuses one of %s: %w", strings.Join(q.names, ", "), err)
	}
	q.group, q.names = transaction.AtomicTransactionComposer{}, nil
}

func (q *queue) write(from crypto.Account, r row) {
	switch {
	case r.scope == "box":
		for at := 0; at < len(r.bytes); at += perCall {
			p, err := q.app.Params(from, "writeBox", r.key, len(r.bytes), at, r.bytes[at:min(at+perCall, len(r.bytes))])
			// Its first reference names the box, the others only add bytes.
			p.UseAccess = true
			p = withEmpty(p, uint64((len(r.bytes)-1)/perBox))
			p.BoxReferences = append([]types.AppBoxReference{{AppID: q.app.ID, Name: r.key}}, p.BoxReferences...)
			q.call(r.name, p, err)
		}
	case r.uint:
		p, err := q.app.Params(from, r.scope+"Uint", r.key, r.number)
		q.call(r.name, p, err)
	default:
		p, err := q.app.Params(from, r.scope+"Bytes", r.key, r.bytes)
		q.call(r.name, p, err)
	}
}

// row is one entry of the storage as the ledger has it.
type row struct {
	name, scope string // name in the source
	key, bytes  []byte
	uint        bool // the value is number
	number      uint64
}

// storage is what the ARC-56 file says about the storage of a contract.
type storage struct {
	path    string
	structs map[string][]struct {
		Name string
		Type json.RawMessage
	}
	vars map[string]variable // by scope and name
}

type variable struct {
	Key, Prefix        []byte
	KeyType, ValueType string
	many               bool
}

func (c *Contract) storage() (*storage, error) {
	s := &storage{path: c.path, vars: map[string]variable{}}
	text, ok := c.Files["contract.arc56.json"]
	if !ok {
		return nil, fmt.Errorf("%s has no ARC-56 file that names its storage", c.path)
	}
	var file struct {
		Structs json.RawMessage
		State   struct {
			Keys, Maps map[string]map[string]variable
		}
	}
	err := json.Unmarshal(text, &file)
	if err == nil {
		err = json.Unmarshal(file.Structs, &s.structs)
	}
	if err != nil {
		return nil, err
	}
	for scope, vars := range file.State.Keys {
		for name, v := range vars {
			s.vars[scope+" "+name] = v
		}
	}
	for scope, vars := range file.State.Maps {
		for name, v := range vars {
			v.many = true
			s.vars[scope+" "+name] = v
		}
	}
	return s, nil
}

// rows encodes values for the variables of some scopes.
func (s *storage) rows(values Values, scopes ...string) (rows []row, err error) {
	for _, name := range slices.Sorted(maps.Keys(values)) {
		var found []string
		for _, scope := range []string{"global", "local", "box"} {
			for _, name := range slices.Compact([]string{name, strings.ToLower(name[:min(1, len(name))]) + name[min(1, len(name)):]}) {
				if _, ok := s.vars[scope+" "+name]; ok {
					found = append(found, scope+" "+name)
				}
			}
		}
		if len(found) == 0 {
			return nil, fmt.Errorf("%s has no variable %q in storage, only %s", s.path, name, strings.Join(slices.Sorted(maps.Keys(s.vars)), ", "))
		}
		fits := slices.DeleteFunc(slices.Clone(found), func(f string) bool {
			scope, _, _ := strings.Cut(f, " ")
			return !slices.Contains(scopes, scope)
		})
		if len(fits) != 1 {
			return nil, fmt.Errorf("%s: %s cannot stand here, or it is not the only one", name, strings.Join(found, ", "))
		}
		v := s.vars[fits[0]]
		scope, _, _ := strings.Cut(fits[0], " ")
		add := func(name string, key []byte, value any) error {
			r := row{name: name, scope: scope, key: key}
			if r.uint, r.number, r.bytes, err = s.encode(v.ValueType, value); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			if slices.ContainsFunc(rows, func(other row) bool { return other.scope == scope && string(other.key) == string(key) }) {
				return fmt.Errorf("%s is there twice", name)
			}
			rows = append(rows, r)
			return nil
		}
		if !v.many {
			if err := add(name, v.Key, values[name]); err != nil {
				return nil, err
			}
			continue
		}
		entries, ok := values[name].(Entries)
		if !ok {
			return nil, fmt.Errorf("%s is a map: its value must be tealtest.Entries, not %T", name, values[name])
		}
		for i, e := range entries {
			_, _, key, err := s.encode(v.KeyType, e[0])
			if err != nil {
				return nil, fmt.Errorf("%s, key %d: %w", name, i, err)
			}
			if err := add(fmt.Sprintf("%s, entry %d", name, i), slices.Concat(v.Prefix, key), e[1]); err != nil {
				return nil, err
			}
		}
	}
	return rows, nil
}

// encode gives a value the form that it has in storage.
func (s *storage) encode(kind string, value any) (isUint bool, number uint64, encoded []byte, err error) {
	if kind == "AVMBytes" {
		switch v := value.(type) {
		case []byte:
			return false, 0, v, nil
		case string:
			return false, 0, []byte(v), nil
		}
		return false, 0, nil, fmt.Errorf("%T is no value for bytes, which takes a []byte or a string", value)
	}
	wire := kind
	if kind == "AVMUint64" {
		wire = "uint64"
	} else if wire, err = s.wire(kind, 0); err != nil {
		return false, 0, nil, err
	}
	t, err := abi.TypeOf(wire)
	if err != nil {
		return false, 0, nil, err
	}
	if encoded, err = t.Encode(value); err != nil {
		return false, 0, nil, fmt.Errorf("%v (%T) is no value for %s: %w", value, value, wire, err)
	}
	if kind != "AVMUint64" {
		return false, 0, encoded, nil
	}
	for _, b := range encoded {
		number = number<<8 | uint64(b)
	}
	return true, number, nil, nil
}

// wire is the type with a tuple in place of a record.
func (s *storage) wire(kind string, depth int) (string, error) {
	fields, ok := s.structs[kind]
	if !ok {
		return kind, nil
	}
	if depth > 16 {
		return "", errors.New("the records of the ARC-56 file are too deep")
	}
	types := []string{}
	for _, f := range fields {
		var name string
		if err := json.Unmarshal(f.Type, &name); err != nil {
			return "", fmt.Errorf("the type of the field %s: %w", f.Name, err)
		}
		t, err := s.wire(name, depth+1)
		if err != nil {
			return "", err
		}
		types = append(types, t)
	}
	return "(" + strings.Join(types, ",") + ")", nil
}
