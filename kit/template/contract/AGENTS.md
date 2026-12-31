# Contracts in TealGo

This project has an Algorand contract in TealGo, a typed language with the syntax of Go, and its test. Do not write TEAL, PyTeal or Python.

| Path | Contents |
|---|---|
| `testdata/*.go` | Contracts, one file each. They stay below `testdata`, where Go does not try to compile them |
| `savings_test.go` | Tests in Go on a private node |
| `artifacts/` | Written by the build. Do not edit it |

Start from `testdata/savings.go`. It has storage, a box for each account, an incoming payment, an inner transaction, an event and access checks. Change it, or write a new contract beside it, and keep a test for each contract.

`$REPO` below is the clone of TealGo with the compiler, the documents and more examples. Read there and change nothing:

```sh
REPO=$(go list -m -f '{{.Dir}}' github.com/AlgoNode/tealgo)
```

## The loop

```sh
tealgokit compile --strict --target-avm-version 13    # must print no finding and no hint
tealgokit test                                       # one test: tealgokit test -- -run Savings
jq -r '.routes[] | [.signature, .resources.cost, .uncheckedCaller] | @json' artifacts/testdata/savings/manifest.json
```

A build for AVM 14 needs `--out-dir "$(mktemp -d)"`, so that `artifacts/` keeps the one for AVM 13. If there is no node for the tests, `tealgokit project bootstrap all` gets one.

1. **Build.** Check repairs (`$REPO/skills/tealgo/references/errors.md`) for a diagnostic. MainNet and TestNet take only AVM 13 today, so use `--target-avm-version 13`. AVM 14 needs a private node.
2. **Vet.** `--strict` runs the checks of `tealgo vet` too and writes nothing if there is a finding. A *finding* is a mistake: repair it. A *hint* asks whether something is meant. Answer with a repair or, if it is meant, with `//tealgo:allow RULE "reason"` above the function. The reason says why nobody loses anything: safety (`$REPO/skills/tealgo/references/safety.md`).
3. **Test** each method on the node, and each refusal: tests (`$REPO/skills/tealgo/references/testing.md`).
4. **Read the manifest.** The last command shows the highest cost of each method and unchecked callers. Build with `--target-avm-version 14` too: prices differ. A cost over 700 in either needs `EnsureBudget` (`$REPO/skills/tealgo/references/calls.md#budget`).
5. Go through the [security list](#before-you-finish).

## Not as in Go

- **Fields** have no parentheses: `txn.Sender`, `global.LatestTimestamp`, `app.Address`.
- **Numbers** are `uint64` unless you say otherwise. Overflow, a result below zero and division by zero fail the call. Use `MulDiv(a, b, c)` for `a*b/c`, and to round up `MulDivCeil` or `DivCeil` of `tealgo/math`. No conversion cuts off: `Narrow[uint8](x)` fails if x does not fit.
- **Failures** undo the whole group. There are no error values: `Assert(ok, "text")` or `panic("text")`.
- **Storage** is declared outside of functions: `Global`, `Local`, `Box`, `BoxMap`, `GlobalMap`, `LocalMap`. Reading what does not exist **fails**. Use `v, ok := m[k]` or `m.GetOr(k, 0)`. `m[k] += x` needs an entry. `Global` and `Local` take no `bool`: use a `uint64` with 0 and 1.
- **A map in storage** has no `len` and no `range`. `rows[k].Field = x` is an error: copy the record, change it, write it back, or use `rows.Part(k).Field = x` for a box. `Box[[N]bool]` keeps one bit for each number.
- **Names** cannot be used twice in nested scopes, except in `else if`. `account`, `asset` and `application` are types: write `who`, `id` or `appID`.
- **Text** in quotes is `bytes`, and a `string` where one is expected, as in `name == "x"`. `bytes(s)` or `[]byte(s)` converts it. `range` goes over bytes, not over a string.
- **Types with a name**, such as `type Role string`, do not mix with the type behind them: `Role(s)`, `string(r)`. `type ID = uint64` is only another name.
- **Loops** count up. There is no recursion, closure, goroutine, pointer value or package of Go. Imports are `tealgo/...` (library (`$REPO/docs/STDLIB.md`)), packages of your own module or of `tealgo get` (`$REPO/docs/BUILD.md#packages-of-other-repositories`).
- **Records and arrays** are values. `xs = append(xs, v)` copies.
- **Inner transactions** are literals and always name a `Fee`. `Fee: 0` lets the caller pay.
- **Methods**: `//tealgo:method`, `//tealgo:readonly`, `//tealgo:create`, and one `//tealgo:clear`. Their functions have a capital letter, and all others a small one. Clients call `Deposit` as `deposit`. Actions such as opt-in, update and delete always fail unless a directive (`$REPO/skills/tealgo/references/language.md#entry-points`) takes them.

## Which page for what

| Task | Page |
|---|---|
| Directives, types, functions, loops, errors, shared packages | `$REPO/skills/tealgo/references/language.md` |
| State, boxes, maps, lists, the balance they need | `$REPO/skills/tealgo/references/storage.md` |
| Receive and send Algos and assets, fees, opt-in, closing | `$REPO/skills/tealgo/references/payments.md` |
| Call or create other applications, events, more budget | `$REPO/skills/tealgo/references/calls.md` |
| A signature program (LogicSig), `tealgo/lsig` | `$REPO/skills/tealgo/references/signatures.md` |
| Who may do what, owners, settings, the rules of `tealgo vet` | `$REPO/skills/tealgo/references/safety.md` |
| Tests, groups, time, refusals | `$REPO/skills/tealgo/references/testing.md` |
| A message of the compiler or the node | `$REPO/skills/tealgo/references/errors.md` |
| Clients and deployment | `$REPO/skills/tealgo/references/deploy.md` |
| Before you write a helper: rounding, checks of a payment, tokens, owners, roles, pause | `$REPO/docs/STDLIB.md` |
| Larger examples: a market, deposits with rewards | `$REPO/examples/testdata/exchange.go`, `$REPO/examples/testdata/pledges.go` |

Read only what the task needs, and search the long specification (`$REPO/docs/TealGo.md`): `rg -n 'EnsureBudget' "$REPO/docs"`.

## Before you finish

`tealgo vet` prints nothing, but it does not see everything. Ask yourself:

- Who may call each method? Test `txn.Sender` where not everybody may.
- A payment or transfer argument: is the **receiver** `app.Address`, the **asset** the expected one, the **amount** what you count, and the **sender** the one who gets the credit? `tealgo/guard` checks all of these, close and rekey.
- Does a call pay somebody other than the caller? He can make it fail (`$REPO/skills/tealgo/references/payments.md#pay-somebody-who-does-not-call`). Let him collect.
- Is a balance or a value of another application read again after an inner transaction that can change it?
- Does each inner transaction have `Fee: 0`? Otherwise fees can empty the contract.
- Does the one who deletes a box get back what it cost?
- Are lists and loops bounded with an `Assert`? Is the budget enough on AVM 13 and 14?
- Division rounds down. Does that favour the contract?
- Is there a way out for each deposit, also while paused?
- Update, delete, `CloseRemainderTo` and `RekeyTo`: only if the task asks for it, and only for the owner.
- One test for each `Assert`, and one for each limit: zero, the highest value, twice in a row, another account.

Say in your answer what you did not test, the AVM version, what somebody must send before the first call, the balance that each user or box needs and who pays it, and what can stay locked and how it gets out. Nobody has audited the compiler or your contract.
