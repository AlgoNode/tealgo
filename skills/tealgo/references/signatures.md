# Signature programs

A signature program (LogicSig) approves transactions of an account. It has no state and no inner transactions, and it runs before the transaction, not in an application. There are two uses:

- **Contract account.** The program has an address of its own. Whoever knows the program can send what it approves. No key can.
- **Signed by an account.** The holder signs the program once. From then on everybody who has it can send from that account what it approves.

Take an application if you need state, a time limit that somebody can change, or a way to stop it. A signature program cannot be changed or withdrawn while the account has money.

```go
// Package allowance is an account from which one receiver takes a fixed amount in
// each period of 1,000 rounds, without the owner.
//
//tealgo:lsig
package allowance

import "tealgo/lsig"

const (
	receiver = Address("Y76M3MSY6DKBRHBL7C3NNDXGS5IIMQVQVUAB6MP4XEMMGVF2QWNPL226CA")
	amount   = 1_000_000
	period   = 1_000
)

//tealgo:sign pay
func Approve() bool {
	lsig.NoRekey()
	lsig.NoClose()
	lsig.MaxFee(10_000)
	// With <= anybody could use up the period with a payment of 0.
	Assert(txn.Receiver == receiver && txn.Amount == amount, "payment")
	// The network accepts a lease once between the first and the last round.
	Assert(txn.FirstValid%period == 0 && txn.LastValid == txn.FirstValid+period, "period")
	return txn.Lease == Hash(sha256, "allowance")
}
```

