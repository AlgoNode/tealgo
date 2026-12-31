//go:build goavm_m0

package logic

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math/big"
	"regexp"
	"strings"
	"testing"

	"github.com/algorand/go-algorand/agreement"
	"github.com/algorand/go-algorand/config"
	"github.com/algorand/go-algorand/crypto"
	"github.com/algorand/go-algorand/data/basics"
	tx "github.com/algorand/go-algorand/data/transactions"
	avm "github.com/algorand/go-algorand/data/transactions/logic"
	"github.com/algorand/go-algorand/ledger/simulation"
	"github.com/algorand/go-algorand/protocol"
)

// signed loads a signature program into the approval place of a build.
func signed(t *testing.T, name string) *compiled {
	t.Helper()
	c := &compiled{source: source(t, name)}
	c.pair.approval, c.rows = program(t, name, "program")
	var meta struct {
		Kind, Address string
		Bytes         struct{ Program int }
		Transactions  int
		Files         map[string]string
	}
	check(t, json.Unmarshal(buildFile(t, name, "manifest.json"), &meta))
	size := len(c.pair.approval)
	if meta.Kind != "signature" || meta.Bytes.Program != size || meta.Transactions != (size+999)/1000 || meta.Files["program.bin"] != sha(c.pair.approval) {
		t.Fatalf("%s: manifest %+v", name, meta)
	}
	if meta.Address != account(c).String() || avm.ProgramHashIsEdwards25519Point(c.pair.approval) {
		t.Fatalf("%s: address %s", name, meta.Address)
	}
	learn(t, name, "program", c.pair.approval, c.rows)
	return c
}

func account(c *compiled) basics.Address { return basics.Address(avm.HashProgram(c.pair.approval)) }

// signer opens a ledger where the contract account of a build holds money.
func signer(t *testing.T, name string, use func(w *world, c *compiled)) {
	holder(t, name, signed(t, name), use)
}

func holder(t *testing.T, name string, c *compiled, use func(w *world, c *compiled)) {
	w := open(t, "TealGo", c.pair)
	defer w.l.Close()
	fund := w.pay(1, 5_000_000)
	fund.Receiver = account(c)
	w.must("fund", fund)
	first := len(w.records)
	use(w, c)
	save(t, "M1-"+name, w.records)
	peak, groups := 0, 0
	for _, r := range w.records[first:] {
		if strings.HasPrefix(r.Name, "spend") {
			peak, groups = max(peak, r.Cost), groups+1
		}
	}
	t.Logf("%s: %d groups, %d bytes, peak cost %d", name, groups, len(c.pair.approval), peak)
}

// attempt is one transaction. Without a delegate the contract account signs
// for itself. Plain transactions have no program.
type attempt struct {
	txn      tx.Transaction
	args     [][]byte
	plain    bool
	delegate bool                          // sender 1 has signed the program
	late     func(tx.Transaction) [][]byte // arguments that depend on the finished transaction
}

