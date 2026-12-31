package tealtest

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/algorand/go-algorand-sdk/v2/abi"
	"github.com/algorand/go-algorand-sdk/v2/client/v2/common/models"
	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/transaction"
	"github.com/algorand/go-algorand-sdk/v2/types"
)

// Contract is one build. Files holds the same bytes as tealgo build -o.
type Contract struct {
	*compiler.Artifact
	Methods []abi.Method

	path  string
	tests bool // made by BuildPrivate
}

// Build compiles a contract with the text of its template values. A
// diagnostic of the compiler ends the test.
func Build(t testing.TB, path string, templates map[string]string) *Contract {
	t.Helper()
	return BuildWith(t, path, compiler.Options{Templates: templates})
}

// BuildWith is Build with all options, such as AVM: 13.
func BuildWith(t testing.TB, path string, options compiler.Options) *Contract {
	t.Helper()
	source, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return build(t, path, source, options)
}

func build(t testing.TB, path string, source []byte, options compiler.Options) *Contract {
	t.Helper()
	c, err := compile(path, source, options)
	if err != nil {
		t.Fatal(err)
	}
	for _, note := range c.Notes() {
		t.Log(note)
	}
	if options.Module == nil {
		options.Module = compiler.ModuleOf(path)
	}
	if err := c.debug(options); err != nil {
		t.Fatal(err)
	}
	return c
}

// compile builds a source, which can be other than the one in the file.
func compile(path string, source []byte, options compiler.Options) (*Contract, error) {
	if options.Module == nil {
		options.Module = compiler.ModuleOf(path)
	}
	a, err := compiler.BuildWith(path, source, options)
	if err != nil {
		return nil, err
	}
	c := &Contract{Artifact: a, path: path}
	if text, ok := c.Files["contract.arc56.json"]; ok {
		// The SDK reads the methods of ARC-56 as they are.
		var spec struct{ Methods []abi.Method }
		if err := json.Unmarshal(text, &spec); err != nil {
			return nil, err
		}
		c.Methods = spec.Methods
	}
	return c, nil
}

// App is an application on a node.
type App struct {
	*Contract
	ID   uint64 // zero until the application exists
	Node *Node
}

// Address is the account of the application.
func (a *App) Address() types.Address { return crypto.GetApplicationAddress(a.ID) }

// Create creates the application with a method, or with a bare call if the
// name is empty.
func (n *Node) Create(c *Contract, from crypto.Account, method string, args ...any) (*App, error) {
	a := &App{Contract: c, Node: n}
	p, err := a.Params(from, method, args...)
	if err != nil {
		return nil, err
	}
	_, err = a.Send(p)
	return a, err
}

// Attach returns an application that another one created from the program of c.
// Build c with the values that the other source gives it. From then on the node
// also explains failures in this application.
func (n *Node) Attach(c *Contract, id uint64) *App {
	a := &App{Contract: c, ID: id, Node: n}
	n.know(a)
	return a
}

// Call calls a method and returns its result as the SDK decodes it. An empty
// name makes a bare call. If the contract refuses, the error is a *Failure.
func (a *App) Call(from crypto.Account, method string, args ...any) (any, error) {
	p, err := a.Params(from, method, args...)
	if err != nil {
		return nil, err
	}
	r, err := a.Send(p)
	return r.ReturnValue, err
}

// Params describes one call for Send or for a group of the SDK. Change its
// fields to add references, boxes, a higher fee or another action. The method
// is a name, or a signature if several methods share the name.
func (a *App) Params(from crypto.Account, method string, args ...any) (transaction.AddMethodCallParams, error) {
	sp, err := a.Node.params()
	if err != nil {
		return transaction.AddMethodCallParams{}, err
	}
	p := transaction.AddMethodCallParams{
		AppID: a.ID, MethodArgs: args, Sender: from.Address, SuggestedParams: sp, Note: a.Node.note(),
		Signer: transaction.BasicAccountTransactionSigner{Account: from},
	}
	if a.ID == 0 {
		if a.App == nil || a.App.Signature != nil {
			return p, fmt.Errorf("%s is not an application", a.path)
		}
		if a.tests {
			if err := notPublic(sp); err != nil {
				return p, err
			}
		}
		size := func(n [2]int) types.StateSchema {
			return types.StateSchema{NumUint: uint64(n[0]), NumByteSlice: uint64(n[1])}
		}
		p.ApprovalProgram, p.ClearProgram = a.Files["approval.bin"], a.Files["clear.bin"]
		p.GlobalSchema, p.LocalSchema = size(a.App.Global.Reserved), size(a.App.Local.Reserved)
		p.ExtraPages = uint32(a.App.Extra)
	}
	if method == "" {
		return p, nil
	}
	found := slices.DeleteFunc(slices.Clone(a.Methods), func(m abi.Method) bool {
		return m.Name != method && m.GetSignature() != method
	})
	if len(found) != 1 {
		return p, fmt.Errorf("%s has %d methods %q", a.path, len(found), method)
	}
	p.Method = found[0]
	return p, nil
}

