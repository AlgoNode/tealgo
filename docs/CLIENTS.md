# Clients and contract tests

A TealGo build describes its interface in `contract.arc56.json`. This page shows how to turn that into a typed client, and how to test a contract from Go on a real node.

## Typed clients

TealGo has no client generator of its own. The AlgoKit generators for TypeScript and Python read its files. [tealgokit](KIT.md#typed-clients) builds the contract and runs them in one step:

```sh
tealgokit generate client contract.go -l typescript
```

Without it there are two steps:

```sh
tealgo build -o out contract.go
tealgo clientspec out > contract.client.arc56.json
```

Then run one of the generators:

```sh
algokitgen generate -a contract.client.arc56.json -o client.ts      # TypeScript
algokitgen-py -a contract.client.arc56.json -o client.py            # Python
```

`tealgo clientspec` changes nothing in the build. It checks the digests in the manifest and prints `contract.arc56.json` with two additions:

| Field | Contents | Without it |
|---|---|---|
| `byteCode` | The two programs | The client can call an application but not create one |
| `sourceInfo` | The message of each assertion and its program counter. An assertion that the optimizer removed cannot fail and is left out | A refused call shows only the program counter |

**One difference from ARC-56:** the standard also asks for `compilerInfo` beside these fields. Its schema allows only the names `algod` and `puya`, and neither made the programs. The file leaves the field out instead of naming the wrong compiler. It still passes the published schema, and both generators ignore the field. Publish `contract.arc56.json`, which has no such gap, and use the merged file only to generate clients.

A generated TypeScript client in use:

```ts
const factory = algorand.client.getTypedAppFactory(StationsFactory, { defaultSender: admin })
const { appClient: stations } = await factory.send.create.open({ args: { arg1: 25 } })
await stations.send.addStation({ args: { arg1: 7, arg2: reporter } })
const { return: result } = await stations.send.latest({ args: { arg1: 7 } }) // [bigint, bigint]
await stations.send.report({ args: [7, 1300] })
// Runtime error when executing stations ...: only the reporter of the station
```

The contract is [stations.go](../examples/testdata/stations.go). The complete drivers are [stations.ts](../tealtest/clients/stations.ts) and [stations.py](../tealtest/clients/stations.py).

Good to know:

- A contract with a manual router declares only signatures. Its arguments are called `arg1`, `arg2` in TypeScript and `arg0`, `arg1` in Python. Methods written with `//tealgo:method` keep their names.
- Only keys declared with a storage descriptor such as `Global` or `BoxMap` get typed reads. If a contract builds its keys by hand, its client reads raw state.
- The SDKs take and return a [fixed-point value](TealGo.md#fixed-point-values) as its scaled integer. The generated types call it `number` in TypeScript and `decimal.Decimal` in Python, but the libraries convert nothing: 1.25 as a `ufixed64x2` is 125. This comes from their sources and was only run with the Go SDK.
- The generators cannot write every name. `tealgokit` gives those another form and says which. An argument `in` is `inArg` in TypeScript and `in_` in Python, a state value `from` is `from_value` in Python. The names in the contract stay. A method with the name of a word of Python, such as `del`, is an error for Python. With `tealgo clientspec` alone such a client does not compile.
- An interface file can come from anybody, and a generator writes its strings into source code. `tealgokit` refuses a file with a name, a type or an action that would be code in a client, such as a name with quotes, brackets or a line break. Names have letters, digits, spaces and `_ - . / :`. `*/` in a description becomes `* /`. If you start a generator by yourself, read a file from others first. `tealgo interface` and `tealgo-py client` treat every string as data in the same way.
- A read-only method named like a member of the TypeScript client, such as `state`, is only at `send`. There it sends a transaction and costs its fee.
- The Python client asks the node for a trace with each read-only call. The node must allow that with `EnableDeveloperAPI`. The local network of `tealgokit` does, `tealtest` only with [`TEALGO_TRACE`](#traces). Public nodes were not tried.
- The Python client signs for 10 rounds. If the node makes a block for each transaction, call `algorand.set_default_validity_window(1000)`.
- An argument that takes its default from a method stops the TypeScript generator. ARC-56 allows it. Versions 5.0.0, 6.0.0 and 6.0.2 and four test versions up to 7.0.0-beta.4, refuse it.
- If creation goes through a method, use `factory.send.create.<method>`.
- A trap without a message, such as an overflow, shows the node's own text.
- The AlgoKit libraries print an empty application number in these errors, because the file has no TEAL source. The message is right.
- AVM 14 targets the pinned node’s Future protocol. Check the network before deploying. For consensus v43, build with [`-avm 13`](BUILD.md#targets).

### Generators checked

Checked on 26 December 2026.

| Generator | Release | Verdict |
|---|---|---|
| [TypeScript, AlgoKit](https://github.com/algorandfoundation/algokit-client-generator-ts) | 6.0.2, 6 November 2026, MIT | **Use.** Takes our file as built, and creates applications with the merged one. Development moved to the [algokit-ts](https://github.com/algorandfoundation/algokit-ts) repository |
| [Python, AlgoKit](https://pypi.org/project/algokit-client-generator/) | 2.2.0, 24 July 2025, MIT, betas up to December 2026 | **Use.** Same result |
| [C#, Scholtz](https://hub.docker.com/r/scholtz2/dotnet-avm-generated-client) | 5.0.5, 12 November 2026, SDK under GPL-3.0 | Maintained. Not tried: it is a container image for .NET |
| [Go, kylebeee](https://github.com/kylebeee/algokit-client-generator-go) | No release, two commits on 14 February 2026 | Not usable: no licence, no maintenance, and its runtime library has no licence either |
| [TypeScript, joe-p](https://github.com/joe-p/arc56-client-generator) | No release, last change June 2024 | An early experiment |

No maintained generator exists for Go. The official [Go SDK](https://github.com/algorand/go-algorand-sdk) reads the methods of an ARC-56 file and calls them by name, which the test package below uses.

## Contract tests in Go

The package [tealtest](../tealtest) builds a contract, starts a private node and calls the contract through the official Go SDK. This is a complete test of the [price oracle](examples/testdata/oracle.go):

```go
func TestOracle(t *testing.T) {
	node := tealtest.Start(t)
	oracle := tealtest.Build(t, "testdata/oracle.go", nil)
	admin, other := node.Account(t, 10_000_000), node.Account(t, 10_000_000)

	app, err := node.Create(oracle, admin, "create", 100)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.Call(admin, "publish", 105); err != nil {
		t.Fatal(err)
	}
	if price := app.Global(t, "price"); price != uint64(105) {
		t.Fatal("price", price)
	}

	_, err = app.Call(other, "publish", 106)
	var refused *tealtest.Failure
	if !errors.As(err, &refused) || refused.Message != "admin required" {
		t.Fatal(err)
	}
}
```

A refusal names the line of the contract, not only the program counter:

```
testdata/oracle.go:18: admin required (pc 510): HTTP 400: ...
```

An [error that logs its code](TealGo.md#errors-that-log-their-code) can have several places. Then the line names all of them, as in `oracle.go:18 or oracle.go:31: ...`, and `Places` in the `*tealtest.Failure` has their files, lines and sources. `Line` is the first one.

### A state to start from

`node.Prepare` creates an application that has a state already. From the test of the [starter project](../starter/savings_test.go), with a balance that no calls would reach:

```go
app, err := node.Prepare(contract, owner, tealtest.State{Values: tealtest.Values{
	"owner":  owner.Address,
	"paused": 0,
	"balances": tealtest.Entries{
		{ann.Address, uint64(math.MaxUint64 - 5)},
	},
}})
```

| Field of `State` | Contents |
|---|---|
| `Values` | Global state and boxes, by the name of the variable. A record is a `[]any`, a map has `Entries` of keys and values |
| `Local` | A list of `Member`: an account that has opted in, with its `Values`, which can be empty |
| `Assets` | Units of each asset. The application opts in and gets them from the account that prepares it |
| `Balance` | What the application account holds in microAlgos. Zero stands for the least that the ledger takes |

An unknown name, a variable of another scope, a value that does not fit its type and a key that is there twice are errors, and nothing is sent.

**How it works.** A small program creates the application with the schema of the contract, writes the state and is replaced by the contract, byte for byte. So the ledger is a real one:

| The same as after real calls | Other |
|---|---|
| Programs, schema, creator, keys, values and boxes, minimum balance, assets, opt-ins | The version of the application is 1 and not 0 |
| All later calls, their costs and failures | No code of the contract has run: no logs, no child applications, and a value that you leave out is missing |
| | Some rounds have passed |

- It is only for the start of an application. A running one changes by calls.
- State that the contract writes with operations such as `GPut` has no name, so `Prepare` cannot set it. A contract without an ARC-56 file has no names at all.
- A prepared state can be one that the contract never reaches. Test the way through real calls too.
- `node.Until` sets the time and `node.UntilRound` the round, both only forward. The seed of a block and the online stake cannot be set.

### Private functions

`BuildPrivate` builds the contract with a method for each function that you name. A test calls it with Go values, and a failure has its line as always:

```go
contract := tealtest.BuildPrivate(t, "testdata/shares.go", compiler.Options{}, "share", "Row.take")
app, err := node.Prepare(contract, ann, tealtest.State{})
// ...
part, err := app.Try(ann, 1, "private_share", 1_000, 25)
left, err := app.Try(ann, 1, "private_Row_take", []any{5, true, "a note"}, 6)
```

```
testdata/shares.go:104: r.Amount -= amount (pc 414): ...
```

The method of a type has the value as its first argument. If it can change the value, the new one is the first result. `Try` drops all changes. With `Call` or `Do` they stay.

- **The contract stays as it is.** The methods stand behind its source in memory only, so the file, its build and its line numbers do not change.
- **Not for deployment.** No file is written. `Create` and `Prepare` refuse MainNet, TestNet, BetaNet and FNet. If the bytes get there in another way, each added method fails there. Networks of others are not on this list.
- **What is the same:** the compiler, the optimizer and its proof, so results, failures and changes of state.
- **What is not:** a function with one more caller can stand in another place, so cost, size and the use of scratch slots differ. If the program needs more room than `extra=` gives, the build adds a page. The added method takes about 20 units itself. `txn.ApplicationArgs` are those of the test. Measure costs with a normal build.
- **Not possible:** a function with type parameters, a contract with a [manual router](TealGo.md#manual-dispatch), and functions of a [package](TealGo.md#packages). For the last one write a contract for the test that calls it. A `biguint` or `legacyuint` is a `[]byte`, on AVM 13 of at most 64 bytes.

**Why not plain `go test`?** Go compiles only some private functions, even with declarations for the built-in names: 140 of 1,381 in the contracts of this repository, counted on 30 December 2026 with declarations for 20 built-in names. They would give other results. In Go a sum above the highest number starts again at zero, a missing entry is zero, and nothing has a budget.

### Traces

A test can keep its calls for the [debugger](EDITOR.md#debugging). Off by default. The value is the absolute path of the folder that is open in the editor.

| Variable | Which tests |
|---|---|
| `TEALGO_TRACE` | Those that fail |
| `TEALGO_TRACE_ALL` | All that run, so choose them with `-run` |

```sh
TEALGO_TRACE="$PWD" go test ./...
```

Each call of a contract is simulated on the private node just before it is sent. The trace goes to `debug_traces/<package>-<test>.<number>.trace.avm.json`, with `-refused` in its name if the call was refused, and the maps to `.algokit/sources`. The next run of a test replaces its traces. Put both directories into `.gitignore`.

### Setup

**The node.** The tests start the program `algod` of go-algorand. For AVM 14 it must be [new enough](#a-node-that-is-too-old). For `StartAVM(t, 13)` it only has to know consensus v43. On Linux and macOS you need to do nothing: if there is no node, or the one on the path is too old, the first test gets it. Several packages wait for one download. `TEALGO_DOWNLOAD=off` forbids it, then the test stops and says how to get one. The same by hand:

```sh
eval "$(/path/to/tealgo/tealtest/node.sh)"    # sets TEALGO_ALGOD
```

This script checks the digest of the program. It downloads about 200 MB once into `~/.cache/tealgo`, which took 19 seconds here. On Linux the program comes out of the official container image of the [pinned commit](../m1/node.tsv). That needs Go and no Docker. On macOS it comes from the nightly build of the same code. There the script was checked only up to the digest, because the project has no Mac.

| Node | AVM 14 | Costs, compared with a node built from the pinned source |
|---|---|---|
| Image `algorand/algod` with the pinned commit as its tag, which the script takes | Yes | The same in 3,472 calls |
| `nightly` of 28 December 2026 | Yes | The same in 3,472 calls |
| Release 5.1.2 | Too old | Older prices of hashes and signature checks, older limits of signature programs. It will do for `StartAVM(t, 13)` |

The calls are those of the tests in this directory that need only a node, run on 28 December 2026 without one that calls at random. Later nightly builds can differ.

[m1/fetch.sh](../m1/fetch.sh) builds the same node [from its source](LEDGER.md#what-you-need), which the ledger comparison needs. If `TEALGO_ALGOD` is not set, the tests use the one that the script put into `~/.cache/tealgo`, else an `algod` on the path, else they call the script.

**A running network instead.** With `TEALGO_LOCALNET` the tests use a network that runs already, such as [`tealgokit localnet`](KIT.md#local-network), and need no `algod`:

```sh
export TEALGO_LOCALNET=http://localhost:4001
```

- Each test has a faucet of its own, but the applications, the rounds and the clock belong to all. After a test that moves the clock, time stands still until the network starts again. Then run packages one after the other: `go test -p 1 ./...`.
- It must run in developer mode and have KMD at the next port. AlgoKit LocalNet works too, for `StartAVM(t, 13)`.
- A test that asks for the other AVM version still starts a node of its own.
- `Start` takes about 0.3 seconds with a node of its own, so packages share none by default. With a running network it takes 0.01 seconds, after about 1.3 seconds once in each package. The network itself takes 6 to 10 seconds to make and about 4 to start again.

**The module.** Copy the [starter project](../starter) and name your clone of this repository:

```sh
cp -r /path/to/tealgo/starter savings && cd savings
go mod edit -replace github.com/AlgoNode/tealgo=/path/to/tealgo -replace github.com/AlgoNode/tealgo/tealtest=/path/to/tealgo/tealtest
go test ./...
```

Or let Go fetch a fixed version, for example where others and a CI build the project. Both modules need the same one:

```sh
export GOPRIVATE='github.com/AlgoNode/*'    # as long as you need a login for the repository
go mod edit -dropreplace github.com/AlgoNode/tealgo -dropreplace github.com/AlgoNode/tealgo/tealtest
go mod edit -require github.com/AlgoNode/tealgo@v0.9.0 -require github.com/AlgoNode/tealgo/tealtest@v0.9.0
go mod tidy
```

Keep contracts below `testdata/`, where Go does not try to compile them.

### A node that is too old

Under older prices a program for AVM 14 costs more than the compiler says, so it can fail with "dynamic cost budget exceeded" for no fault of its own. A test for AVM 14 stops on such a node before it does anything else:

```
/opt/algorand/bin/algod is algod 5.1.0, which is too old for AVM 14: five hashes cost 355 units there, not 56. The least version is 5.2.0 with the prices of go-algorand ea4fb39a.
Get the right one: eval "$(bash '/path/to/tealgo/tealtest/node.sh')"
Tests with StartAVM(t, 13) can run on the old one.
```

You see this for a node that `TEALGO_ALGOD` or `TEALGO_LOCALNET` names, or if the download fails. A node from the path is replaced by the right one.

The version alone does not decide, because builds between two releases have the number of the next one. The node simulates a small program with five hash instructions, and its cost shows the prices. That sends nothing and works the same for a network of `TEALGO_LOCALNET`. Older limits of signature programs are not looked at.

### Reference

| Call | Purpose |
|---|---|
| `Start(t)` | A private network with one node, stopped when the test ends. It makes a block for each group. It starts in under a second and listens on this machine only |
| `StartAVM(t, 13)` | The same under consensus v43, so with the limits and prices of AVM 13. A program for AVM 14 does not run there |
| `Build(t, path, templates)` | Compiles the source, so a test never sees an old build. `Files` holds every output |
| `BuildWith(t, path, compiler.Options{AVM: 13})` | The same with all build options |
| `node.Account(t, amount)`, `node.Pay(t, to, amount)` | A funded account, or funds for an address such as `app.Address()` |
| `node.Asset(t, from, total)`, `node.Balance(t, who)`, `node.Units(t, who, asset)` | A new asset, and what an account holds |
| `node.Payment(t, from, to, amount)`, `node.Transfer(t, from, to, asset, amount)` | A signed transaction, as the argument for a parameter of type `pay` or `axfer` or for `node.Execute` |
| `node.Execute(t, txs...)` | Sends transactions as one group that must succeed, such as an opt-in |
| `node.Now(t)`, `node.Until(t, at)`, `node.Round(t)` | The time that the next call reads, a way to move it forward, and the last round |
| `node.UntilRound(t, round)` | Empty blocks until the next call runs in that round, about 100 in a second |
| `BuildPrivate(t, path, options, functions...)` | A build for tests of [private functions](#private-functions) |
| `node.Prepare(contract, from, state)` | An application with a [state to start from](#a-state-to-start-from) |
| `node.Create(contract, from, method, args...)` | Creates the application. An empty method name makes a bare call |
| `node.Attach(contract, id)` | An application that another one created, such as a child of a [factory](TealGo.md#programs-of-other-contracts) |
| `app.Call(from, method, args...)` | Calls a method and returns its decoded result |
| `app.Try(from, fees, method, args...)` | The result of `Do` by simulation. Nothing changes, no reference is needed, there are 320,000 units more and no limit for logs. So it does not tell whether a real call fits |
| `app.Cost(from, fees, method, args...)` | The units that `Do` would use now, without sending anything |
| `app.Do(from, fees, method, args...)` | `Call` that names the boxes, assets, accounts and applications by itself and pays so many minimum fees: one for the call and one for each inner transaction with `Fee: 0` |
| `app.Params(...)`, then `app.Send(params)` | The same in two steps. Change the SDK's parameters in between: boxes, references, fee or action |
| `app.WithAccess(params)` | The parameters with an [access list](ACCESS-LISTS.md) that names what the call uses, found by simulation |
| `tealtest.Add(&group, params)`, `node.Explain(err)` | Calls in a larger group of the SDK, and the source line for its error |
| `app.Global(t, key)`, `app.Local(t, account, key)` | A state value as `uint64` or `[]byte`, or nil |
| `node.Algod` | The SDK client for everything else, such as boxes, simulation and `SetBlockTimeStampOffset` for contracts that read the time |

- `Call` and `Send` add no references and pay the minimum fee. `Do` uses `WithAccess`, so it cannot call a method with a parameter of type `account`, `asset` or `application`. Use `Params` for that one.
- A refusal before the body of a method runs says what did not fit: a missing transaction of the group, an argument, or the method itself.
- A failure in a called application is explained if the same node object created or attached that application.
- Signature programs have no helper. Pass `Files["program.bin"]` to the SDK's `crypto.MakeLogicSigAccountEscrowChecked`. A program with [values after the build](TealGo.md#values-after-the-build) has `Files["program.unfilled"]`: open it with the package [fill](../fill/fill.go), as [this test](../tealtest/fill_test.go) does, and pass the `Program` of the result.

`tealtest` is a module of its own. Its package `devnode` finds, runs and checks a node without a test, for `tealgokit`. The compiler does not depend on the SDK. The node is a separate program under the AGPL and is not linked into anything.

## Checking this page

```sh
export TEALGO_ALGOD=/some/dir/algod
(cd tealtest/clients && bun install --frozen-lockfile --ignore-scripts)
(cd tealtest/clients && uv venv venv && uv pip install --python venv -r requirements.txt)
go -C tealtest test -count=1 -v ./...
```

The two install steps need the network once. Without them the client tests are skipped, and the output of `-v` says what is missing. `TEALGO_CLIENT_MODULES` and `TEALGO_CLIENT_VENV` name other places for the two directories.