// spend runs a group and returns its result. A refusal must come from the
// named source operation or contain the text after a colon.
func (w *world) spend(c *compiled, site string, group ...attempt) simulation.TxnGroupResult {
	w.t.Helper()
	var ids tx.TxGroup
	for i := range group {
		a := &group[i].txn
		a.GenesisHash, a.FirstValid = gh, w.l.Latest()+1
		a.LastValid = a.FirstValid + 100
		if !group[i].plain && a.Sender.IsZero() {
			a.Sender = account(c)
		}
		ids.TxGroupHashes = append(ids.TxGroupHashes, crypto.Digest(a.ID()))
	}
	var stxns []tx.SignedTxn
	for _, a := range group {
		if len(group) > 1 {
			a.txn.Group = crypto.HashObj(ids)
		}
		if a.plain {
			stxns = append(stxns, a.txn.Sign(w.keys[1]))
			continue
		}
		if a.late != nil {
			a.args = a.late(a.txn)
		}
		s := tx.SignedTxn{Txn: a.txn, Lsig: tx.LogicSig{Logic: c.pair.approval, Args: a.args}}
		if a.delegate {
			s.Lsig.Sig = w.keys[1].Sign(avm.Program(c.pair.approval))
		}
		stxns = append(stxns, s)
	}
	res, e := w.simulate(stxns)
	failure := ""
	if e != nil {
		failure = e.Error()
	} else {
		failure = res.TxnGroups[0].FailureMessage
	}
	units := 0
	if e == nil {
		for _, r := range res.TxnGroups[0].Txns {
			units += r.LogicSigBudgetConsumed
		}
	}
	w.records = append(w.records, record{Name: "spend." + site, Cost: units, Failure: failure})
	text, literal := strings.CutPrefix(site, ":")
	switch {
	case (failure == "") != (site == ""):
		w.t.Fatalf("want %q: %s", site, failure)
	case site == "":
		check(w.t, w.l.AddValidatedBlock(*res.Block, agreement.Certificate{}))
		return res.TxnGroups[0]
	case literal:
		contains(w.t, failure, text)
	default:
		pc := regexp.MustCompile(`pc=(\d+)`).FindStringSubmatch(failure)
		if pc == nil {
			w.t.Fatalf("no program counter: %s", failure)
		}
		if at := c.site(w.t, pc[1]); at != site {
			w.t.Fatalf("failed at %q, want %q: %s", at, site, failure)
		}
	}
	return simulation.TxnGroupResult{}
}

const rejects = ":rejected by logic"

func (w *world) balance(a basics.Address) uint64 { return w.account(a).MicroAlgos.Raw }

// The contract account pays one receiver for the secret and closes to the
// owner after the deadline.
func TestM1Escrow(t *testing.T) {
	signer(t, "escrow", func(w *world, c *compiled) {
		secret := [][]byte{[]byte("open sesame")}
		var receiver, owner basics.Address
		copy(receiver[:], "receiver of the escrowed payment")
		copy(owner[:], "owner that may close the account")
		pay := func(amount uint64, change func(a *tx.Transaction)) attempt {
			a := w.pay(1, amount)
			a.Sender, a.Receiver = basics.Address{}, receiver
			if change != nil {
				change(&a)
			}
			return attempt{txn: a, args: secret}
		}
		entry := "func Approve(secret bytes) bool"
		w.spend(c, "", pay(500_000, nil))
		if w.balance(receiver) != 500_000 || w.balance(account(c)) != 4_499_000 {
			t.Fatal("wrong balances")
		}
		for _, tc := range []struct {
			site   string
			amount uint64
			change func(a *tx.Transaction)
		}{
			{rejects, 500_001, nil},
			{rejects, 200_000, func(a *tx.Transaction) { a.Receiver = w.addrs[2] }},
			{rejects, 200_000, func(a *tx.Transaction) { a.CloseRemainderTo = w.addrs[2] }},
			{"rekey", 200_000, func(a *tx.Transaction) { a.RekeyTo = w.addrs[2] }},
			{"fee", 200_000, func(a *tx.Transaction) { a.Fee.Raw = 1001 }},
			{entry, 0, func(a *tx.Transaction) {
				a.Type, a.PaymentTxnFields = protocol.ApplicationCallTx, tx.PaymentTxnFields{}
				a.ApplicationID = 1
			}},
		} {
			w.spend(c, tc.site, pay(tc.amount, tc.change))
		}
		with := func(args ...string) attempt {
			a := pay(200_000, nil)
			a.args = nil
			for _, x := range args {
				a.args = append(a.args, []byte(x))
			}
			return a
		}
		w.spend(c, "secret", with("open sesamo"))
		w.spend(c, "secret", with(""))
		w.spend(c, entry, with())
		if version > 13 { // consensus v43 takes them, see TestM1ArgumentKinds
			w.spend(c, ":arg[1] of 2 was not accessed", with("open sesame", "x"))
			w.spend(c, ":arg[1] of 2 was not accessed", with("open sesame", ""))
		}
		// Nobody else has signed the program.
		stolen := pay(200_000, func(a *tx.Transaction) { a.Sender = w.addrs[2] })
		w.spend(c, ":not a Logic-only account", stolen)
		// The owner closes the account once the deadline has passed.
		closing := func(to basics.Address) attempt {
			return pay(0, func(a *tx.Transaction) { a.Receiver, a.CloseRemainderTo = basics.Address{}, to })
		}
		w.spend(c, "secret", func() attempt { a := closing(owner); a.args = [][]byte{nil}; return a }())
		for w.l.Latest() < 5 {
			wait := w.pay(1, 1)
			wait.Receiver = w.addrs[2]
			w.must("wait", wait)
		}
		w.spend(c, rejects, pay(200_000, nil))
		w.spend(c, rejects, closing(w.addrs[2]))
		before := w.balance(account(c))
		a := closing(owner)
		a.args = [][]byte{nil}
		w.spend(c, "", a)
		if w.balance(owner) < before-1000 || w.balance(account(c)) != 0 { // rewards may add a little
			t.Fatal("wrong balances after closing", before, w.balance(owner), w.balance(account(c)))
		}
	})
}

