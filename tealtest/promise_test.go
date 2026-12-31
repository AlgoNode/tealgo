package tealtest_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/fill"
	"github.com/AlgoNode/tealgo/internal/laters"
	"github.com/AlgoNode/tealgo/tealtest"
	"github.com/algorand/go-algorand-sdk/v2/abi"
	"github.com/algorand/go-algorand-sdk/v2/client/v2/common/models"
	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/transaction"
	"github.com/algorand/go-algorand-sdk/v2/types"
)

// promisedEntry is a record in compiler/testdata/promise, see entry there.
type promisedEntry struct {
	Node      string            `json:"node,omitempty"`
	AVM       int               `json:"avm,omitempty"`
	Templates map[string]string `json:"templates,omitempty"`
	Later     map[string]string `json:"later,omitempty"`
	Peers     []string          `json:"peers,omitempty"`
	Interface json.RawMessage   `json:"interface,omitempty"`
	Manifest  json.RawMessage   `json:"manifest,omitempty"`
	Calls     []recorded        `json:"calls"`
}

type recorded struct {
	Action  string              `json:"action,omitempty"`
	App     string              `json:"app,omitempty"`
	Method  string              `json:"method,omitempty"`
	Args    []string            `json:"args,omitempty"`
	Fields  map[string]string   `json:"fields,omitempty"`
	Group   []map[string]string `json:"group,omitempty"`
	Refs    []string            `json:"refs,omitempty"`
	Outcome string              `json:"outcome"`
	Said    string              `json:"said,omitempty"`
	Logs    []string            `json:"logs,omitempty"`
	Sent    []string            `json:"sent,omitempty"`
	State   *kept               `json:"state,omitempty"`
}

type kept struct {
	Global map[string]string            `json:"global,omitempty"`
	Local  map[string]map[string]string `json:"local,omitempty"`
	Boxes  map[string]string            `json:"boxes,omitempty"`
}

// The compiler suite plays most of these records on a small interpreter. Here the
// reference node does the same calls and has to agree with each of them in
// outcome, logs, inner transactions and state. The entries with "node" have what
// the interpreter lacks: only this test holds their calls, and it makes their
// records too, with TEALGO_PROMISE=record for new ones and again for all.
func TestPromisedCalls(t *testing.T) {
	changed := changedEntries(t)
	for _, c := range promisedReleases(t) {
		for _, version := range c.versions {
			t.Run(c.dir+"/"+strconv.Itoa(version), func(t *testing.T) {
				node := tealtest.StartAVM(t, version)
				sources, err := filepath.Glob("../compiler/testdata/promise/" + c.dir + "/*.go")
				if err != nil {
					t.Fatal(err)
				}
				seen, made := 0, 0
				for _, source := range sources {
					seen++
					name := strings.TrimSuffix(filepath.Base(source), ".go")
					if calls, ok := changed[c.dir+"/"+name]; ok { // a later version has another entry
						made += calls
						continue
					}
					t.Run(name, func(t *testing.T) {
						replay(t, node, source, compiler.Options{AVM: version, Plain: true})
						made += replay(t, node, source, compiler.Options{AVM: version})
					})
				}
				if seen != c.entries || made != c.calls {
					t.Errorf("%d entries with %d calls instead of %d with %d", seen, made, c.entries, c.calls)
				}
			})
		}
	}
}

// The same calls hold for programs whose named constants are values that are
// filled in after the build, see package laters. So each step is tested, from
// the source to the filled bytes: what the passes make of such a value, where it
// stands, and that nothing else shares its place.
func TestPromisedLaters(t *testing.T) {
	laters.Constants = true
	defer func() { laters.Constants = false }()
	changed, node := changedEntries(t), tealtest.StartAVM(t, 14)
	filled, calls := 0, 0
	for _, c := range promisedReleases(t) {
		sources, err := filepath.Glob("../compiler/testdata/promise/" + c.dir + "/*.go")
		if err != nil {
			t.Fatal(err)
		}
		for _, source := range sources {
			name := strings.TrimSuffix(filepath.Base(source), ".go")
			if _, ok := changed[c.dir+"/"+name]; ok {
				continue
			}
			t.Run(c.dir+"/"+name, func(t *testing.T) {
				before := laters.Filled
				if n := replay(t, node, source, compiler.Options{AVM: 14}); laters.Filled > before {
					filled, calls = filled+1, calls+n
				}
			})
		}
	}
	if filled < 20 || calls < 500 {
		t.Errorf("%d sources with %d calls have such values", filled, calls)
	}
}

type promisedRelease struct {
	dir            string
	versions       []int
	entries, calls int
}

// changedEntries counts the calls of the entries that changes.tsv names. TestPromise
// checks the rows.
func changedEntries(t *testing.T) map[string]int {
	const dir = "../compiler/testdata/promise/"
	text, err := os.ReadFile(dir + "changes.tsv")
	if err != nil {
		t.Fatal(err)
	}
	all := map[string]int{}
	for line := range strings.Lines(string(text)) {
		name, _, _ := strings.Cut(line, "\t")
		data, err := os.ReadFile(dir + name + ".json")
		if err != nil {
			continue // a line of a list, or a program for tools/room
		}
		var e struct{ Calls []json.RawMessage }
		if err := json.Unmarshal(data, &e); err != nil {
			t.Fatal(err)
		}
		all[name] = len(e.Calls)
	}
	return all
}

