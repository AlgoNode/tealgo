# Ledger comparison

The contracts of this repository run on the ledger of the reference node, go-algorand, in its simulator. One command fetches the node, builds everything and compares the results with a stored list:

```sh
m1/ledger.sh out/node out/ledger    # the second directory must not exist
```

It ends with the number of tests, or prints the difference to [m1/ledger.txt](../m1/ledger.txt). The report keeps the programs in `build`, the log of each test in `logs` and every group with its result in `runs`.

## What you need

- Linux on amd64, 8 GB of memory and 6 GB of disk. A first run with three cores, 7 GB and empty caches took 9 to 11 minutes.
- Go 1.27 or newer. It loads the version that the node names by itself, unless `GOTOOLCHAIN=local` is set.
- git, a C compiler, make, autoconf, automake and libtool. On Ubuntu: `sudo apt-get install git build-essential autoconf automake libtool`.
- A network for the first run.

[m1/fetch.sh](../m1/fetch.sh) gets the node from its own repository, at the commit in [m1/node.tsv](../m1/node.tsv), and checks the SHA-256 digest over all its files. Go checks its modules with the `go.sum` of the node. The node is under the AGPL. It is a test oracle: it is fetched and run, and nothing of it is in this repository. The test program that the script builds contains the node, so its license applies if you pass that program on.

## What is compared

| Comparison | How |
|---|---|
| Instruction tables | Made again from the specification files of the node, equal byte for byte |
| Programs | The node's assembler gets each listing. It must make the program of the compiler, and every program counter of the source map must agree |
| Calls | Signed groups on a ledger with real accounts, assets and boxes. The answers, state, inner transactions and the place of each failure must be those of a model in Go or of the ledger's own records |
| The [examples](../examples/testdata) | [Random calls from a fixed seed](../m1/examples_test.go) against a model of each contract |
| Generated contracts | Random programs, signatures and route tables, compared with the results that their generator calculated in Go |
| Optimizer and versions | The same calls to programs without the optimizer, and to programs for AVM 13 under consensus v43, must have the same results |
| Bounds | No run may cost more, use a deeper stack or touch more than the [manifest](BUILD.md#resources) says |
| Interfaces | Every ARC-56 file against the published schema and the manifest |
| Faults | Three contracts are broken on purpose. The comparison must notice each of them |

The models and the tests are ours too. A mistake that is in a contract and in its model stays unseen, and no number of calls proves a program.

## Results that need other inputs

These results of the project cannot be repeated from this repository alone:

- **Contracts translated from others,** with the comparison of each translation and its original on the same ledger. The originals and most translations belong to others and are not here.
- **The comparison with PuyaPy** for some of the contracts here, and the prices for other compilers in the [standard library](STDLIB.md).
- **The figures of the [assembler](ASSEMBLER.md#evidence).** They include 2,082 files of other projects. The table of all instructions with their fields is part of the comparison here.
- **Points of elliptic curves** from the collections of other projects. `TestM1Proofs` needs them and does not run. The contract is built and its programs are compared.