// A delegated signature sells coins of account 1 to the payer of the member
// before each transfer.
func TestM1Swap(t *testing.T) {
	signer(t, "swap", func(w *world, c *compiled) {
		mint := w.mint(1, "coin")
		mint.AssetParams.DefaultFrozen = false
		w.id = 0
		coin := basics.AssetIndex(w.must("mint", mint).Txns[0].Txn.ApplyData.ConfigAsset)
		w.must("receive", w.move(2, 2, coin, 0))
		var seller basics.Address
		copy(seller[:], "account that receives the money!")
		paid := func(amount uint64) attempt {
			a := w.pay(1, amount)
			a.Receiver = seller
			return attempt{txn: a, plain: true}
		}
		sell := func(lot uint64, change func(a *tx.Transaction)) attempt {
			a := w.move(1, 2, coin, lot)
			if change != nil {
				change(&a)
			}
			return attempt{txn: a, args: [][]byte{word(lot)}, delegate: true}
		}
		w.spend(c, "", paid(150_000), sell(50_000, func(a *tx.Transaction) { a.Lease[0] = 1 }))
		if got := w.account(w.addrs[2]).Assets[coin].Amount; got != 50_000 || w.balance(seller) != 150_000 {
			t.Fatal("wrong balances", got)
		}
		leased := func(a *tx.Transaction) { a.Lease[1] = 1 }
		// Two lots in one group need two payments.
		first, second := func(a *tx.Transaction) { a.Lease[2] = 1 }, func(a *tx.Transaction) { a.Lease[3] = 1 }
		again := paid(300_000)
		again.txn.Note = []byte("again")
		w.spend(c, "", paid(300_000), sell(100_000, first), again, sell(100_000, second))
		w.spend(c, "payment", paid(300_000), sell(100_000, first), sell(100_000, second))
		w.spend(c, "price", paid(299_999), sell(100_000, leased))
		w.spend(c, "txn.GroupIndex - 1", sell(100_000, leased), paid(300_000))
		w.spend(c, "delivery", paid(300_000), sell(100_000, func(a *tx.Transaction) { a.RekeyTo = w.addrs[2] }))
		w.spend(c, "delivery", paid(300_000), sell(100_000, func(a *tx.Transaction) { a.AssetCloseTo = w.addrs[2] }))
		w.spend(c, "delivery", paid(300_000), sell(100_000, func(a *tx.Transaction) { a.AssetAmount++ }))
		w.spend(c, rejects, paid(300_000), sell(100_000, func(a *tx.Transaction) { a.Fee.Raw = 1001 }))
		w.spend(c, rejects, paid(300_000), sell(100_000, nil))
		w.spend(c, "", paid(297), sell(99, nil))
		plain := sell(100_000, leased)
		plain.delegate = false
		w.spend(c, ":not a Logic-only account", paid(300_000), plain)
		short := sell(100_000, leased)
		short.args[0] = short.args[0][1:]
		w.spend(c, "func Approve(lot uint64) bool", paid(300_000), short)
	})
}