// promisedReleases reads the list that the compiler suite has too.
func promisedReleases(t *testing.T) (all []promisedRelease) {
	text, err := os.ReadFile("../compiler/testdata/promise/releases.tsv")
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(text)) {
		if strings.HasPrefix(line, "#") {
			continue
		}
		var r promisedRelease
		var avms string
		if _, err := fmt.Sscan(line, &r.dir, &avms, &r.entries, &r.calls); err != nil {
			t.Fatal(line, err)
		}
		for _, avm := range strings.Split(avms, ",") {
			r.versions = append(r.versions, must[int](t)(strconv.Atoi(avm)))
		}
		all = append(all, r)
	}
	return all
}

// stage is what one replay of an entry has on the ledger. The records have
// made-up names for it, because the real ones are others in each run.
type stage struct {
	t             *testing.T
	node          *tealtest.Node
	user, other   crypto.Account
	fees          types.Address // where the fees of this network go
	app           *tealtest.App
	peers         []*tealtest.App
	apps, assets  []uint64 // apps begins with the application of the entry
	words         []string // pairs of a word in an argument and its value
	real, made_up []string // pairs for all else
}

const (
	madeUpAsset = 0x0a55e700
	madeUpApp   = 0x0a990000
)

func hexOf(b []byte) string { return hex.EncodeToString(b) }

// know gives real things their names.
func (s *stage) know() {
	s.words, s.real, s.made_up = nil, nil, nil
	add := func(word, value, made, real string) {
		if s.words = append(s.words, word, value); made != real {
			s.real, s.made_up = append(s.real, made, real), append(s.made_up, real, made)
		}
	}
	number := func(word string, made, real uint64) {
		add(word, strconv.FormatUint(real, 10), fmt.Sprintf("%016x", made), fmt.Sprintf("%016x", real))
		add(word, strconv.FormatUint(real, 10), strconv.FormatUint(made, 10), strconv.FormatUint(real, 10))
	}
	address := func(word string, made string, real types.Address) { add(word, real.String(), made, hexOf(real[:])) }
	address("$user", strings.Repeat("11", 32), s.user.Address)
	address("$other", strings.Repeat("33", 32), s.other.Address)
	address("$fees", strings.Repeat("fe", 32), s.fees)
	for i := len(s.apps) - 1; i >= 0; i-- { // $app12 before $app1
		made := strings.Repeat("22", 32)
		if i > 0 {
			made = strings.Repeat("a9", 31) + fmt.Sprintf("%02x", i)
		}
		if s.apps[i] != 0 {
			number(fmt.Sprintf("$app%d", i), madeUpApp+uint64(i), s.apps[i])
		}
		itself := crypto.GetApplicationAddress(s.apps[i])
		if program := s.app.Files["program.bin"]; i == 0 && program != nil { // a signature has an account and no application
			ls, err := crypto.MakeLogicSigAccountEscrowChecked(program, nil)
			s.must(err)
			itself, err = ls.Address()
			s.must(err)
		}
		address(fmt.Sprintf("$account%d", i), made, itself)
	}
	for i := len(s.assets) - 1; i >= 0; i-- {
		number(fmt.Sprintf("$asset%d", i+1), madeUpAsset+uint64(i+1), s.assets[i])
	}
	// Two addresses are too long for the name of a box, so contracts hash them.
	var made, real []string
	for i, name := range s.words {
		if name == "$user" || name == "$other" || strings.HasPrefix(name, "$account") && len(name) == 9 {
			who, err := types.DecodeAddress(s.words[i+1])
			s.must(err)
			at := slices.Index(s.real, hexOf(who[:]))
			made, real = append(made, s.real[at-1]), append(real, s.real[at])
		}
	}
	for i := range made {
		for j := range made {
			from, to := s.raw("0x"+real[i]+real[j]), must[[]byte](s.t)(hex.DecodeString(made[i]+made[j]))
			for _, pair := range [][2][32]byte{{sha256.Sum256(to), sha256.Sum256(from)}, {sha512.Sum512_256(to), sha512.Sum512_256(from)}} {
				one, other := hexOf(pair[0][:]), hexOf(pair[1][:])
				s.real, s.made_up = append(s.real, one, other), append(s.made_up, other, one)
			}
		}
	}
}

var errorLog = regexp.MustCompile(`^ERR:`)

var numbers = regexp.MustCompile(`\b[0-9]+\b`)

var digits = regexp.MustCompile(`0x(?:[0-9a-f]{2})+`)

// swap replaces made-up values by real ones, or the reverse. A decimal number
// stands alone. In hexadecimal digits a number has 16 of them and begins with a
// whole byte, like an address.
func swap(s string, pairs []string) string {
	inside := func(text string) string {
		var out strings.Builder
	next:
		for at := 0; at < len(text); at += 2 {
			for i := 0; i < len(pairs); i += 2 {
				if n := len(pairs[i]); (n == 16 || n == 64) && strings.HasPrefix(text[at:], pairs[i]) {
					out.WriteString(pairs[i+1])
					at += n - 2
					continue next
				}
			}
			out.WriteString(text[at : at+2])
		}
		return out.String()
	}
	s = digits.ReplaceAllStringFunc(s, inside)
	return numbers.ReplaceAllStringFunc(s, func(n string) string {
		for i := 0; i < len(pairs); i += 2 {
			if pairs[i] == n {
				return pairs[i+1]
			}
		}
		return n
	})
}

func (s *stage) must(err error) {
	s.t.Helper()
	if err != nil {
		s.t.Fatal(err)
	}
}

// raw gives the bytes of a value in hexadecimal digits.
func (s *stage) raw(text string) []byte {
	s.t.Helper()
	data, err := hex.DecodeString(strings.TrimPrefix(swap(text, s.real), "0x"))
	s.must(err)
	return data
}

