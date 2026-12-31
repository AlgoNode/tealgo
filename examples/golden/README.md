# TealGo 0.9 golden examples

Choose one of 18 contracts to edit in the [playground](#interactive-playground).
Each example pairs a working call with a case the contract must reject.
You can also [build and test locally](#first-run).

Start with [Counter](testdata/beginner/counter.go). The caller supplies
the value it expects. Two people can read 41, but only the first call that
expects 41 can advance it to 42. The [Go walkthrough](../../tealtest/golden/walkthrough_test.go)
builds the contract, creates an account, simulates a call, submits it, and
reads the result back from the ledger.

The 18 golden contracts have no CryptoLab dependency. The compatibility checks below cover this collection only.

These 18 examples use TealGo 0.9 syntax. Each contract starts with
`//tealgo:app` and declares its entry points with capital letters.
In [Counter](testdata/beginner/counter.go), the source method `Increment`
keeps the ABI name `increment`. The [factory](testdata/advanced/factory.go)
calls `Increment` through a typed interface. The Go client still requests
`increment` by its ABI name. Read fields directly, as in `txn.Sender`,
`app.Creator` and `global.Round` in [Governance](testdata/advanced/governance.go).

All examples are original, MIT-licensed teaching contracts. They have no
independent audit. Run them with disposable accounts on the private ledger.

## Interactive playground

From the repository root, build a single HTML file with the compiler and
all the examples inside it.

```sh
go run ./docs/playground
```

Open `out/golden-playground.html` in a current browser with JavaScript and
WebAssembly enabled. The page works offline, including from a local file.
No server, account or node is needed. Rerun the command to refresh the file
after updating this checkout.

1. In **Counter**, find `Increment` and change `count++` to `count += expected`.
   Pause or press **Compile**. Look for the changed operand in **Approval**
   and compare the static bound in the `increment` row. **Clear** shows the
   separate clear-state program.
2. Break a line to see the compiler diagnostic. Fix it or press **Reset**.
   The signed measurements return when the source matches the original.
3. Switch to **Factory**. Its `next` call includes work in the child app.
   The factory always embeds the original counter. Drafts stay separate in
   this tab until you reset them or reload the page.

The [compiler bounds](../../docs/BUILD.md#resources) apply to the displayed
source and exclude work in called applications. An unknown bound means the
compiler could not prove a maximum. Sizes are assembled bytes. The
[recorded ledger costs](profile.tsv) show units, pooled budget and total
group fees for the original signed scenarios. The browser does no simulation.
To measure edits, use a separate working copy and adapt the
[signed walkthrough](../../tealtest/golden/walkthrough_test.go) to your inputs.

## First run

From the repository root, with Go 1.27 and a fresh output directory, build
the counter and check every interface without a node.

```sh
mkdir -p out
go run ./cmd/tealgo build -o out/golden-counter -avm 14 examples/golden/testdata/beginner/counter.go
go test -count=1 ./examples/golden
```

Open `out/golden-counter/contract.arc56.json` to see the methods that a
client can call. Compare it with the [counter baseline](interfaces/counter.json).
The build also produces approval and clear programs, source maps and a manifest.

For signed calls, build the [pinned development node](../../m1/node.tsv)
once. The [ledger guide](../../docs/LEDGER.md) lists its prerequisites.
If you have the matching executable already, set TEALGO_ALGOD to its absolute
path and skip the first command.

```sh
m1/fetch.sh "$PWD/out/node"
export TEALGO_ALGOD="$PWD/out/node/algod"
go -C tealtest test -count=1 -v -run '^TestFirstCall$' ./golden
go -C tealtest test -count=1 -v -run '^TestGolden$/^beginner$/^counter$' ./golden
go -C tealtest test -count=1 ./golden
```

The first test prints 42, the confirmation round and the simulated cost.
The second also tries the stale call and checks that the value stays 42.
The last runs the whole collection. Each run starts a temporary AVM 14 node.
No wallet, external endpoint or real funds are needed.

## Beginner

Read the [signed scenarios](../../tealtest/golden/ledger_test.go) alongside the
sources. Each row gives something to try after the successful call.

| Contract | What the client does | What must fail |
|---|---|---|
| [Hello world](testdata/beginner/hello.go) | Greet Ada with an ABI byte string | Empty name |
| [Counter](testdata/beginner/counter.go) | Increment once from an expected value | Repeat the old expectation |
| [Savings](testdata/beginner/savings.go) | Deposit and withdraw the owner's principal | A stranger withdraws or the owner overdraws |
| [Payment](testdata/beginner/payment.go) | Pay a merchant and obtain a receipt number | Underpay by one microAlgo |
| [Asset creation](testdata/beginner/asset.go) | Issue 100 units to the app account | Issue again or act as a different issuer |
| [Voting](testdata/beginner/voting.go) | Record one ballot per registered voter using two bits | Vote twice or from an unregistered address |

The savings contract keeps its principal separate from the account minimum.
The asset example demonstrates issuance only. The app keeps the supply and
has no distribution method. Voting is public and the two voters are fixed.

## Intermediate

The [intermediate scenarios](../../tealtest/golden/intermediate_test.go)
introduce multiple signers, boxes, fees for inner transactions and deadlines.

| Contract | What the client does | What must fail |
|---|---|---|
| [Crowdfunding](testdata/intermediate/crowdfunding.go) | Collect once at the goal or refund a failed campaign | Collect too soon or refund twice |
| [Token vesting](testdata/intermediate/vesting.go) | Claim a partial grant and the remaining units at maturity | Claim as a stranger or after exhaustion |
| [Escrow](testdata/intermediate/escrow.go) | The buyer releases funds or the seller refunds the buyer | An outsider settles or a party settles twice |
| [NFT marketplace](testdata/intermediate/marketplace.go) | Exchange a payment and a one-unit asset atomically | Underpay and still receive the asset |
| [Multisignature approval](testdata/intermediate/multisig.go) | Authorize one fixed payout with two of three distinct senders | Count the same approval twice or pay twice |
| [Timelock](testdata/intermediate/timelock.go) | Set a release round when funding the lock | Withdraw early or replay the release |

A first pledge includes 18,900 microAlgos for a 33-byte box name and an
eight-byte value. A repeat pledge adds only principal. Deleting the box
returns the minimum in both outcomes. Escrow assumes a cooperative buyer or
seller and has no dispute arbitrator. The approval example stores votes
across transactions in application state. Each participant signs their own
call. Asset examples assume ordinary transferable assets and opted-in recipients.
The marketplace checks supply, payment and ownership transfer. It makes no
claim about metadata, provenance or future asset administration.

## Advanced

The [advanced scenarios](../../tealtest/golden/advanced_test.go) check
balances, child state and decisions across several transactions.

| Contract | What the client does | What must fail |
|---|---|---|
| [Constant-product AMM](testdata/advanced/amm.go) | Seed a pool, buy tokens and withdraw the reserves | Receive less than the requested minimum |
| [Staking](testdata/advanced/staking.go) | Reserve a prefunded 1% bonus and exit after the term | Exit early or reserve unavailable rewards |
| [Governance](testdata/advanced/governance.go) | Pass a limit with three of four votes by weight | Repeat a ballot or vote on an expired proposal |
| [Stateful oracle](testdata/advanced/oracle.go) | Publish the median of three reports in the same epoch | Report twice or read a stale observation |
| [Contract factory](testdata/advanced/factory.go) | Create the beginner counter and call it from the factory | Spawn a child as a stranger |
| [Atomic arbitrage](testdata/advanced/arbitrage.go) | Settle four signed transfers and check the trader's net proceeds | Miss the profit floor by one microAlgo |

The AMM has a single liquidity provider, one trade direction and no trading
fee. It rounds the output down. The staking bonus comes from a sponsor.
Governance uses fixed weights of 2, 1 and 1. The oracle requires all three
reporters, so a missing reporter can halt updates. The factory embeds the
counter by module-relative path. Keep both files in the tree. The arbitrage
example checks a prearranged round trip between two counterparties. It
performs no price discovery. The trader pays 100,000, receives 110,000 and
pays three fees of 1,000 for a net gain of 7,000 microAlgos.

## Using the Go clients

The [SDK client](../../tealtest/golden/client.go) accepts a compiled app
and a caller. A method builds a request with resource references, fee and
transaction arguments. Check `call.Err` and inspect `call.Params` before
signing. A successful simulation leaves the state unchanged. A competing
transaction can still invalidate a request before confirmation.

```go
	client := golden.Client{App: app, From: alice}
	call := client.Increment(41)
	preview, err := call.Simulate(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := app.Global(t, "count"); got != uint64(41) {
		t.Fatalf("simulation changed count to %v", got)
	}

	receipt, err := call.Send()
	if err != nil {
		t.Fatal(err)
	}
	if receipt.ReturnValue != uint64(42) || app.Global(t, "count") != uint64(42) {
		t.Fatal("increment failed")
	}
	t.Logf("count %d, round %d, %d of %d units", receipt.ReturnValue, receipt.TransactionInfo.ConfirmedRound, preview.AppBudgetConsumed, preview.AppBudgetAdded)
```

Use the [complete test](../../tealtest/golden/walkthrough_test.go) for the
imports and setup. To select a different scenario, change the tier and
source basename in the second test command. For example, use
`-run '^TestGolden$/^advanced$/^amm$'`.

The tests fund each app separately with 2,000,000 microAlgos for account
minimums, inner creations and working balances. The fixed payout example
also spends from that funding. The test process controls all synthetic
signers. In a real signing flow each party must review the entire group and
retain control of their own key.

## What the checks hold

- **Sources and interfaces.** The [offline check](compatibility_test.go)
  recompiles the same 18 sources. Each [snapshot](interfaces) records the
  SHA-256 of the code, ABI arguments and returns, allowed actions, read-only
  declarations, events, structs, raw storage keys, maps, schema and extra pages.
  A digest in the same check covers the 18 sources and 18 snapshots. An
  edit of one of them fails, even if source and snapshot still fit. Comments
  are left out of both, except directives, so an explanation can get better.
- **Behavior.** The signed tests cover all 52 ABI methods including creation.
  They check return values, state and transfers, plus at least one named
  refusal per contract. The tests distinguish a contract refusal from a
  signing, resource or node error. Refusal messages help diagnose these
  tests. Their exact wording is no part of what the checks hold.
- **Cost.** The [AVM 14 profile](profile.tsv) records approval and clear sizes
  in bytes and the largest measured unit count, available budget and total
  group fee in microAlgos per method among successful scenarios. The
  [profile check](../../tealtest/golden/profile_test.go) flags increases for
  review. These measurements cover the listed inputs. Use the compiler
  manifest for static bounds and simulate each intended group.

For example, the counter increment uses 49 of 700 units. The factory call
to its child uses 121 of 1,400. The payment and swap examples include the
transfer fees in the group total. Smaller or cheaper programs can pass.
Instruction layout, bytecode, source maps and execution cost can change.
Pin the compiler, sources, templates and build options for exact bytes.
These finite tests do not establish equivalence for all inputs.

## Reviewing a change

The 18 sources and their snapshots stay as they were in TealGo 0.9, and
every later compiler has to pass with them. A difference is a failing
check. The compiler gets the repair, or the change is meant and has [an
entry in the changelog](../../docs/TealGo.md#what-stays). Then source,
snapshot and digest change with it. To see what changed, write
candidates outside the collection and compare. The profile can get lower
numbers after a review.

```sh
mkdir -p out
go test -count=1 ./examples/golden -golden-specs "$PWD/out/candidate-interfaces"
go -C tealtest test -count=1 ./golden -golden-profile "$PWD/out/candidate-profile.tsv"
diff -ru examples/golden/interfaces out/candidate-interfaces
diff -u examples/golden/profile.tsv out/candidate-profile.tsv
```

Both candidate paths must be new. Neither command replaces a checked-in file.