// Send sends one call and waits for it. The result holds the transaction with
// its logs, also after a bare call.
func (a *App) Send(p transaction.AddMethodCallParams) (r transaction.ABIMethodResult, err error) {
	ctx := context.Background()
	var group transaction.AtomicTransactionComposer
	if err := Add(&group, p); err != nil {
		return r, err
	}
	done, err := group.Execute(a.Node.Algod, ctx, 4)
	if err != nil {
		if a.ID == 0 {
			return r, a.Node.explain(err, a.Contract)
		}
		return r, a.Node.Explain(err)
	}
	if len(done.MethodResults) == 1 {
		r = done.MethodResults[0]
	} else {
		r.TxID = done.TxIDs[len(done.TxIDs)-1]
		if r.TransactionInfo, _, err = a.Node.Algod.PendingTransactionInformation(r.TxID).Do(ctx); err != nil {
			return r, err
		}
	}
	if a.ID == 0 {
		a.ID = r.TransactionInfo.ApplicationIndex
		a.Node.know(a)
	}
	return r, r.DecodeError
}

// Add adds a call to a group. The SDK's own AddMethodCall has no bare calls.
func Add(group *transaction.AtomicTransactionComposer, p transaction.AddMethodCallParams) error {
	if p.Method.Name != "" {
		return group.AddMethodCall(p)
	}
	args := [][]byte{}
	for _, v := range p.MethodArgs {
		b, ok := v.([]byte)
		if !ok {
			return fmt.Errorf("a bare call takes []byte arguments, not %T", v)
		}
		args = append(args, b)
	}
	var tx types.Transaction
	var err error
	if p.UseAccess {
		tx, err = transaction.MakeApplicationCallTxWithAccess(p.AppID, args, p.ForeignAccounts, p.ForeignApps, p.ForeignAssets,
			p.BoxReferences, p.Holdings, p.Locals, p.OnComplete, p.ApprovalProgram, p.ClearProgram, p.GlobalSchema, p.LocalSchema,
			p.ExtraPages, p.RejectVersion, p.SuggestedParams, p.Sender, p.Note, types.Digest{}, p.Lease, p.RekeyTo)
	} else {
		tx, err = transaction.MakeApplicationCallTxWithBoxes(p.AppID, args, p.ForeignAccounts, p.ForeignApps, p.ForeignAssets,
			p.BoxReferences, p.OnComplete, p.ApprovalProgram, p.ClearProgram, p.GlobalSchema, p.LocalSchema, p.ExtraPages, p.RejectVersion,
			p.SuggestedParams, p.Sender, p.Note, types.Digest{}, p.Lease, p.RekeyTo)
	}
	if err != nil {
		return err
	}
	return group.AddTransaction(transaction.TransactionWithSigner{Txn: tx, Signer: p.Signer})
}