// argument encodes one of a call. 0x is before the encoding itself and hex:
// before the content of bytes. All else is what the SDK reads for the type, with
// the names of the stage: 5, "$user" or [1,$asset1].
func (s *stage) argument(kind, text string) []byte {
	s.t.Helper()
	if strings.HasPrefix(text, "0x") {
		return s.raw(text)
	}
	of, err := abi.TypeOf(kind)
	s.must(err)
	var value any
	if content, ok := strings.CutPrefix(text, "hex:"); ok {
		value = s.raw(content)
	} else if value, err = of.UnmarshalFromJSON([]byte(strings.NewReplacer(s.words...).Replace(text))); err != nil {
		s.t.Fatal(kind, text, err)
	}
	data, err := of.Encode(value)
	s.must(err)
	return data
}

// fieldPaths has the names that the AVM gives to fields of the SDK's transaction.
var fieldPaths = map[string]string{
	"Sender": "Sender", "Fee": "Fee", "FirstValid": "FirstValid", "LastValid": "LastValid", "Note": "Note", "Lease": "Lease", "RekeyTo": "RekeyTo",
	"Receiver": "Receiver", "Amount": "Amount", "CloseRemainderTo": "CloseRemainderTo",
	"XferAsset": "XferAsset", "AssetAmount": "AssetAmount", "AssetSender": "AssetSender", "AssetReceiver": "AssetReceiver", "AssetCloseTo": "AssetCloseTo",
	"ConfigAsset": "ConfigAsset", "ConfigAssetTotal": "AssetParams.Total", "ConfigAssetDecimals": "AssetParams.Decimals",
	"ConfigAssetDefaultFrozen": "AssetParams.DefaultFrozen", "ConfigAssetUnitName": "AssetParams.UnitName", "ConfigAssetName": "AssetParams.AssetName",
	"ConfigAssetURL": "AssetParams.URL", "ConfigAssetMetadataHash": "AssetParams.MetadataHash", "ConfigAssetManager": "AssetParams.Manager",
	"ConfigAssetReserve": "AssetParams.Reserve", "ConfigAssetFreeze": "AssetParams.Freeze", "ConfigAssetClawback": "AssetParams.Clawback",
	"FreezeAsset": "FreezeAsset", "FreezeAssetAccount": "FreezeAccount", "FreezeAssetFrozen": "AssetFrozen",
	"VotePK": "VotePK", "SelectionPK": "SelectionPK", "StateProofPK": "StateProofPK", "VoteFirst": "VoteFirst", "VoteLast": "VoteLast",
	"VoteKeyDilution": "VoteKeyDilution", "Nonparticipation": "Nonparticipation",
	"ApplicationID": "ApplicationID", "OnCompletion": "OnCompletion", "ApplicationArgs": "ApplicationArgs", "Accounts": "Accounts",
	"Assets": "ForeignAssets", "Applications": "ForeignApps", "ApprovalProgram": "ApprovalProgram", "ClearStateProgram": "ClearStateProgram",
	"GlobalNumUint": "GlobalStateSchema.NumUint", "GlobalNumByteSlice": "GlobalStateSchema.NumByteSlice", "LocalNumUint": "LocalStateSchema.NumUint",
	"LocalNumByteSlice": "LocalStateSchema.NumByteSlice", "ExtraProgramPages": "ExtraProgramPages", "RejectVersion": "RejectVersion",
}

var kinds = []types.TxType{types.PaymentTx, types.KeyRegistrationTx, types.AssetConfigTx, types.AssetTransferTx, types.AssetFreezeTx, types.ApplicationCallTx}

func fieldOf(tx *types.Transaction, name string) reflect.Value {
	v := reflect.ValueOf(tx).Elem()
	for _, part := range strings.Split(fieldPaths[name], ".") {
		v = v.FieldByName(part)
	}
	return v
}

// fill writes fields of a record into a transaction.
func (s *stage) fill(tx *types.Transaction, fields map[string]string) {
	s.t.Helper()
	for name, text := range fields {
		if name == "TypeEnum" {
			n, err := strconv.Atoi(text)
			s.must(err)
			tx.Type = kinds[n-1]
			continue
		}
		if fieldPaths[name] == "" {
			s.t.Fatal("no field ", name)
		}
		to := fieldOf(tx, name)
		parts := []string{text}
		list := to.Kind() == reflect.Slice && to.Type().Elem().Kind() != reflect.Uint8
		if list {
			parts = strings.Split(text, " ")
		}
		for _, part := range parts {
			v := to
			if list {
				v = reflect.New(to.Type().Elem()).Elem()
			}
			part = swap(strings.NewReplacer(s.words...).Replace(part), s.real)
			if part == "$approval" || part == "$clear" { // of the entry
				part = "0x" + hexOf(s.app.Files[part[1:]+".bin"])
			}
			switch v.Kind() {
			case reflect.Uint32, reflect.Uint64:
				n, err := strconv.ParseUint(part, 10, 64)
				s.must(err)
				v.SetUint(n)
			case reflect.Bool:
				v.SetBool(part == "1")
			case reflect.String:
				v.SetString(string(s.raw(part)))
			default:
				var data []byte
				if who, err := types.DecodeAddress(part); err == nil {
					data = who[:]
				} else {
					data = s.raw(part)
				}
				if v.Kind() == reflect.Slice {
					v.SetBytes(data)
				} else {
					reflect.Copy(v, reflect.ValueOf(data))
				}
			}
			if list {
				to.Set(reflect.Append(to, v))
			}
		}
	}
}