// Every accepted encoding gives back its value and every other one traps.
func TestM1ArgumentKinds(t *testing.T) {
	signer(t, "argkinds", func(w *world, c *compiled) {
		who := bytes.Repeat([]byte{7}, 32)
		good := func() [][]byte {
			return [][]byte{word(258), {0x80}, bytes.Clone(who), []byte("caf\xc3\xa9"), encode(t, "uint16[]", []uint16{1, 2, 300}),
				encode(t, "(uint16,string,bool)", []any{uint16(513), "hi", true}), []byte("raw\x00"), []byte("ignored")}
		}
		note := slicesOf(word(258), word(3), who, []byte("caf\xc3\xa9"), word(303), []byte("hi"), []byte{2, 1}, []byte("raw\x00"))
		try := func(site string, args [][]byte, note []byte) {
			t.Helper()
			a := w.pay(1, 0)
			a.Sender, a.Note = basics.Address{}, note
			w.spend(c, site, attempt{txn: a, args: args})
		}
		try("", good(), note)
		try(rejects, good(), append(bytes.Clone(note), 0))
		for i := range good() {
			// Changed bytes change the value unless the source ignores it.
			args := good()
			args[i] = append(args[i], 1)
			site := "func Approve(n uint64, on bool, who address, text string, list []uint16, o order, data, spare bytes) bool"
			if i == 3 || i == 6 {
				site = rejects
			} else if i == 7 {
				site = ""
			}
			try(site, args, note)
		}
		entry := "func Approve(n uint64, on bool, who address, text string, list []uint16, o order, data, spare bytes) bool"
		for _, tc := range []struct {
			at   int
			data string
		}{{0, ""}, {1, "\x01"}, {1, "\xc0"}, {2, "short"}, {4, "\x00\x01\x00"}, {4, ""}, {5, "\x02\x01\x00\x06\x80\x00\x02hi"}, {5, "\x02\x01\x00\x05\x81\x00\x02hi"}} {
			args := good()
			args[tc.at] = []byte(tc.data)
			try(entry, args, note)
		}
		// An unused argument may be empty but must exist, and nothing may follow.
		args := good()
		args[7] = nil
		try("", args, note)
		try(entry, args[:7], note)
		if version > 13 {
			try(":arg[8] of 9 was not accessed", append(args, []byte{1}), note)
		} else { // consensus v43 does not look at arguments that nothing reads
			try("", append(args, []byte{1}), note)
			w.records = w.records[:len(w.records)-1]
		}
	})
}

func slicesOf(parts ...[]byte) []byte { return bytes.Join(parts, nil) }

// Each transaction of the group adds 20,000 units to one pool.
func TestM1SignatureBudget(t *testing.T) {
	signer(t, "work", func(w *world, c *compiled) {
		next := 0
		do := func(rounds byte) attempt {
			a := w.pay(1, 0)
			next++
			a.Sender, a.Note = basics.Address{}, []byte{byte(next)}
			return attempt{txn: a, args: [][]byte{{rounds}}}
		}
		low := w.spend(c, "", do(10)).Txns[0].LogicSigBudgetConsumed
		each := (w.spend(c, "", do(20)).Txns[0].LogicSigBudgetConsumed - low) / 10
		most := byte((int(config.Consensus[w.proto].LogicSigMaxCost)-low)/each + 10)
		w.spend(c, "", do(most))
		w.spend(c, ":budget exceeded", do(most+2))
		w.spend(c, "", do(most+2), do(1))
		w.spend(c, ":budget exceeded", do(most+2), do(most+2))
	})
}

