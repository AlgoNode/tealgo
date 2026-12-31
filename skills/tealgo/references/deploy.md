# Clients and deployment

In a project, `tealgokit` creates or updates the application, or leaves it as it is:

```sh
tealgokit compile --target-avm-version 13
tealgokit project deploy testnet --dry-run    # sends nothing
tealgokit project deploy testnet
```

Run the dry run first and show its output to the user. Never add `--yes`, `--abandon` or `--on-update replace` on your own: they answer the questions before a loss or MainNet, and those are for the user. Never ask for a mnemonic or write one to a file. [Options and settings](../../../docs/KIT.md#deployment).

Call the application after the deployment:

```sh
tealgokit project call --json deposit --pay 5              # LocalNet
tealgokit project call -n testnet --dry-run withdraw 100   # sends nothing
```

It finds the application, boxes, accounts and fees by itself, and a readonly method costs nothing. A struct or list is JSON, bytes are `0x0102` or `str:text`. Without a method it lists them. With `--json` read `result`, `events` and `error`. On a public network show the user the dry run first, and leave `--yes` to the user here too. [All options](../../../docs/KIT.md#call-a-contract).

Without `tealgokit`, a build has all that a client of AlgoKit or an SDK needs:

```sh
tealgo build -avm 13 -o out testdata/savings.go
```

| File | Use |
|---|---|
| `approval.bin`, `clear.bin` | The programs |
| `contract.arc56.json` | The interface: methods, state, events. Publish this one |
| `manifest.json` | Digests, highest costs, methods that anybody can use |
| `approval.teal`, `approval.map.json` | For reviews, and to find the line of a failure |

- **Check the network protocol.** Use `-avm 13` for consensus v43. A network refuses a program for an AVM version that its protocol does not have yet, and the default is AVM 14.
- The same source and the same compiler always give the same bytes. Keep the version of the compiler with the release, so that others can check the program on the chain.

## A client that creates the application

```sh
tealgo clientspec out > savings.arc56.json                # adds the programs and messages
algokitgen generate -a savings.arc56.json -o client.ts    # TypeScript, algokitgen-py for Python
```

```ts
const factory = algorand.client.getTypedAppFactory(SavingsFactory, { defaultSender: owner })
const { appClient: savings } = await factory.send.create.create({ args: {} })
```

`send.create` is followed by the name of the create method. Which generators work, and complete programs that were run: [typed clients](../../../docs/CLIENTS.md#typed-clients).

## Steps of a release

1. All tests pass with the version that you deploy: `tealtest.StartAVM(t, 13)` and `compiler.Options{AVM: 13}`.
2. Somebody else reads the contract. For more than small amounts have it audited. The compiler has no audit either.
3. Create it on TestNet and call each method with the client.
4. Pay 100,000 microAlgos to the application account, and what the first boxes need, before the first call that needs them.
5. Write down the application ID, the digest from `manifest.json`, the version of the compiler and the options.

## Change it later

A contract without a directive for `UpdateApplication` can never change, and one without `DeleteApplication` can never go away. For users that is a promise. If the task wants updates, the owner alone may do it:

```go
//tealgo:bare call UpdateApplication
func Update() { Assert(txn.Sender == app.Creator, "only the creator") }
```

An update replaces both programs. State and boxes stay as they are, with their old layout and the old reservation. Say in the description of the contract that the owner can do this, since it amounts to control over all its funds.

What this page describes was run on a private node, not on TestNet or MainNet.