// told writes an inner transaction as a record has it: Name=value in the order
// of the names, without zero values and without the sender if that is itself.
func told(tx *types.Transaction, itself types.Address) string {
	all := []string{"TypeEnum=" + strconv.Itoa(slices.Index(kinds, tx.Type)+1), "Fee=" + strconv.FormatUint(uint64(tx.Fee), 10)}
	for name := range fieldPaths {
		v := fieldOf(tx, name)
		list := v.Kind() == reflect.Slice && v.Type().Elem().Kind() != reflect.Uint8
		if name == "Fee" || name == "FirstValid" || name == "LastValid" || v.IsZero() || name == "Sender" && tx.Sender == itself {
			continue
		}
		text := func(v reflect.Value) string {
			switch v.Kind() {
			case reflect.Uint32, reflect.Uint64:
				return strconv.FormatUint(v.Uint(), 10)
			case reflect.Bool:
				return "1"
			case reflect.String:
				return "0x" + hexOf([]byte(v.String()))
			}
			data := make([]byte, v.Len())
			reflect.Copy(reflect.ValueOf(data), v)
			if strings.HasSuffix(name, "Program") && data[0] > 10 {
				return "bytes" // the compiler made them and can make others
			}
			return "0x" + hexOf(data)
		}
		if !list {
			all = append(all, name+"="+text(v))
			continue
		}
		for i := range v.Len() {
			all = append(all, name+"="+text(v.Index(i)))
		}
	}
	slices.SortStableFunc(all, func(x, y string) int {
		x, _, _ = strings.Cut(x, "=")
		y, _, _ = strings.Cut(y, "=")
		return strings.Compare(x, y)
	})
	return strings.Join(all, " ")
}

// lean removes from the record of the interpreter what told leaves out. That has
// no fee where the AVM chooses it, so the one of the node goes too.
func lean(want, got string) (string, string) {
	short := func(s string, drop func(name, value string) bool) string {
		return strings.Join(slices.DeleteFunc(strings.Split(s, " "), func(f string) bool {
			name, value, _ := strings.Cut(f, "=")
			return drop(name, value)
		}), " ")
	}
	wants, gots := strings.Split(want, "; "), strings.Split(got, "; ")
	for i := range wants {
		wants[i] = short(wants[i], func(name, value string) bool {
			list := name == "ApplicationArgs" || name == "Accounts" || name == "Assets" || name == "Applications"
			return !list && name != "Fee" && strings.Trim(strings.TrimPrefix(value, "0x"), "0") == ""
		})
		if i < len(gots) && !strings.Contains(" "+wants[i], " Fee=") {
			gots[i] = short(gots[i], func(name, _ string) bool { return name == "Fee" })
		}
	}
	return strings.Join(wants, "; "), strings.Join(gots, "; ")
}

// lends tells whether an inner transaction is one of EnsureBudget, which creates
// an application and deletes it at once. How many it needs can change.
func lends(tx *types.Transaction) bool {
	return tx.Type == types.ApplicationCallTx && tx.ApplicationID == 0 && tx.OnCompletion == types.DeleteApplicationOC
}

// sentBy gives the groups that a call sent. They and all that they sent add
// what they created to the stage.
func (s *stage) sentBy(info models.PendingTransactionResponse, itself types.Address) []string {
	var sent []string
	var last types.Digest
	for _, inner := range info.InnerTxns {
		tx := &inner.Transaction.Txn
		s.created(inner)
		text := told(tx, itself)
		switch {
		case tx.Group != (types.Digest{}) && tx.Group == last:
			sent[len(sent)-1] += "; " + text
		case lends(tx) && len(sent) > 0 && sent[len(sent)-1] == text:
		default:
			sent = append(sent, text)
		}
		last = tx.Group
	}
	return sent
}

func (s *stage) created(info models.PendingTransactionResponse) {
	if info.AssetIndex != 0 {
		s.assets = append(s.assets, info.AssetIndex)
	}
	if info.ApplicationIndex != 0 && !lends(&info.Transaction.Txn) && !slices.Contains(s.apps, info.ApplicationIndex) {
		s.apps = append(s.apps, info.ApplicationIndex)
	}
	for _, inner := range info.InnerTxns {
		s.created(inner)
	}
}

// refsOf lists what a simulation says that a call uses without having told so.
func (s *stage) refsOf(r models.SimulateTransactionGroupResult, sender types.Address) (all []string) {
	add := func(form string, args ...any) {
		if text := swap(fmt.Sprintf(form, args...), s.made_up); !slices.Contains(all, text) {
			all = append(all, text)
		}
	}
	who := func(address string) string {
		a, err := types.DecodeAddress(address)
		s.must(err)
		if a == sender {
			return ""
		}
		add("account=0x%x", a[:])
		return fmt.Sprintf("0x%x", a[:])
	}
	used := []models.SimulateUnnamedResourcesAccessed{r.UnnamedResourcesAccessed}
	for _, tx := range r.TxnResults {
		used = append(used, tx.UnnamedResourcesAccessed)
	}
	for _, u := range used {
		for _, a := range u.Accounts {
			who(a)
		}
		for _, id := range u.Apps {
			add("app %d", id)
		}
		for _, id := range u.Assets {
			add("asset %d", id)
		}
		for _, h := range u.AssetHoldings {
			add("asset %d", h.Asset)
			add("holding %d of=%s", h.Asset, who(h.Account))
		}
		for _, l := range u.AppLocals {
			add("app %d", l.App)
			add("local %d of=%s", l.App, who(l.Account))
		}
		for _, b := range u.Boxes {
			add("box %d name=0x%x", b.App, b.Name)
		}
		for i := range u.ExtraBoxRefs {
			all = append(all, fmt.Sprintf("room %d", i+1))
		}
	}
	slices.Sort(all)
	return all
}

