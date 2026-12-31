# Getting started with TealGo

Write an Algorand smart contract in Go syntax. The browser playground compiles it to TEAL and shows how much each method costs. You can try it without a wallet or a running node.

[Open Counter in the playground](https://tealgo.dev/playground/) · [Install locally](#install)

## Try Counter

Change `count++` to `count += expected`. In **Execution costs**, the static bound for `increment` rises from 49 to 50 units. Reset the example to see the original signed ledger measurements again.

```go
// Package counter rejects a stale update before adding one.
//
//tealgo:app
package counter

var count = Global[uint64]("count")

//tealgo:create
func Create(start uint64) { count = start }

//tealgo:method
func Increment(expected uint64) uint64 {
	Assert(expected == count, "stale count")
	count++
	return count
}

//tealgo:clear
func Clear() bool { return true }
```

The client calls `increment` with the value it last read. A stale value rejects the call before the write. Anyone can call this teaching contract. Add an authorization check if only certain accounts should be allowed to update your state.

- **Compiler output** includes TEAL, AVM bytecode, source maps, an ARC-56 interface and a [manifest](docs/BUILD.md) with static cost bounds.
- **More examples** include [18 contracts](examples/golden/README.md), Go clients and an [offline playground](examples/golden/README.md#interactive-playground).
- **Tests in Go** use a private ledger to exercise successful calls and refusals. See the [walkthrough](examples/golden/README.md#using-the-go-clients).
- **This is a preview.** TealGo 0.9 is the first public version, and the language can still change before 1.0. It never changes silently: a source is refused with a message, or the [changelog](CHANGELOG.md) says what changes and what to do. A version of the compiler always gives the same bytes, so keep the one of your project. [What stays](docs/TealGo.md#what-stays) has the details and what 1.0 needs.
- **No audit.** There are no binaries yet, and nobody outside of the project has audited the compiler. Get your own audit before you put real money in. For contracts that can be updated, check the storage changes before you switch versions.

## Install

You need Go 1.27, git and a clone of this repository.

```sh
git clone https://github.com/AlgoNode/tealgo && cd tealgo
go -C kit build -o ~/.local/bin/tealgokit ./cmd/tealgokit
go build -o ~/.local/bin/tealgo ./cmd/tealgo
go -C cmd/tealgo-lsp build -o ~/.local/bin/tealgo-lsp .    # for editors and Claude Code
```

`~/.local/bin` must be on your path. [`tealgokit`](docs/KIT.md) works on whole projects, with the commands of AlgoKit. `tealgo` is the compiler alone. Setup for VS Code, Neovim and Helix is under [editor support](docs/EDITOR.md).

## Your first contract

Make a project. It is a savings contract with a test: anyone can pay in, and take out what is theirs. The first time this also gets a node for the tests, about 200 MB, on Linux and macOS:

```sh
tealgokit init --name savings --defaults --no-workspace
cd savings
```

Build it, look for common mistakes and test it. `vet` prints nothing if it finds none:

```sh
tealgokit project run build
tealgokit project run vet
tealgokit project run test
```

`artifacts` has the programs, the listing `approval.teal`, the interface and a [manifest](docs/BUILD.md) with the costs. The starter targets AVM 13 for consensus v43. The compiler defaults to AVM 14. Check [target requirements](docs/BUILD.md#targets) before deploying.

Now change something in `testdata/savings.go`, for example the test of the amount, and run the test again. It names the line. `tealgokit init --template python-client` or `frontend` adds a [client](docs/KIT.md#new-project). [The guide](docs/GUIDE.md) explains the contract and goes on from there.

## With Claude Code or Codex

Point the agent at a clone of this repository. It finds [AGENTS.md](AGENTS.md), with the commands, a complete contract and the rules. Or install the plugin, which has a skill with the same text and works in every project. The path of a clone works in place of the address too:

```sh
claude plugin marketplace add AlgoNode/tealgo && claude plugin install tealgo@tealgo
codex plugin marketplace add AlgoNode/tealgo && codex plugin add tealgo@tealgo
```

In Claude Code the plugin also starts the language server `tealgo-lsp`, if it is on your path. Only one server gets the `.go` files, so switch the plugin of `gopls` off in a project with contracts. In Codex type `$` and choose the skill `tealgo` if it does not take it by itself.

## Where next

| You want to | Read |
|---|---|
| Learn by task: storage, payments, assets, calls, tests, deployment | [Guide](docs/GUIDE.md) |
| See larger contracts | [Exchange](examples/testdata/exchange.go) of two assets, [deposits with rewards](examples/testdata/pledges.go), [reports from stations](examples/testdata/stations.go) |
| See signature programs | [Deposit address](examples/testdata/depositaddress.go) that can only pay one receiver, [subscription](examples/testdata/subscription.go) with a fixed amount for each period |
| Use finished parts: tokens, owners, roles, wide math | [Standard library](docs/STDLIB.md) |
| Look up an operation | [Index of built-ins](docs/INTRINSICS.md#signatures) |
| Know a rule exactly | [Specification](docs/TealGo.md) |
| Know the options and files of a build | [Building a contract](docs/BUILD.md) |
| Write a client in TypeScript or Python | [Clients](docs/CLIENTS.md#typed-clients) |
| Build a contract in Algorand Python without Python | [From PuyaPy to tealgo-py](docs/PYTHON.md) |
| Avoid what costs money | [Safety](skills/tealgo/references/safety.md), the rules of [`tealgo vet`](docs/VET.md) and [the list before you finish](AGENTS.md#before-you-finish) |

More documents: [packages of other repositories](docs/BUILD.md#packages-of-other-repositories), [access lists](docs/ACCESS-LISTS.md), the [assembler](docs/ASSEMBLER.md) for `.teal` files, the [instructions of the AVM](docs/AVM14.md).

**Experimental tools.** [CryptoLab](https://github.com/AlgoNode/tealgo-cryptolab#use-a-package), the [lottery](https://github.com/AlgoNode/tealgo-cryptolab/blob/main/docs/LOTTERY.md) and the [Go wallet](https://github.com/AlgoNode/tealgo-cryptolab/blob/main/wallet/README.md), [CLI](https://github.com/AlgoNode/tealgo-cryptolab/blob/main/cmd/clwallet/README.md) and [Android app](https://github.com/AlgoNode/tealgo-cryptolab/blob/main/mobile/android/README.md) are unaudited and outside TealGo 0.9 compatibility. The golden examples work without them.

A package lives in one of four places. Today a contract gets one from outside of the standard library as a copy in its own module.

| Place | What is there | Promise |
|---|---|---|
| `tealgo/<package>` | The [standard library](docs/STDLIB.md), inside the compiler | Each change is in the changelog of TealGo |
| `tealgo.dev/x/<package>` | Curated packages: rewards, beacon, upgrade, claims and ratelimit. We tested them, nobody audited them | None of TealGo |
| `tealgo.dev/x/exp/<package>` | Experiments that are no cryptography, in the folder `exp` of the same repository | None, unaudited |
| [CryptoLab](https://github.com/AlgoNode/tealgo-cryptolab) | Cryptography, the wallet and its app | None, unaudited |

**Evidence and history:** the [ledger comparison](docs/LEDGER.md) repeats all results on the ledger of the reference node. The contracts in [m1/testdata](m1/testdata) are test programs, each for one part of the language, and some of their comments name files that are not here.

To work on the compiler read [CONTRIBUTING.md](CONTRIBUTING.md). [SECURITY.md](SECURITY.md) says where to report a wrong program.

## License

[MIT](LICENSE). Eight packages of the standard library derive from puya-sol, Copyright (c) 2026 Algorand Foundation, under the [MIT License](stdlib/LICENSE). [LICENSES.tsv](LICENSES.tsv) names the license of every file and of each Go module that the programs and tests link. The reference node is under the AGPL. The contract tests start it as a separate program. The ledger comparison builds a test program with the node inside, in a directory of its own. The compiler and the other programs contain nothing of it.