- The file has the directive `//tealgo:lsig` and one function with `//tealgo:sign` and the kind of transaction: `pay`, `axfer`, `appl`, `keyreg`, `acfg`, `afrz` or `any`. It returns bool.
- `txn.Receiver`, `txn.Amount` and so on are fields of the signed transaction, without parentheses. `Group(i)` reads another one of the group.
- **Test each field that can cost the account:** `RekeyTo`, `Fee`, `CloseRemainderTo` for payments and `AssetCloseTo` for transfers. The build fails if a path does not. If a program reads other members of the group, it must also depend on `txn.GroupIndex`. An exception is written into the directive: `//tealgo:sign appl allow=fee`.
- Do not limit the fee to exactly 1,000. Long signatures and programs cost more.
- **Parameters** of the function are arguments of the signature. Nobody signs them: whoever sees the transaction can replace them. The build fails if a risky field is tested against a parameter or another field only, as in `txn.RekeyTo == next` or `txn.RekeyTo == txn.Receiver`. Compare with a constant.
- **A secret or limits behind a hash:** pass one argument and slice it, `Hash(sha256, terms) == LOCK && txn.Fee <= Btoi(terms[0:8])`. A hash of joined parameters, `Hash(sha256, a+b) == LOCK`, checks none of them. Fix the receiver too.
- **A signature of a holder:** `VerifyEd25519(txn.TxID, sig, KEY)` checks every field. A signature over anything else, such as a message, a field or a hash of the ID, checks none. The key is a constant, a template, or a parameter whose hash is one. Choose a key from a list with `switch i { case 0, 1: … }` before `keys[i]`.
- **If the program is safe for another reason**, write `allow=` with the risk and say why in a comment. [What counts](../../../docs/TealGo.md#decisions-about-the-account).
- **An approval can be used again** until the account is empty. Limit it with a lease as above, with `LastValid`, or pay out all with one close to the receiver. Otherwise anybody can burn the money with fees. `tealgo vet` has the hint `open-repeat` for that.
- **An account that signs the program has the same address on every network.** Test `global.GenesisHash` against a template, as [subscription.go](../../../examples/testdata/subscription.go) does. Otherwise a signature for a trial on TestNet also counts on MainNet.
- A key, signature or proof has the length that its check needs. A constant of another length, such as 31 bytes for `VerifyEd25519`, is E_TYPE.
- State, logs, balances and the time are not available.
- The program and its arguments have 1,000 bytes and 20,000 units for each transaction of the group.

## Checks from the library

Use these packages and do not write the checks or the numbers of the kinds yourself:

| Package | Use |
|---|---|
| `tealgo/lsig` | `NoRekey()`, `MaxFee(n)`, `NoClose()`, `NoAssetClose()`, `CloseOnlyTo(to)`, `AssetCloseOnlyTo(to)` and `SponsoredNoRekey()`, for an account whose fees another member of the group pays |
| `tealgo/tx` | `tx.KindPayment`, `tx.KindAssetTransfer`, `tx.ActionNoOp` and so on, for `txn.TypeEnum` and `txn.OnCompletion` |
| `tealgo/guard` | `guard.Payment(txn, txn.Sender, to, amount)` checks a whole payment with an exact amount. Add a limit of the fee |

- `lsig` does not check the kind, receiver, amount, asset or a clawback, `txn.AssetSender`. Do that in the program.
- With `//tealgo:sign any` call `NoClose` and also `NoAssetClose`.
- After `SponsoredNoRekey` two members of a group can still rely on the same other member, and the compiler does not say so. Read it at a fixed distance, `Group(txn.GroupIndex - 1)`, or let it name what it pays for.
- An asset or a limit is a number that the build sets: `const usdc = Template[uint64]("USDC")`. An address too: `const receiver = Template[address]("RECEIVER")`.
- MainNet today accepts a signature with more arguments than the program has. Do not rely on the node to refuse them.

Copy from [depositaddress.go](../../../examples/testdata/depositaddress.go), an address for each customer that can only pay one receiver, or [subscription.go](../../../examples/testdata/subscription.go), a payment that repeats. Their [test](../../../tealtest/signatures_test.go) shows how to try each attack.

## One account for each customer

Do not search and replace bytes in a finished program. Mark what differs with `Later`, build once, and fill the values in with the package `fill`, which needs no compiler:

```go
var customer = Later[uint64]("CUSTOMER")
```

```go
	p, err := fill.Open(files["manifest.json"], files["program.unfilled"])
	if err != nil {
		t.Fatal(err)
	}
	one, err := p.Fill(map[string]string{"CUSTOMER": "4711"})
	if err != nil {
		t.Fatal(err)
	}
	// one.Program signs for the account one.Address.
```

- Give it the type of the value: `Later[address]("BUYER")`, `Later[[32]byte]("LOCK")`. It is no constant, and only signature programs can have it. An application takes the value at its creation and stores it.
- What is the same for all accounts is a `const` with `Template`.
- Keep `program.unfilled` and `manifest.json` of the build. Another build can give other addresses. [All rules, and how to fill in values in another language](../../../docs/TealGo.md#values-after-the-build).

## Build and use

`tealgo build -avm 13 -o out testdata/allowance.go` writes `program.bin`, its listing and `manifest.json`. `address` in the manifest is the contract account. Under AVM 14 the entry `salted` is a second one, use `address`.

This is a test. It builds the program, puts money into the contract account and takes some out:

```go
	program := tealtest.Build(t, "testdata/allowance.go", nil).Files["program.bin"]
	ls, err := crypto.MakeLogicSigAccountEscrowChecked(program, nil) // nil: no arguments
	if err != nil {
		t.Fatal(err)
	}
	account, err := ls.Address()
	if err != nil {
		t.Fatal(err)
	}
	node.Pay(t, account, 5_000_000)

	take := func(amount uint64, first types.Round) error {
		tx, err := transaction.MakePaymentTxn(account.String(), receiver, amount, nil, "", params(t, node))
		if err != nil {
			t.Fatal(err)
		}
		tx.FirstValid, tx.LastValid = first, first+1000
		tx.Lease = sha256.Sum256([]byte("allowance"))
		_, signed, err := crypto.SignLogicSigAccountTransaction(ls, tx)
		if err != nil {
			t.Fatal(err)
		}
		_, err = node.Algod.SendRawTransaction(signed).Do(t.Context())
		return err
	}
	for _, other := range []uint64{0, 1_000_001} {
		if err := take(other, 0); err == nil {
			t.Error("another amount:", other)
		}
	}
	if err := take(1_000_000, 0); err != nil {
		t.Fatal(err)
	}
	if err := take(1_000_000, 0); err == nil {
		t.Error("twice in one period")
	}
```

Here `receiver` is the address as text, and `params` returns the result of `node.Algod.SuggestedParams()`. The [specification](../../../docs/TealGo.md#signature-programs) has all rules and what the check of the fields cannot see.