// refer gives a call the references of a record, which are its access list or the
// boxes next to its own lists.
func (s *stage) refer(p *transaction.AddMethodCallParams, refs []string) {
	for _, ref := range refs {
		kind, rest, _ := strings.Cut(swap(ref, s.real), " ")
		kind, account, _ := strings.Cut(kind, "=")
		number, extra, _ := strings.Cut(rest, " ")
		id, _ := strconv.ParseUint(number, 10, 64)
		_, extra, _ = strings.Cut(extra, "=")
		data, err := hex.DecodeString(strings.TrimPrefix(account+extra, "0x"))
		s.must(err)
		address := ""
		if len(data) == 32 {
			address = types.Address(data).String()
		}
		switch kind {
		case "account":
			p.ForeignAccounts = append(p.ForeignAccounts, address)
		case "app":
			p.ForeignApps = append(p.ForeignApps, id)
		case "asset":
			p.ForeignAssets = append(p.ForeignAssets, id)
		case "holding":
			p.Holdings = append(p.Holdings, types.AppHoldingRef{Asset: id, Address: address})
		case "local":
			p.Locals = append(p.Locals, types.AppLocalsRef{App: id, Address: address})
		case "box":
			p.BoxReferences = append(p.BoxReferences, types.AppBoxReference{AppID: id, Name: data})
		case "room":
			p.BoxReferences = append(p.BoxReferences, types.AppBoxReference{})
		default:
			s.t.Fatal("no reference: ", ref)
		}
	}
	if len(refs) == 0 && p.UseAccess { // a call without any would follow the rules of the older lists
		p.BoxReferences = []types.AppBoxReference{{}}
	}
}

// replay makes the calls of one entry and returns their number.
func replay(t *testing.T, node *tealtest.Node, source string, options compiler.Options) int {
	file := strings.TrimSuffix(source, ".go") + ".json"
	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var e promisedEntry
	if err := json.Unmarshal(text, &e); err != nil {
		t.Fatal(file, err)
	}
	mode, wrote := os.Getenv("TEALGO_PROMISE"), false
	options.Templates = e.Templates
	s := &stage{t: t, node: node, user: node.Account(t, 100_000_000), other: node.Account(t, 100_000_000)}
	c := tealtest.BuildWith(t, source, options)
	// It lends its budget to the calls.
	helper := must[*tealtest.App](t)(node.Create(tealtest.BuildWith(t, contracts+"context.go", compiler.Options{AVM: options.AVM}), s.user, ""))
	if values := maps.Clone(e.Later); values != nil {
		for name, value := range values {
			values[name] = map[string]string{"$other": s.other.Address.String()}[value]
			if values[name] == "" {
				values[name] = value
			}
		}
		u := must[*fill.Unfilled](t)(fill.Open(c.Files["manifest.json"], c.Files["program.unfilled"]))
		c.Files["program.bin"] = must[*fill.Filled](t)(u.Fill(values)).Program
	}
	s.app = &tealtest.App{Contract: c, Node: node}
	s.apps = []uint64{0}
	genesis, err := node.Algod.GetGenesis().Do(context.Background())
	s.must(err)
	s.fees = must[types.Address](t)(types.DecodeAddress(genesis.Fees))
	for _, peer := range e.Peers {
		one := must[*tealtest.App](t)(node.Create(tealtest.BuildWith(t, filepath.Join(filepath.Dir(source), peer), compiler.Options{AVM: options.AVM, Plain: options.Plain}), s.user, ""))
		node.Pay(t, one.Address(), 10_000_000)
		s.peers, s.apps = append(s.peers, one), append(s.apps, one.ID)
	}
	asset := uint64(0)
	if e.Node == "" {
		asset = node.Asset(t, s.user, 1)
	}
	boxes := map[string]bool{} // all that the entry ever has, for the references of each call
	for _, call := range e.Calls {
		if call.State != nil {
			for key := range call.State.Boxes {
				boxes[key] = true
			}
		}
	}
	for i, call := range e.Calls {
		what := fmt.Sprintf("AVM %d, plain %v, call %d %s", options.AVM, options.Plain, i+1, call.Method)
		if mode != "" && e.Node == "" && call.Outcome == "" { // the interpreter makes this record, from encoded arguments
			e.Calls[i], wrote = s.encoded(call, s.app), true
			continue
		}
		got := s.call(call, what, boxes, helper, asset, i == 0, e.Node != "", mode)
		if mode != "" && e.Node != "" && (call.Outcome == "" || mode == "again") {
			e.Calls[i], wrote = got, true
			continue
		}
		if call.Action == "ClearState" { // it leaves, whatever the program says
			got.Outcome = call.Outcome
		}
		if got.Said != call.Said {
			t.Errorf("%s: want the logged error %q, got %q", what, call.Said, got.Said)
		}
		if got.Outcome != call.Outcome {
			t.Errorf("%s: want %s, the node says %s", what, call.Outcome, got.Outcome)
			continue
		}
		real := func(all []string) (out []string) {
			for _, text := range all {
				out = append(out, swap(text, s.real))
			}
			return out
		}
		if call.Outcome != "approve" && call.Action != "ClearState" {
			continue
		}
		if logs, want := real(got.Logs), real(call.Logs); !slices.Equal(logs, want) {
			t.Errorf("%s: logs\n%v, want\n%v", what, logs, want)
		}
		sent, want := real(got.Sent), real(call.Sent)
		if len(sent) != len(want) {
			t.Errorf("%s: sent %d groups, want %d:\n%s", what, len(sent), len(want), strings.Join(sent, "\n"))
		} else {
			for i := range sent {
				want, got := want[i], sent[i]
				if e.Node == "" {
					want, got = lean(want, got)
				}
				if want != got {
					t.Errorf("%s: sent\n%s, want\n%s", what, got, want)
				}
			}
		}
		if call.State == nil || got.State == nil {
			if e.Node != "" && call.State != got.State {
				t.Errorf("%s: the state is %v, want %v", what, got.State, call.State)
			}
			continue
		}
		s.compare(what, *call.State, *got.State)
	}
	if wrote {
		var out bytes.Buffer
		enc := json.NewEncoder(&out)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", " ")
		s.must(enc.Encode(e))
		s.must(os.WriteFile(file, out.Bytes(), 0o644))
	}
	return len(e.Calls)
}