// The key and the signature were made with openssl for this test. The private
// key no longer exists.
//
// The same calls run with a control that is written by hand. Behind both stands
// an application that trusts only the account of the signature.
func TestM1Timestamp(t *testing.T) {
	data := []byte("synthetic signed attributes for the TealGo signature test")
	sig := unhex("3c483467927c6669756ec0dd60ef1ae47bb051261a0d6e6b4fd1543ce4eb1c8172a38e86e7a68306877be3de3cc2a179c058265468f86e53bf5d0ab02b1e9e722a385b33d9c084dc866c086aa62d41e1b738664a6381b587218c4a3ba59cec4839140ec9ddb5817609ed4d5bec4f3b833ff4658069d03ae03c8eeb590c19693e25bfc011de6d8bb6f6cff40f38cd7421dab3b6d088824ff1c267a6eb9a1121a0843f2a060ea6e4740316eb78dd478881c2ff4f1cb5979f8bc17ebda5b602ed2a68d46a5649145929fb51554691e3b1964e3b0e0aa32929bb60fd8a5fbfe216dcae76cf7f0c2dd187bbdc01b06a09eb2eaf9cb419c0981c6afebe5208d5a003b547486d8cd57039a2667ef626711b63ca243eed28609f8a1f85fee93cac007497d15eda1a5395b8bbb72306276b1854e5027814539e14362ef0af6c6a677469728e4c25fedbb4fee8bcd2d7d21825cc3f4e8ea06a69d7fee0ed29211cdd6d188b0330703b3d739ec0a127e45969afc7a068714c62c37c4810b2ca10344f2e80e853f06b4afe42a1c86d6213ab39c47b5e0dd99172d4341eebc2ff89d0e89ada80695aba03d917860b31f062d14731b4be8d4dda7e5afa0c39d347f7ca771336346d75778f8938ab4890a5006bfa7191977080212db68a2c6202cb14f5d195af22b96a1b4d1b9eed1e841961d4918a80e18e44d046104500f75625a2999e7f19e9")
	port, app := signed(t, "timestamp"), built(t, "stamps")
	use := func(w *world, c *compiled) {
		mine, own := account(port), account(c)
		if bytes.Count(app.pair.approval, mine[:]) != 1 {
			t.Fatal("the application does not name the signature")
		}
		w.id = 0
		stamps := w.app(0, "")
		stamps.ApprovalProgram, stamps.ClearStateProgram = bytes.Replace(app.pair.approval, mine[:], own[:], 1), app.clear
		stamps.GlobalStateSchema = basics.StateSchema{NumUint: 1, NumByteSlice: 1}
		w.must("target", stamps)
		if !strings.Contains(port.source, fmt.Sprintf("== %d &&", w.id)) {
			t.Fatalf("the fixture must name application %d", w.id)
		}
		timestamps(t, w, c, data, sig)
		trusted(t, w, c, app, data, sig)
	}
	holder(t, "timestamp", port, use)
	holder(t, "timestamp-control", handwritten(t, "m1/testdata/timestamp.teal"), use)
}

// handwritten assembles a listing. The comment of an instruction is its place.
func handwritten(t *testing.T, name string) *compiled {
	t.Helper()
	text := string(read(t, "GOAVM_ROOT", name, ""))
	ops, err := avm.AssembleString(text)
	if err != nil {
		t.Fatal(err, ops.Errors)
	}
	c := &compiled{source: text, rows: map[int]mapRow{}}
	c.pair.approval = ops.Program
	lines := strings.Split(text, "\n")
	for pc, at := range ops.OffsetToSource {
		_, comment, _ := strings.Cut(lines[at.Line], " // ")
		c.rows[pc] = mapRow{Message: comment}
	}
	return c
}