// Global returns the value of a key as uint64 or []byte, or nil without one.
func (a *App) Global(t testing.TB, key string) any {
	t.Helper()
	app, err := a.Node.Algod.GetApplicationByID(a.ID).Do(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return lookup(t, app.Params.GlobalState, key)
}

// Local is Global for the local state of an account. An account that has not
// opted in has no values.
func (a *App) Local(t testing.TB, account types.Address, key string) any {
	t.Helper()
	info, err := a.Node.Algod.AccountApplicationInformation(account.String(), a.ID).Do(context.Background())
	if err != nil && !strings.HasPrefix(err.Error(), "HTTP 404") {
		t.Fatal(err)
	}
	return lookup(t, info.AppLocalState.KeyValue, key)
}

func lookup(t testing.TB, state []models.TealKeyValue, key string) any {
	t.Helper()
	for _, row := range state {
		if row.Key != base64.StdEncoding.EncodeToString([]byte(key)) {
			continue
		}
		if row.Value.Type == 2 {
			return row.Value.Uint
		}
		value, err := base64.StdEncoding.DecodeString(row.Value.Bytes)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	return nil
}

// Failure is a refusal by a program, at the place in its source.
type Failure struct {
	App     uint64 // zero if the failed call was to create the application
	PC      int
	File    string // of a package, its path below the root of the module
	Line    int
	Source  string  // the text of the operation that failed
	Message string  // of the assertion, or what the entry of the contract refuses, or empty
	Places  []Place // all that can have failed there, if they share a logged error
	Err     error   // the answer of the node
}

// Place is one operation in a source.
type Place struct {
	File   string
	Line   int
	Source string
}

func (f *Failure) Error() string {
	what := f.Message
	if what == "" {
		what = f.Source
	}
	at := fmt.Sprintf("%s:%d", f.File, f.Line)
	for i, p := range f.Places {
		if i > 0 {
			at += fmt.Sprintf(" or %s:%d", p.File, p.Line)
		}
	}
	return fmt.Sprintf("%s: %s (pc %d): %v", at, what, f.PC, f.Err)
}

func (f *Failure) Unwrap() error { return f.Err }

// place is how a node names the failed program. The innermost comes first.
var place = regexp.MustCompile(`Details: app=(\d+), pc=(\d+)`)

// Explain turns the error of a group into a *Failure if a program of an
// application that this node created has failed. It returns others as is.
func (n *Node) Explain(err error) error { return n.explain(err, nil) }

func (n *Node) explain(err error, created *Contract) error {
	at := place.FindStringSubmatch(err.Error())
	if at == nil {
		return err
	}
	f := &Failure{Err: err}
	f.App, _ = strconv.ParseUint(at[1], 10, 64)
	f.PC, _ = strconv.Atoi(at[2])
	n.mu.Lock()
	c := n.apps[f.App]
	n.mu.Unlock()
	if c == nil {
		// An application under creation has no known number yet.
		if created == nil || strings.Contains(err.Error(), "inner tx") {
			return err
		}
		c, f.App = created, 0
	}
	var m struct {
		Instructions []struct {
			PC         [2]int
			Start, End int
			Message    string
			Synthetic  string
			Argument   []int
			Places     [][2]int
		}
	}
	if json.Unmarshal(c.Files["approval.map.json"], &m) != nil {
		return err
	}
	for _, in := range m.Instructions {
		if in.PC[0] == f.PC {
			first := c.place(in.Start, in.End)
			if in.Message == "" {
				if len(in.Argument) == 2 {
					first = c.place(in.Argument[0], in.Argument[1])
				}
				in.Message = c.entry(in.Synthetic, first)
			}
			f.File, f.Line, f.Source, f.Message = first.File, first.Line, first.Source, in.Message
			for _, p := range in.Places {
				f.Places = append(f.Places, c.place(p[0], p[1]))
			}
			return f
		}
	}
	return err
}

// entry says what the code in front of a method refuses, which has no text of
// its own. It is empty for all other code.
func (c *Contract) entry(role string, at Place) string {
	if role == "decode" {
		return "an argument or a stored value is not the encoding of its type"
	}
	if role != "dispatch" {
		return ""
	}
	// An argument is a name with a type, the rest has the place of the package.
	name, kind, ok := strings.Cut(at.Source, " ")
	if !ok || name == "package" {
		return "no method takes this call: its name and types, the number of arguments, or an action such as OptIn or DeleteApplication does not fit"
	}
	kind = kind[strings.LastIndex(kind, " ")+1:]
	name = strings.TrimSuffix(name, ",")
	method, other := "", "" // as clients call it
	for i, line := range strings.Split(string(c.App.Source(0).Text), "\n") {
		if m := renamed.FindStringSubmatch(line); m != nil {
			other = m[1]
		} else if m := declared.FindStringSubmatch(line); m != nil {
			if i < at.Line {
				method = cmp.Or(other, strings.ToLower(m[1][:1])+m[1][1:])
			}
			other = ""
		}
	}
	if transactions[kind] {
		return fmt.Sprintf("%s: the group has no %s transaction for the argument %s. It stands directly before the call, several in the order of the parameters", method, kind, name)
	}
	return fmt.Sprintf("%s: the argument %s is not the encoding of a value of type %s", method, name, kind)
}

var (
	renamed      = regexp.MustCompile(`^//tealgo:method .*\bname=(\S+)`)
	declared     = regexp.MustCompile(`^func (\w+)\(`)
	transactions = map[string]bool{"txn": true, "pay": true, "keyreg": true, "acfg": true, "axfer": true, "afrz": true, "appl": true}
)

func (c *Contract) place(start, end int) Place {
	s := c.App.Source(start)
	from, to := start-s.Start, end-s.Start
	p := Place{c.path, 1 + bytes.Count(s.Text[:from], []byte("\n")), string(s.Text[from:to])}
	if s.Package != "" {
		p.File = s.Name
	}
	return p
}

func (n *Node) know(a *App) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.apps == nil {
		n.apps = map[uint64]*Contract{}
	}
	n.apps[a.ID] = a.Contract
}

// note makes otherwise equal transactions differ.
func (n *Node) note() []byte {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.notes++
	return binary.BigEndian.AppendUint64(nil, n.notes)
}

// params fixes the fee at the minimum, so that a test states a higher one.
func (n *Node) params() (types.SuggestedParams, error) {
	sp, err := n.Algod.SuggestedParams().Do(context.Background())
	sp.FlatFee, sp.Fee = true, types.MicroAlgos(sp.MinFee)
	return sp, err
}