func (s *stage) compare(what string, want, got kept) {
	s.t.Helper()
	compare := func(kind string, want, got map[string]string) {
		s.t.Helper()
		if len(want) != len(got) {
			s.t.Errorf("%s: %s has %d values, want %d", what, kind, len(got), len(want))
		}
		for key, v := range want {
			has := map[string]string{}
			for k, v := range got {
				has[swap(k, s.real)] = swap(v, s.real)
			}
			if has[swap(key, s.real)] != swap(v, s.real) {
				s.t.Errorf("%s: %s %s is %q, want %q", what, kind, key, has[swap(key, s.real)], swap(v, s.real))
			}
		}
	}
	compare("global", want.Global, got.Global)
	compare("boxes", want.Boxes, got.Boxes)
	if len(want.Local) != len(got.Local) {
		s.t.Errorf("%s: %d accounts opted in, want %d", what, len(got.Local), len(want.Local))
	}
	for who := range want.Local {
		compare("local of "+who, want.Local[who], got.Local[who])
	}
}

// signs tells what a signature program says about its transaction.
func (s *stage) signs(call recorded) string {
	args := [][]byte{}
	for _, arg := range call.Args {
		args = append(args, s.raw(arg))
	}
	ls, err := crypto.MakeLogicSigAccountEscrowChecked(s.app.Files["program.bin"], args)
	s.must(err)
	itself, err := ls.Address()
	s.must(err)
	if s.node.Balance(s.t, itself) == 0 {
		s.node.Pay(s.t, itself, 10_000_000)
	}
	sp, err := s.node.Algod.SuggestedParams().Do(context.Background())
	s.must(err)
	form := func(fields map[string]string, sender types.Address) types.Transaction {
		tx := types.Transaction{Type: types.PaymentTx, Header: types.Header{Sender: sender, Fee: 1000, FirstValid: sp.FirstRoundValid, GenesisID: sp.GenesisID}}
		copy(tx.GenesisHash[:], sp.GenesisHash)
		s.fill(&tx, fields)
		if tx.Type != types.PaymentTx { // the record has the fields that the interpreter reads
			tx.PaymentTxnFields = types.PaymentTxnFields{}
		}
		if tx.LastValid == 0 {
			tx.LastValid = tx.FirstValid + 1000
		}
		return tx
	}
	var group transaction.AtomicTransactionComposer
	for _, fields := range call.Group {
		s.must(group.AddTransaction(transaction.TransactionWithSigner{Txn: form(fields, s.user.Address), Signer: transaction.BasicAccountTransactionSigner{Account: s.user}}))
	}
	s.must(group.AddTransaction(transaction.TransactionWithSigner{Txn: form(call.Fields, itself), Signer: transaction.LogicSigAccountTransactionSigner{LogicSigAccount: ls}}))
	r, err := group.Simulate(context.Background(), s.node.Algod, models.SimulateRequest{})
	said := ""
	if err != nil {
		said = err.Error()
	} else {
		said = r.SimulateResponse.TxnGroups[0].FailureMessage
	}
	if call.Outcome == "" && said != "" {
		s.t.Log(call.Fields, ": ", said[:min(len(said), 300)])
	}
	switch {
	case strings.Contains(said, "rejected by logic err="):
		return "fail"
	case strings.Contains(said, "rejected by logic"):
		return "refuse"
	case said != "":
		s.t.Fatal(said)
	}
	return "approve"
}

// methodOf is the signature of a method which a new entry names alone.
func methodOf(of *tealtest.App, name string) string {
	for _, m := range of.Methods {
		if m.Name == name {
			return m.GetSignature()
		}
	}
	return name
}

// arguments gives the selector and the encoded arguments of a method.
func (s *stage) arguments(call recorded) [][]byte {
	s.t.Helper()
	method, err := abi.MethodFromSignature(call.Method)
	s.must(err)
	all, kinds := [][]byte{method.GetSelector()}, []string{}
	for _, arg := range method.Args {
		if !arg.IsTransactionArg() {
			kinds = append(kinds, arg.Type)
		}
	}
	for i, arg := range call.Args {
		kind := "byte[]"
		if i < len(kinds) {
			kind = kinds[i]
		}
		all = append(all, s.argument(kind, arg))
	}
	return all
}

