# From PuyaPy to tealgo-py

`tealgo-py` builds a contract written in [Algorand Python](https://algorandfoundation.github.io/puya/) into the same interface and the same behavior as PuyaPy 5.10.1. It is one program and needs no Python. The source stays Python, in most projects without a change. The bytes of the program are other ones, so a contract has a new hash, and it is one more thing to test before you use it. Nobody outside of the project has audited the compiler.

In short, for people and agents:

1. [Build](#build) the contract with both compilers.
2. If the build is refused, [change the source](#what-is-refused) as the message says. PuyaPy takes the changed source too.
3. [Compare the interfaces](#compare-the-interface). They must be equal.
4. [Run the same tests](#compare-the-behavior) on both programs.
5. Look at [what can differ](#what-can-differ), the size and the costs.

## Build

You need Go 1.27 and a clone of this repository, see [Install](../README.md).

```sh
go build -C "$REPO/algopy" -o ~/.local/bin/ ./tealgo-py
go build -C "$REPO/kit" -o ~/.local/bin/ ./cmd/tealgokit
```

The example is this file, `contracts/tally.py`:

```python
from algopy import ARC4Contract, BoxMap, GlobalState, String, Txn, UInt64, arc4


class Vote(arc4.Struct):
    count: arc4.UInt64
    last: arc4.Address


class Tally(ARC4Contract):
    def __init__(self) -> None:
        self.votes = GlobalState(UInt64(0), description="All votes")
        self.names = BoxMap(String, Vote, key_prefix="n")

    @arc4.abimethod
    def vote(self, name: String, weight: UInt64) -> UInt64:
        """Adds votes for a name.

        Args:
            name: Whom the votes are for
            weight: How many votes, at most ten

        Returns:
            All votes of this name
        """
        assert weight <= 10, "too many votes"
        count = weight
        if name in self.names:
            count += self.names[name].count.as_uint64()
        self.names[name] = Vote(arc4.UInt64(count), arc4.Address(Txn.sender))
        self.votes.value += weight
        return count
```

```sh
tealgo-py build -avm 13 -o out contracts/tally.py                         # one file
tealgokit compile python --target-avm-version 13 --out-dir new contracts  # all below a directory
```

The first command writes `out/Tally`, the second `contracts/new/Tally`. Both have the same files. Each contract class and each `@logicsig` of a file gets a directory. [`tealgokit`](KIT.md#build) also builds the project of an `.algokit.toml`, replaces old builds and makes [clients](KIT.md#typed-clients). In a build step of AlgoKit put `tealgokit compile python` in the place of `algokit compile py`.

| PuyaPy | tealgo-py | tealgokit compile python |
|---|---|---|
| `--out-dir DIR`, seen from the file | `-o DIR`, a new directory | `--out-dir DIR`, seen from the path that you name |
| `--target-avm-version 13` | `-avm 13` | `--target-avm-version 13` |
| `-O 0` | `-O 0` | `-O 0` |
| `-T NAME=VALUE` | `-T NAME=VALUE` | `-T NAME=VALUE` |
| `--output-bytecode`, `--output-arc56`, `--output-source-map` | always | always |
| `--output-client` | `tealgo-py client -o FILE contract.arc56.json` | |

**The version is not that of PuyaPy.** PuyaPy builds for AVM 11 if nothing is said, `tealgo-py` for AVM 14. MainNet and TestNet do not run AVM 14 yet, so give 13.

Not needed: a virtual environment, `algopy` as a package, mypy. The types are checked while building, but not every rule of mypy. Keep mypy in your editor and in your CI if you use it.

### The files

| tealgo-py | PuyaPy | In it |
|---|---|---|
| `approval.teal`, `clear.teal` | `Tally.approval.teal`, `Tally.clear.teal` | |
| `approval.bin`, `clear.bin` | the same with `--output-bytecode` | |
| `contract.arc56.json` | `Tally.arc56.json` | The interface. The programs and the messages of failures are in the other files |
| `Tally.arc56.json`, beside the directory, only from `tealgokit` | `Tally.arc56.json` | The interface with both, for AlgoKit and client generators |
| `approval.map.json`, `clear.map.json` | `Tally.approval.puya.map` | [Source map](BUILD.md#source-maps) with a row for each instruction, its place in the source and the message if it fails. Not the format of PuyaPy |
| `manifest.json` | | [Sizes, storage, highest costs and digests](BUILD.md) |

Nothing writes ARC-32 or maps for a debugger.

## What works

The whole language of PuyaPy 5.10.1: contracts with and without a router, base classes, all storage, all of `arc4` and `op`, typed calls and inner groups, programs inside of others, events, signature programs, templates and sources of several files. The option `autosalt` changes nothing, because our signature programs are always off the curve. As in PuyaPy since 5.10, `compile_contract` gives four pages for each program. A source from before that takes two needs the other two names as well.

## What is refused

Nothing is left out in silence. What cannot be built is an error with file, line and column, and nothing is written. These are the refusals that PuyaPy does not have, with a way around:

| Refused | Write | Why |
|---|---|---|
| `rows = self.rows.value.copy()` | `row = self.rows.value[i].copy()` | A box of more than 4,096 bytes does not fit into a value. Read and write its parts |
| `self.flags.value.append(True)` | `flags = self.flags.value.copy(); flags.append(True); self.flags.value = flags.copy()` | PuyaPy adds a byte to an `Array[bool]` in a box where it later reads bits |
| `a[i] = i = v` | `i = v; a[v] = v` | The order of the targets is another one in PuyaPy than in Python |
| `assert a in (b, (a := v))` | `old = a; a = v; assert old in (b, a)` | PuyaPy reads `a` after it has changed |
| `log(a, sep=take())` | `sep = take(); log(a, sep=sep)` | So is the order in which `sep` is computed |
| `arc4.emit("Paid(account)", who)` | `arc4.emit("Paid(address)", who)` | An event has no type `account`, and no reader would find it |
| `first, second = second, first` | `third = first; first = second; second = third` | With inner transactions both names get the same one in PuyaPy |
| `assert self.keep(pair.items) == v` | `assert self.keep(pair.items.copy()) == v` | The method changes a part of `pair`. Whether the change is kept depends on the optimizer of PuyaPy |
| `case True:` for a `UInt64` or an `arc4` number | `case 1:` | A truth is no number |
| `NAME = b"%s" % b"a"`, `"{:{}}".format("a", 5)`, `"a".encode("ascii")` in a module | `NAME = b"a"`, `"{:5}".format("a")`, `"a".encode()` | These forms of a constant are not built. `encode` has only UTF-8 |

And these need another command, not another source:

- **A template without a value.** Give all with `-T`. PuyaPy can leave a placeholder in its TEAL text, `tealgo-py` always writes a final program.
- **`avm_version=11`** in the source. Give `-avm 13`. There are no builds for versions before 13.

A message that says "not supported yet" is a gap that we do not know. Please report it with the smallest source that shows it.

### Limits of a source

A source has these limits. An error names the line.

| What | Limit |
|---|---|
| One text or number | 1 MiB |
| All that the constants of a source compute, together | 16 MiB |
| An `int` that becomes decimal text | 4,300 digits, as in Python |
| Brackets, operators, choices and blocks inside of each other | 1,000. For a sum, PuyaPy ends between 160 and 190 with a `RecursionError` |
| Values inside of one type, where an array counts as one | 4,096 |
| Source | 1 MiB |

## Compare the interface

Build with PuyaPy, for example with [uv](https://docs.astral.sh/uv). It reads some types differently with Python 3.13, so name 3.12.

```sh
uvx --python 3.12 --from puyapy==5.10.1 puyapy contracts/tally.py --output-bytecode --out-dir old
```

```sh
same='del(.source, .byteCode, .sourceInfo, .compilerInfo)'
diff <(jq -S "$same" contracts/old/Tally.arc56.json) <(jq -S "$same" contracts/new/Tally.arc56.json)
```

It prints nothing if methods, records, storage, events, defaults and descriptions are the same. Then the clients that you have work with both programs.

## Compare the behavior

Run the tests of your project twice, the second time with our `Tally.arc56.json`. Tests that run the contract in Python, with `algorand-python-testing`, see neither program and show nothing here. If you have none on a network, start with this, `test_tally.py`. It makes each call to both applications and wants the same answer:

```python
import json

import algokit_utils as ak
import pytest

algorand = ak.AlgorandClient.from_environment()  # or LocalNet
algorand.set_default_validity_window(1000)
owner = algorand.account.dispenser_from_environment().address


@pytest.fixture(scope="module")
def apps() -> list[ak.AppClient]:
    clients = []
    for build in ("old", "new"):
        with open(f"contracts/{build}/Tally.arc56.json") as file:
            spec = json.load(file)
        spec.pop("source", None)  # so that failures look the same
        factory = algorand.client.get_app_factory(app_spec=json.dumps(spec), default_sender=owner)
        app, _ = factory.send.bare.create()
        algorand.send.payment(ak.PaymentParams(sender=owner, receiver=app.app_address, amount=ak.AlgoAmount(algo=1)))
        clients.append(app)
    return clients


def call(app: ak.AppClient, method: str, *args: object) -> object:
    """The result of a call or the message of its failure, and the state after it."""
    try:
        result = app.send.call(ak.AppClientMethodCallParams(method=method, args=list(args))).abi_return
    except Exception as error:
        result = str(error).rsplit(": ", 1)[-1]
    boxes = {name.name_raw: app.get_box_value(name.name_raw) for name in app.get_box_names()}
    return result, {key: value.value for key, value in app.get_global_state().items()}, boxes


@pytest.mark.parametrize("args", [("ann", 10), ("ann", 11), ("ben", 0), ("", 7), ("ann", 2**64 - 1)])
def test_vote(apps: list[ak.AppClient], args: tuple[str, int]) -> None:
    old, new = (call(app, "vote", *args) for app in apps)
    assert old == new
```

```sh
uv run --no-project --python 3.12 --with algokit-utils==4.2.3 --with pytest==9.2.0 pytest -q test_tally.py
```

It uses the network of `ALGOD_SERVER`, `ALGOD_PORT` and `ALGOD_TOKEN` with the account of `DISPENSER_MNEMONIC`, or else the LocalNet that `tealgokit localnet start` or `algokit localnet start` runs.

**Failures in your tests.** With our file the AlgoKit libraries raise a plain exception with the message of the assertion, because the file has no TEAL source to show. With that of PuyaPy it is a `LogicError`. `pytest.raises(Exception, match="too many votes")` fits both.

Go through every method, each refusal that you count on, and amounts at their limits.

## What can differ

Both programs were compared with random calls of the examples and test cases of PuyaPy and of public contracts. These differences remain. The first group is where the program of PuyaPy does something else than its own program without the optimizer, or something else than Python:

- **A read behind the end** of an array of arrays or strings that fills a box fails. PuyaPy reads other bytes of the box.
- **`self.box.value.pop().x`** gives a field of what was taken off. PuyaPy reads the box after the `pop`.
- **`pop` of the last element** of an array of strings works. In PuyaPy it fails in many programs, for example if they also add to such an array.
- **`self.box.value.x = a + b`** for an array `x` stores `a + b`. PuyaPy appends `b` to what is there.
- **Several changes of one value in a box** in one method are all done, in their order. PuyaPy sometimes leaves another value.
- **`op.Scratch` with a computed slot** fails for a slot that `scratch_slots` does not have.
- **A `bool` argument** with more than its first bit set, which no client sends, comes back as a correct `bool`.
- **A call that can fail, of a function whose result nobody uses,** goes away if the function has no other effect.

**Size and costs.** The programs are often larger, those with nested arrays much more, and each call uses another budget. For AVM 13 and less a program has at most 8 KB. The manifest has the [highest cost](BUILD.md#resources) of each method. Look at it before a call that needs `ensure_budget` or that shares its budget with others.

**Deposits.** An application locks 100,000 microalgos for each page of 2 KB after the first. With another number of pages, a contract that creates applications locks another amount. If it reads its `min_balance` before and after and pays out the rest, it pays another amount too.

## Limits

- **An application that runs** can get our program by an update, if it has a method for that. The storage is the same byte for byte, which the comparison checks after each call. The update of a real application was not tried, so do it on a network for tests first.
- **Signature programs** get another address, because their bytes are other ones. The compiler does not look for a missing check of the fee, of `rekey_to` or of `close_remainder_to`.
- **[`vet`](VET.md)**, the search for common mistakes, only reads TealGo.
- **PuyaPy is the reference.** Where this page and PuyaPy 5.10.1 disagree without a word here, it is a mistake of ours. Please report it.
