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