func (s *stage) encoded(call recorded, of *tealtest.App) recorded {
	s.know()
	if call.Method = methodOf(of, call.Method); call.Method != "" {
		for i, arg := range s.arguments(call)[1:] {
			call.Args[i] = swap("0x"+hexOf(arg), s.made_up)
		}
	}
	return call
}

// call makes one and returns what it did, with made-up names.
func (s *stage) call(call recorded, what string, boxes map[string]bool, helper *tealtest.App, asset uint64, first, all bool, mode string) recorded {
	t, ctx := s.t, context.Background()
	t.Helper()
	got := call
	got.Outcome, got.Said, got.Logs, got.Sent, got.State = "approve", "", nil, nil, nil
	if strings.HasPrefix(call.Action, "create") && !first && s.app.ID != 0 { // it fails, on an application of its own
		s.app = &tealtest.App{Contract: s.app.Contract, Node: s.node}
		s.apps[0] = 0
	}
	s.know()
	if call.Action == "sign" {
		got.Outcome = s.signs(call)
		return got
	}
	to := s.app
	if n, ok := strings.CutPrefix(call.App, "$app"); ok {
		i, err := strconv.Atoi(n)
		s.must(err)
		if i > 0 {
			to = s.peers[i-1]
		}
	}
	call.Method = methodOf(to, call.Method)
	got.Method = call.Method
	from, second := s.user, s.other
	if call.Fields["Sender"] != "" {
		from, second = s.other, s.user
	}
	before := kept{}
	if all && s.app.ID != 0 {
		before = s.state()
	}
	var group transaction.AtomicTransactionComposer
	for _, fields := range call.Group {
		var one transaction.TransactionWithSigner
		if all {
			one = s.node.Payment(t, s.user, s.user.Address, 0)
			s.fill(&one.Txn, fields)
			if one.Txn.Sender == s.other.Address {
				one.Signer = transaction.BasicAccountTransactionSigner{Account: s.other}
			}
			if one.Txn.Type != types.PaymentTx { // the example is one
				one.Txn.PaymentTxnFields = types.PaymentTxnFields{}
			}
		} else if fields["TypeEnum"] == "4" {
			one = s.node.Transfer(t, s.user, s.user.Address, asset, 0)
		} else {
			amount, err := strconv.ParseUint(fields["Amount"], 10, 64)
			s.must(err)
			one = s.node.Payment(t, s.user, types.Address(s.raw(fields["Receiver"])), amount)
		}
		s.must(group.AddTransaction(one))
	}
	var p transaction.AddMethodCallParams
	members := len(call.Group)
	build := func(refs []string) *transaction.AtomicTransactionComposer {
		full := group.Clone()
		if call.Action == "group" {
			return &full
		}
		var err error
		p, err = to.Params(from, "")
		s.must(err)
		if call.Method != "" {
			for _, arg := range s.arguments(call) {
				p.MethodArgs = append(p.MethodArgs, arg)
			}
		} else {
			for _, arg := range call.Args {
				p.MethodArgs = append(p.MethodArgs, s.raw(arg))
			}
		}
		p.OnComplete = map[string]types.OnCompletion{"OptIn": types.OptInOC, "CloseOut": types.CloseOutOC, "ClearState": types.ClearStateOC,
			"UpdateApplication": types.UpdateApplicationOC, "DeleteApplication": types.DeleteApplicationOC}[strings.TrimPrefix(call.Action, "create ")]
		if p.OnComplete == types.UpdateApplicationOC {
			p.ApprovalProgram, p.ClearProgram = to.Files["approval.bin"], to.Files["clear.bin"]
		}
		p.SuggestedParams.Fee *= 2
		if all {
			p.SuggestedParams.Fee *= 50
			if call.Fields["Accounts"]+call.Fields["Assets"]+call.Fields["Applications"] == "" {
				p.UseAccess = true
				s.refer(&p, refs)
			}
			var tx types.Transaction
			fields := map[string]string{}
			for name, v := range call.Fields {
				if name != "Sender" {
					fields[name] = v
				}
			}
			s.fill(&tx, fields)
			if fields["Fee"] != "" {
				p.SuggestedParams.Fee = tx.Fee
			}
			if fields["Note"] != "" {
				p.Note = tx.Note
			}
			p.Lease, p.RekeyTo = tx.Lease, tx.RekeyTo
			for _, a := range tx.Accounts {
				p.ForeignAccounts = append(p.ForeignAccounts, a.String())
			}
			for _, id := range tx.ForeignApps {
				p.ForeignApps = append(p.ForeignApps, uint64(id))
			}
			for _, id := range tx.ForeignAssets {
				p.ForeignAssets = append(p.ForeignAssets, uint64(id))
			}
			if !p.UseAccess {
				s.refer(&p, refs)
			}
		} else {
			p.ForeignAccounts = []string{second.Address.String()}
			for key := range boxes {
				p.BoxReferences = append(p.BoxReferences, types.AppBoxReference{Name: s.raw(key)})
			}
			for len(p.BoxReferences) < 7 { // each one adds to the bytes that the call can use
				p.BoxReferences = append(p.BoxReferences, types.AppBoxReference{})
			}
		}
		s.must(tealtest.Add(&full, p))
		if call.Action != "ClearState" { // that has a budget of its own
			for range min(14, 15-members) {
				idle, err := helper.Params(s.user, "")
				s.must(err)
				s.must(tealtest.Add(&full, idle))
			}
		}
		return &full
	}
	recording := all && mode != "" && (call.Outcome == "" || mode == "again")
	if recording {
		got.Refs = nil
		for range 3 { // the first round can find less than the call needs
			r, err := build(got.Refs).Simulate(ctx, s.node.Algod, models.SimulateRequest{AllowUnnamedResources: true})
			if err != nil {
				t.Fatal(what, " ", err)
			}
			if call.Action == "group" {
				break
			}
			more := s.refsOf(r.SimulateResponse.TxnGroups[0], from.Address)
			if !p.UseAccess { // the call has lists for the rest
				more = slices.DeleteFunc(more, func(ref string) bool { return !strings.HasPrefix(ref, "box") && !strings.HasPrefix(ref, "room") })
			}
			if len(more) == 0 {
				break
			}
			for _, ref := range more {
				if !slices.Contains(got.Refs, ref) {
					got.Refs = append(got.Refs, ref)
				}
			}
			slices.Sort(got.Refs)
		}
	}
	full := build(got.Refs)
	r, err := full.Simulate(ctx, s.node.Algod, models.SimulateRequest{})
	if err != nil {
		t.Fatal(what, " ", err)
	}
	if failure := r.SimulateResponse.TxnGroups[0].FailureMessage; failure != "" {
		switch {
		case strings.Contains(failure, "unavailable") || strings.Contains(failure, "invalid Box reference"):
			t.Errorf("%s: it needs another reference: %s", what, failure)
		case strings.Contains(failure, "logic eval error"):
			got.Outcome = "fail"
		case strings.Contains(failure, "rejected by ApprovalProgram"):
			got.Outcome = "refuse"
		default:
			t.Errorf("%s: the ledger refuses it: %s", what, failure)
			got.Outcome = "ledger"
		}
		if logs := r.SimulateResponse.TxnGroups[0].TxnResults[members].TxnResult.Logs; len(logs) > 0 && errorLog.Match(logs[len(logs)-1]) {
			got.Said = string(logs[len(logs)-1])
		}
		if recording {
			t.Log(what, call.Args, ": ", failure[:min(len(failure), 400)])
		} else if got.Outcome != call.Outcome {
			t.Log(what, ": ", failure)
		}
		return got
	}
	if call.Outcome != "approve" && call.Outcome != "" && call.Action != "ClearState" && !recording {
		return got
	}
	done, err := full.Execute(s.node.Algod, ctx, 4)
	if err != nil {
		t.Fatal(what, " ", err)
	}
	for i := range members {
		info, _, err := s.node.Algod.PendingTransactionInformation(done.TxIDs[i]).Do(ctx)
		s.must(err)
		s.created(models.PendingTransactionResponse(info))
	}
	if call.Action != "group" {
		info, _, err := s.node.Algod.PendingTransactionInformation(done.TxIDs[members]).Do(ctx)
		s.must(err)
		if to.ID == 0 {
			to.ID = info.ApplicationIndex
			s.apps[0] = to.ID
			s.node.Pay(t, to.Address(), 10_000_000)
		}
		got.Sent = s.sentBy(models.PendingTransactionResponse(info), to.Address())
		s.know()
		for _, log := range info.Logs {
			got.Logs = append(got.Logs, swap("0x"+hexOf(log), s.made_up))
		}
		for i := range got.Sent {
			got.Sent[i] = swap(got.Sent[i], s.made_up)
		}
	}
	s.know()
	if s.app.ID != 0 && (all || call.State != nil) {
		if now := s.state(); !all || !reflect.DeepEqual(now, before) {
			got.State = &now
		}
	}
	return got
}