// trusted calls the application with and without the signature's account.
func trusted(t *testing.T, w *world, c, app *compiled, data, sig []byte) {
	call := func(sender basics.Address, args ...[]byte) tx.Transaction {
		a := w.app(1, "")
		a.Sender, a.ApplicationArgs = sender, args
		return a
	}
	kept := func(n uint64, data []byte) {
		t.Helper()
		digest := sha256.Sum256(data)
		w.holds(map[string]basics.TealValue{"count": u(n), "last": s(string(digest[:]))})
	}
	refused := func(site string, group ...attempt) {
		t.Helper()
		in := fmt.Sprintf("app=%d, pc=", w.id)
		w.spend(c, ":"+in, group...)
		_, pc, _ := strings.Cut(w.records[len(w.records)-1].Failure, in)
		pc, _, _ = strings.Cut(pc, ",")
		if at := app.site(t, pc); at != site {
			t.Fatalf("failed at %q, want %q", at, site)
		}
	}
	kept(1, data) // by the one valid call before
	good := attempt{txn: call(basics.Address{}, data), args: [][]byte{sig}}
	direct := attempt{txn: call(w.addrs[1], data), plain: true}
	refused("not from the notary", direct)
	refused("not from the notary", good, direct)
	// The program approves for an account that has signed it, and the data is
	// valid, but the sender is not the trusted one.
	refused("not from the notary", attempt{txn: call(w.addrs[1], data), args: [][]byte{sig}, delegate: true})
	refused("only the signed data", attempt{txn: call(basics.Address{}, data, []byte("more")), args: [][]byte{sig}})
	kept(1, data)
	w.spend(c, "", good, attempt{txn: w.pay(1, 0), plain: true})
	kept(2, data)
}

// timestamps tries a valid signature and alterations of everything it covers.
func timestamps(t *testing.T, w *world, c *compiled, data, sig []byte) {
	call := func(data, sig []byte, change func(a *tx.Transaction)) attempt {
		a := w.app(1, "")
		a.Sender, a.ApplicationArgs = basics.Address{}, [][]byte{data}
		if change != nil {
			change(&a)
		}
		return attempt{txn: a, args: [][]byte{sig}}
	}
	flip := func(b []byte, at int) []byte { b = bytes.Clone(b); b[at] ^= 1; return b }
	r := w.spend(c, "", call(data, sig, nil))
	t.Logf("timestamp: %d bytes, %d units, %d microalgos", len(c.pair.approval), r.Txns[0].LogicSigBudgetConsumed, r.GroupFeesPaid.Raw)
	w.spend(c, rejects, call(flip(data, 20), sig, nil))
	w.spend(c, rejects, call(nil, sig, nil))
	// The same residue above the modulus is another number.
	modulus := c.pair.approval[bytes.Index(c.pair.approval, []byte{0xac, 0xc3, 0x8c, 0x4c}):][:512]
	twin := new(big.Int).Add(new(big.Int).SetBytes(sig), new(big.Int).SetBytes(modulus))
	w.spend(c, rejects, call(data, twin.FillBytes(make([]byte, 512)), nil))
	w.spend(c, rejects, call(data, modulus, nil))
	w.spend(c, rejects, call(data, make([]byte, 512), nil))
	for _, at := range []int{0, 255, 511} {
		w.spend(c, rejects, call(data, flip(sig, at), nil))
	}
	for _, wrong := range [][]byte{nil, sig[1:], append([]byte{0}, sig...)} {
		w.spend(c, "VerifyRSA4096(sha512, txn.ApplicationArgs[0], sig, key)", call(data, wrong, nil))
	}
	payment := w.pay(1, 0)
	payment.Sender = basics.Address{}
	w.spend(c, "func Approve(sig bytes) bool", attempt{txn: payment, args: [][]byte{sig}})
	w.spend(c, "call", call(data, sig, func(a *tx.Transaction) { a.ApplicationID++ }))
	w.spend(c, "call", call(data, sig, func(a *tx.Transaction) { a.OnCompletion = tx.OptInOC }))
	w.spend(c, "cost", call(data, sig, func(a *tx.Transaction) { a.RekeyTo = w.addrs[1] }))
	w.spend(c, "cost", call(data, sig, func(a *tx.Transaction) { a.Fee.Raw++ }))
}

// The node must agree with the table on what a signature can run.
func TestM1SignatureMode(t *testing.T) {
	for _, line := range strings.Split(strings.TrimSpace(string(read(t, "GOAVM_ROOT", fmt.Sprintf("compiler/avm/v%d.tsv", version), ""))), "\n") {
		f := strings.Split(line, "\t")
		if f[0] != "op" {
			continue
		}
		if got := fmt.Sprint(int(avm.OpsByName[version][f[1]].Modes)); got != f[3] {
			t.Errorf("%s: the node has mode %s, the table %s", f[1], got, f[3])
		}
	}
}