// state reads what the application of the entry has, with made-up names.
func (s *stage) state() (now kept) {
	ctx := context.Background()
	named := func(all map[string]string) map[string]string {
		out := map[string]string{}
		for key, v := range all {
			out[swap(key, s.made_up)] = swap(v, s.made_up)
		}
		if len(out) == 0 {
			return nil
		}
		return out
	}
	of, err := s.node.Algod.GetApplicationByID(s.app.ID).Do(ctx)
	if err != nil { // it deleted itself
		return now
	}
	now.Global = named(pairs(s.t, of.Params.GlobalState))
	for _, who := range []crypto.Account{s.user, s.other} {
		local, err := s.node.Algod.AccountApplicationInformation(who.Address.String(), s.app.ID).Do(ctx)
		if err == nil && local.AppLocalState.Id != 0 {
			if now.Local == nil {
				now.Local = map[string]map[string]string{}
			}
			now.Local[swap("0x"+hexOf(who.Address[:]), s.made_up)] = named(pairs(s.t, local.AppLocalState.KeyValue))
		}
	}
	list, err := s.node.Algod.GetApplicationBoxes(s.app.ID).Do(ctx)
	s.must(err)
	found := map[string]string{}
	for _, b := range list.Boxes {
		box, err := s.node.Algod.GetApplicationBoxByName(s.app.ID, b.Name).Do(ctx)
		s.must(err)
		found["0x"+hexOf(b.Name)] = "0x" + hexOf(box.Value)
	}
	now.Boxes = named(found)
	return now
}

func pairs(t *testing.T, state []models.TealKeyValue) map[string]string {
	all := map[string]string{}
	for _, row := range state {
		key, err := base64.StdEncoding.DecodeString(row.Key)
		if err != nil {
			t.Fatal(err)
		}
		value, err := base64.StdEncoding.DecodeString(row.Value.Bytes)
		if err != nil {
			t.Fatal(err)
		}
		at := "0x" + hex.EncodeToString(key)
		if all[at] = "0x" + hex.EncodeToString(value); row.Value.Type == 2 {
			all[at] = strconv.FormatUint(row.Value.Uint, 10)
		}
	}
	return all
}
