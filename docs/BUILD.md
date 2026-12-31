# Building a contract

`tealgo build -o DIR contract.go` compiles one source into an approval and a clear program, or into one [signature program](TealGo.md#signature-programs). It needs no network and no node. This page describes its options and its files.

```sh
go build -o tealgo ./cmd/tealgo
./tealgo build -o out m1/testdata/counter.go
```

`DIR` must not exist. It appears complete or not at all. The options and the source can stand in any order:

| Option | Meaning |
|---|---|
| `-D NAME=VALUE` | Value of a [template](TealGo.md#template-variables), once for each |
| `-avm 13` or `-avm 14` | [Program version](#targets), 14 by default |
| `-O 0` or `-O 1` | Without or with the [optimizer](#optimizer), 1 by default |
| `-debug` | Also writes [maps for the AVM debugger](#maps-for-the-avm-debugger) |
| `-lookup auto`, `cheap` or `match` | How the program [finds the method](#method-lookup), `auto` by default |

[What stays](TealGo.md#what-stays) tells for which parts of the output the changelog names each change.

| File | Contents |
|---|---|
| `approval.bin`, `clear.bin` | Raw programs, ready to deploy |
| `approval.teal`, `clear.teal` | Listings with salting and the assembler's type hints switched off. They assemble to the same bytes |
| `approval.map.json`, `clear.map.json` | One row per instruction, see [source maps](#source-maps) |
| `contract.arc56.json` | [Interface](#interface) for clients and explorers, following ARC-56 |
| `manifest.json` | Target with program version and consensus profile, SHA-256 of the instruction table with its prices, `"optimize": 0` if the optimizer was off, `"fallback"` with the reason if the build [left it out itself](#if-the-optimizer-is-wrong), `"lookup"` if it is not `auto`, assembled sizes, the program pages that both programs need together, the scratch slots that the source names, schema with inferred minimum and reservation, storage keys, routes, proven [resource bounds](#resources), file digests |

A signature program has `program.bin`, `program.teal`, `program.map.json` and the manifest. If it has [values after the build](TealGo.md#values-after-the-build), `program.unfilled` stands in place of `program.bin`. For typed clients and tests in Go see [Clients and contract tests](CLIENTS.md).

## Optimizer

A build runs the optimizer unless it has the option `-O 0`. It first makes the direct translation, which alone decides whether a program is accepted, then tries smaller variants and keeps the smallest. Bytes come first: a variant with fewer bytes wins even if it costs a few units more. The one exception is the [method lookup](#method-lookup), where a few bytes save many units.

`-O 0` writes the direct translation. Its listing follows the source statement by statement, with values in scratch slots and constants in place. It takes about 40 percent more bytes. Both levels accept the same programs with the same errors, except that a program can be too large for its pages without the optimizer.

### If the optimizer is wrong

Before anything is written, the compiler proves that the program does the same as the source says. If that proof fails for an optimized program, the optimizer made a mistake. The build then writes the direct translation of that program, as with `-O 0`, also if `-O 1` was given. It has to pass the same proof and all other checks, so nothing without a proof is written. It shows in two places:

- A note on standard error with the name of the source and the reason. **Please report it with the source.** With `--strict` the note is there too, but [nothing is written](#common-mistakes) and the exit code is 1.
- `"optimize": 0` and `"fallback"` with the same reason in `manifest.json`. An embedded program has its own row there.

The program does the same, takes more bytes and units and has another digest, so a signature program has another address than after a repair. If the direct translation does not fit its pages or fails a check too, the build is refused with that error and the first reason. A crash of the compiler is not caught.

With `TEALGO_FALLBACK=refuse` in the environment the build is refused instead. The tests and scripts of this repository set it, so that a mistake of the optimizer never passes there.

Operations that can fail, that touch state or that observe something changeable stay in place, in order and on the same values, and a failure keeps its source position. Only the operations listed in [avm.Pure](../compiler/avm/table.go) may be dropped, repeated or moved. `global.OpcodeBudget` is not in the list, so every read stays where the source has it. The number it returns does change, because the program costs less. Before the compiler writes a file it proves that the optimized program does the same as the direct translation. If the proof fails, the build [writes the direct translation](#if-the-optimizer-is-wrong). It fails with E_VERIFY only if that one has no proof either.

For a [value after the build](TealGo.md#values-after-the-build) the proof shows that the program does what the source says whatever bytes the value has, and the compiler checks apart from it that filling in changes these bytes alone.

### Method lookup

On AVM 14 a `match` costs one unit and two more for each label. The optimizer can put a cheaper step in front of it: it takes one byte of the selector, divides it by a small number and jumps through a table by the rest, or tests one bit. Each entry of the table compares only the few selectors that are left.

| `-lookup` | What it does |
|---|---|
| `auto` | Takes the cheaper lookup where it adds at most two bytes for each unit that a call saves, on average over the methods. It never needs another program page, never makes a method dearer, and tries a smaller form if the best one does not fit |
| `cheap` | Takes it wherever the average method gains and none loses, also in small contracts. Only the declared pages limit it, so a build can fail with E_SIZE. Needs `-O 1` |
| `match` | Keeps one `match` for all methods |

`cheap` can be a poor trade. For the [price oracle](examples/testdata/oracle.go) with six routes it adds 36 bytes to 330 and saves 0.8 units in an average call. Use it where cost matters more than size, and compare both builds. On AVM 13 a `match` has one price for any number of labels. There the option changes nothing.

The lookup works on every `switch` over the first argument, so manual routers have it too. A selector that no method has, a short one, a long one and a missing one behave as with one `match`: same outcome, same position in the source.

A program that another contract [embeds](TealGo.md#programs-of-other-contracts) gets the lookup of the outer build. So its bytes, its digest and the size of the outer program can change with this option and with a new version of the compiler. If something outside compares that digest, `-lookup match` keeps the bytes that one `match` gives.

## Targets

`-avm 13` targets consensus v43. The default, `-avm 14`, uses the pinned node’s experimental Future protocol. Check the target network before deployment. The compiler prints the following reminder on stderr even for a successful AVM 14 build. It does not query a live network.

```
note: MainNet and TestNet do not accept AVM 14 yet, use -avm 13 for them
```

Everything about a target comes from [one table](../compiler/avm/v13.tsv) for each version with instructions, fields, encodings, prices and modes. Listing, binaries, resource bounds and manifest follow it.

**A source has one meaning.** If it builds for both versions, both programs do the same, except for what depends on the opcode budget and for the logs of a call that fails (see large numbers below). What AVM 13 cannot do is refused with `E_TARGET` at its place in the source, never replaced by a trap.

```
work.go:13:12: E_TARGET: sumhash512 is not in AVM 13
numbers.go:24:12: E_TARGET: an operand of b+ can have 4094 bytes, AVM 13 takes 64: assert its length before, or use another type
```

| Not for AVM 13 | Why |
|---|---|
| `ModExp` and `VerifyRSA512` to `VerifyRSA4096` | It has no `bmodexp` |
| `VerifyFalcon(FalconDet512, ...)` | Its `falcon_verify` takes only keys of Falcon-1024. `FalconDet1024` builds for both |
| `Hash(sumhash512, ...)` | No such instruction. The other hashes build for both |
| `Big` numbers of more than 64 bytes | Its byte math traps on longer operands. Refused unless every operand is proven to fit |

**Large numbers on AVM 13.** The [resource analysis](#resources) follows the lengths on every path. It accepts an operation of `Big` numbers if no operand can have more than 64 bytes. Fixed-width integers always fit, and so does the product of two `uint256`. A longer operand is accepted too if the program fails for it later on every path that could succeed, because then both versions fail. AVM 13 only fails earlier, so the place and the message can differ, and the logs of the failed call end earlier: AVM 14 can still write some before it fails, also the code of a [logged error](TealGo.md#errors-that-log-their-code). For other values there are three ways:

- Assert the length first: `Assert(len(x) <= 64)`.
- Bring a result back with `Narrow[uint256](...)` before the next product.
- Use the `Legacy` type, which traps above 64 bytes on both versions.

`Narrow` itself needs an operand of at most 64 bytes there, unless that is a result of byte math.

## Source maps

The rows of a map are ordered by program counter and cover the program after its version byte without gaps.

| Key | Meaning |
|---|---|
| `pc` | First program counter and the one after the instruction |
| `line` | Line in the listing |
| `start`, `end` | Byte range in the source. With [imports](TealGo.md#packages-in-the-output) the range counts through all files, and `imports` next to `instructions` tells where each file starts |
| `origin` | Number shared by all instructions of one operation |
| `message` | Text of a failing assertion |
| `synthetic` | Role of code without a statement of its own, such as `dispatch`. Its range is the package clause. The range of `parameters` is empty |
| `argument` | Range of the parameter, such as `deposit pay`, that the instruction reads and checks before the body of the method runs |
| `places` | All ranges that lead to the block of a [logged error](TealGo.md#errors-that-log-their-code), as pairs of `start` and `end` in the order of the source. Only if there are several. `start` and `end` have the first one |
| `log` | At a jump to such a block: the text that it logs |

An assertion that the optimizer removed keeps its message in a row without `pc` and `line` after all others. Its `start` and `end` give the place in the source. If only a part of a condition was removed, the message stays at the code that is left.

**A logged error has one block for all its places.** Its rows have the role `logged error`. Its `log` and its `err`, where the call can stop, carry the message of the error. The jump has the place of its own assertion, no message and `log`. If several errors share `ERR:`, the rows of that routine have the places of all of them and no message, because the call cannot stop there.

**Shared code has the place of its first use.** The check of a stored or received record or array is one routine for each type, and so are `Join`, `EnsureBudget` and parts of `append`. A map goes from a program counter to one place, and the counter inside such a routine is the same for every caller, so a map cannot name the caller. All rows of the routine have the place of the first use that the compiler met. That is the package clause if a method takes an argument of the type, since the router decodes it. `synthetic` marks these rows, with `decode` for a check. If a routine has one use, the place is right. Otherwise look for the caller in the trace of a simulation: it is the last `callsub` to the routine before the failure.

### Maps for the AVM debugger

`-debug` adds files for the [AlgoKit AVM Debugger](EDITOR.md#debugging). All other files keep their bytes.

| File | Contents |
|---|---|
| `approval.tealgo.map`, `clear.tealgo.map`, or `program.tealgo.map` | Source map of version 3 with one group for each program counter, and `pc_events` with the operation, calls and returns |
| `sources.avm.json` | Which map belongs to which program, by the SHA-512/256 of its bytes |
| `stdlib/_src/*.go` | Copies of the [standard packages](STDLIB.md) that the contract uses, because they exist only inside the compiler |

Programs that the contract [embeds](TealGo.md#programs-of-other-contracts) get maps too. The paths in a map are relative, so it is right only while the build and the source stay in their places.

These maps say less than ours. They have lines, not ranges, and an instruction of a shared routine has no place at all if the routine has several uses. The rows of a logged error with several places name them in the text of `log` and `err`.

## Resources

Each route in the manifest has `resources`, the most that one call of it can use. `resources.approval` and `resources.clear` at the top hold for any call. A [signature program](TealGo.md#signature-programs) has one `resources`.

```json
"resources": {
  "cost": 1184, "costBeforeCall": 761, "calls": 2, "stack": 34, "scratch": 16, "inner": 6,
  "accounts": {"unknown": [[9266, 9278]]},
  "boxes": {"count": 4, "names": ["6669786564"], "prefixes": ["6e3a"], "written": 52, "read": {"unknown": "the size of existing boxes"}}
}
```

| Key | Meaning |
|---|---|
| `cost` | Opcode cost from the start of the program to the end of the route, without the cost of called applications |
| `calls` | Application calls that supply this budget at 700 units each, the call itself included. Budget that inner calls add is not counted |
| `transactions` | The same for a signature program, at 20,000 units each |
| `costBeforeCall` | Cost up to the first submission that certainly calls an application. That submission adds 700 units. The key exists only if the route may call one |
| `stack`, `scratch` | Greatest stack depth and number of scratch slots |
| `logs`, `logBytes` | Log instructions and the bytes in them, results included. The node allows 32 and 1,024 |
| `inner` | Inner transactions |
| `accounts`, `assets`, `applications` | What the route refers to: `constant` values, and in `unknown` the source ranges that use a value known only at run time. The sender, the application itself and entries of the call's own reference lists are left out |
| `boxes` | `names` and `prefixes` in hex, `unknown` source ranges with neither. `count` is a bound on the distinct boxes, `written` on the bytes that count against the write quota. `read` is never known, because it depends on boxes that exist |
| `otherBoxes` | The same for boxes of other applications, with those `applications` as above. It also counts raw uses with the application's own ID. Both kinds share the quotas, so add the two values of `written` |
| `settings` | Access settings that the route can change |

A key without anything to say is left out. A bound that cannot be proven is `{"unknown": reason, "at": [start, end]}` with the source range, never an estimate. A bound can be too high, but not too low.

The analysis reads the finished instructions and knows nothing about the optimizer.

- It follows every path that the call can take. A route assumes its selector, action and creation phase, so it works for a manual router too. If a declared wire route does not fit the code, the bound is that of the failing path.
- It tracks ranges of words, lengths and leading bytes. An assertion such as `Assert(len(data) <= 64)` makes everything behind it cheaper. A length without a limit counts as 4,096 bytes, also for an argument: a call can pay a surcharge for up to 16,384 bytes of arguments, and one of them can fill a whole value.
- The compiler passes on one fact, the bound of each loop. Every turn counts as the dearest one.
- The loops of `Contains` and `Join` count a word down. Their bound is also the highest value of that word at the start of the loop, so it follows the length of the operand.

- A loop that ends at run time and has an index passes on less: its first test compares an index, which rises by a constant in each turn, with a limit. The analysis finds the highest value of that limit and the lowest one of the index itself, for example from `Assert(n <= 50)` or `Assert(len(rows) <= 50)`. The turns are the difference divided by the step, rounded up. If it finds none, or if the loop has no index, the bound is `{"unknown": "a loop without a known bound", "at": [start, end]}` with the head of the loop. Nothing in the source can claim a bound that the program does not enforce.

- The price list of each target comes from the pinned go-algorand through the generator of the [instruction table](AVM14.md).
- Two conditions that exclude each other in separate statements are not connected. A helper is followed once for each different state of its callers, up to 64 of them. What a caller keeps and the helper can neither use nor learn about does not count.
- `EnsureBudget` counts as many turns as a whole group can have inner transactions, which is 256. The real number depends on the budget that is left.
- `ValidUTF8`, dynamic arrays with dynamic elements and `ModExp` on values without a limit have bounds far above any real call. Assert a length first.

More than 1,000 stack entries or 256 scratch slots fail the build with E_STACK. The node has no limit on the depth of subroutines. Its limit of eight is for applications that call each other.

## Interface

`contract.arc56.json` follows [ARC-56](https://github.com/algorandfoundation/ARCs/blob/9a42d07c6cd6dc4678e46bc336bb1fe450610f4a/ARCs/arc-0056.md). It lists the methods with their arguments, results and actions, the bare actions, the reserved schema, each storage descriptor and the records that methods use. The contract takes its name from the package.

- A Go doc comment above the package clause, a method or a storage descriptor becomes its `desc`. Directives are left out. Comments never change a program. ARC-56 has no place for the comment of a record.
- ARC-56 names a record only as a whole argument or result or as a field. Inside an array or several results it is a plain tuple. The same holds for a record named like an ARC-56 type, such as `AVMBytes`.
- A storage key counts as `AVMString` if it is printable text, otherwise as `AVMBytes`.
- Methods and stored state have a small first letter: `Deposit` is `deposit`, and `var Total` is `total`. `name=` in a [directive](TealGo.md#method-names) gives a method another name.
- `readonly` appears only on methods that promise it.
- `arcs` lists 22 if a method is readonly and 28 if the programs can log an event.
- `events` lists what [`Emit`](TealGo.md#events) can log, for the contract and for each method. Bytes passed to `Log` are not listed.
- `templateVariables` gives the type and value of each [template](TealGo.md#templates-in-the-manifest) in this build. The values are already in the programs, so the listings have no `TMPL_` names to replace.
- The file has no programs, source positions or compiler information, because ARC-56 only allows `algod` and `puya` as compilers. A client generated from it can call an application but not create one. `tealgo clientspec` prints a [merged file](CLIENTS.md#typed-clients) for generators that adds the programs and messages.

The manifest holds what ARC-56 cannot say.

| Manifest key | Meaning |
|---|---|
| `arc56.partial` | Parts of the interface that may be incomplete. `routes`: a manual router can accept more than it declares. `global`, `local`: the programs use a key that is computed or has no descriptor. `box`: they use raw box operations, or a descriptor with `other`. Operations that name an application count unless its ID is a constant, because any other ID can be the application's own. `OtherGlobal` and `OtherLocal` count only for `app.ID` and zero: nothing but the application writes its state, and each such write counts. Boxes that other members of the family put here are not counted, see `settings` under `access` |
| `imports` | Name, package, digest and start position of each file that the contract [imports](TealGo.md#shared-packages), absent without imports. `package` in a storage slot names the one that declares it |
| `errors` | Name and message of each [declared error](TealGo.md#named-errors), used or not, sorted by name. `log` is the text that it [logs](TealGo.md#errors-that-log-their-code), if it does. `package` names the shared package that declares it. The key is absent if there are none |
| `access` | Instructions that use boxes of other applications, as `reads` and `writes`, and the access `settings` that the programs change. The key is absent if there are none |
| `other` in a slot | The descriptor is used only for boxes of other applications. ARC-56 does not list it |
| `foreignArrays` in a route | The separate reference lists that the method reads. It does not work with an [access list](ACCESS-LISTS.md) |
| `uncheckedCaller` in a route | What the method changes [although nothing in it tests who calls](#methods-open-to-everybody) |
| `uncheckedInputs` in a route | Positions of `Raw` arguments, from zero |
| `uncheckedResult` in a route | The result is `Raw` |
| `trailing` in a route | Extra arguments are accepted |
| `unverified` in a route | Declared by a manual router and not confirmed by a replay. A missing `trailing` then says nothing, and neither does `readonly` in ARC-56, because such a declaration has no place for them |

A manual router describes only its wire declarations, without argument names. If it has none, there is no `contract.arc56.json`.

## Packages of other repositories

A contract can import a package of another repository by its path there. `tealgo get` first copies a fixed version of it into the module of the contract and writes down its digest. A build then needs no network and gives the same bytes everywhere.

```sh
echo 'module example.com/shop' >go.mod      # if there is none yet
tealgo get tealgo.dev/x/ratelimit           # the latest version, or a fixed one with @v0.1.0
```

The contract then has `import "tealgo.dev/x/ratelimit"`. Commit both things that it makes beside `go.mod`:

- **`_tealgo`** has the copies, `_tealgo/<import path>/`: the sources without tests, the README and every license and notice from the package up to the root of its repository. The compiler looks for packages of others only there. The go command passes over a directory whose name starts with `_`, and so do `go vet ./...` and gopls. For [the contract itself](TealGo.md#where-packages-are) nothing changes there. The [language server](EDITOR.md) of TealGo leads into the copies.
- **`tealgo.sum`** has the form of a `go.sum`. One line for each repository has the digest of all its files, the same as in Go. One line for each package has the digest of the copy. A build needs both lines, and both name the same version.

```
tealgo.dev/x v0.1.0 h1:udr8rF83XqNkn+i0VlfTujFRqyx++zcgMFu+3u6yWI0=
tealgo.dev/x v0.1.0/ratelimit h1:qFZ0xK4MPXpLDLDZotd2P/J3et30MiKCP0aEnVo3X40=
```

| Command | What it does |
|---|---|
| `tealgo get PACKAGE@v1.2.3` | Copies that version, or changes to it. All copies of that repository move with it |
| `tealgo get PACKAGE` or `@latest` | The newest version that is no release candidate |
| `tealgo get PACKAGE@none` | Removes the copy. It is refused while another copy imports the package |
| `tealgo get -list` | Shows all copies as `ok`, `changed` or `missing`, without a network. Exits with 1 unless all are ok |
| `tealgo get -from MODULE=REPOSITORY PACKAGE` | Takes a module from another place: an address with https or ssh, or a directory with a git repository, such as `-from tealgo.dev/x=../tealgo-x` |

**Without a `go.mod`** in the directory or above, get stops and says how to make one. It has to know where the copies belong. One line is enough, and Go does not have to be installed. git does.

**Do not change a copy.** `tealgo build` compares each copy that it uses with `tealgo.sum` before it reads it as a source. If one byte differs, also in a license, the build fails at the import and names the command that gets the version again. That command discards your change. To change a package for good, put it into a directory of your own and import it by the path of your module.

**Other packages that it needs** come along. From the same repository they have the same version. From another one they have the version that the `tealgo.sum` of that repository names. There is one version of each repository in a module. A newer one than needed is kept. With an older one get stops and tells which version to name, because no version changes that you did not name.

**Where a repository is.** A version is a tag such as `v1.2.3`. For github.com, gitlab.com, bitbucket.org and codeberg.org the first three parts of the import path are the address. `tealgo.dev/x` is in the repository `tealgo-x`. For everything else use `-from`, also in later calls. git fetches with the access that you have, so private repositories work if `git ls-remote` does. A module can also be in a directory with its own `go.mod`, with tags such as `ratelimit/v0.2.0`, and from `v2` on its path ends in `/v2`, both as in Go.

**What can go wrong**

- A tag that points to something else than before: get compares the digest and stops. This works only after the first get of a version.
- A version or repository that is gone: nothing changes for your builds, because the copy is there.
- A get that fails leaves the module as it was, also after Ctrl-C or SIGTERM.
- A get that was killed can leave a directory `_tealgo-get-…`. Builds with a half-changed tree fail at the digest. The next get in the module puts the old copies back or removes what is left, and says which.
- Two gets in one module: the second one waits for the first. While a get runs, `_tealgo.lock` is beside `go.mod`. If a killed get leaves that file, it locks nothing.
- A build during a get reads `tealgo.sum` once. It uses the packages of one time or fails at a digest.

**What get does not trust.** Nothing of a repository is executed. git gets no working tree, and only https, ssh and local directories are allowed, also behind a redirect. Links and names outside of the directory never get into the module. A copied file has at most 1 MiB, one get at most 1,000 files and 16 MiB. The digest tells that a package is what it was, not that it is good. Only the digest binds. The version beside it is what get wrote down: a build checks its form and its two lines, but cannot know which tag the files came from. Read the package as you read your contract.

**Limits.** A version needs a tag, a commit or a branch is not enough. A copied package cannot [embed a program](TealGo.md#programs-of-other-contracts), because that path would be a file of your module.

In `manifest.json` the row of such a file under `imports` also has the `module`, its `version` and the `digest` of the copy.

## Common mistakes

`tealgo build -o` prints the findings of the [static checks](VET.md) on standard error. They fail no build
and change no file. `tealgo vet contract.go` prints them together with hints, builds nothing and exits
with 1 if there are findings. `tealgo build --strict` does both in one step: it prints findings and hints, but none [on style](VET.md#style), and
with a finding it writes nothing and exits with 1. It does the same if a program, or one that it embeds, would be
written [without the optimizer after a failed proof](#if-the-optimizer-is-wrong), because its bytes differ, and a signature
program has another address. The files of a strict build are the same as without it.

### Methods open to everybody

`uncheckedCaller` lists the methods that change something although nothing in them tests who calls.
It is a hint and never fails a build. A swap or a public refresh belongs in the list, a method that
sets a price does not.

```sh
jq -r '.routes[] | select(.uncheckedCaller) | "\(.signature // "bare"): \(.uncheckedCaller | join(", "))"' out/manifest.json
```

A method is listed if it writes state, builds an inner transaction, changes who can use the boxes,
or updates or deletes the application. It is left out if an assertion or a subtraction, also in a
helper, uses a value that comes from one of these, or a branch that decides what is refused or changed:

- the sender of this or of another transaction in the group
- the calling application, by ID or address
- the result of a signature check
- what storage holds under a key made from one of them, such as the balance of the caller

Writes to the local state of the caller, or to a box whose key comes from the caller, do not count as
a change. Reading them is no test either, as long as nothing else depends on the result. Methods that only create the application and `readonly` methods are never listed.

**What it does not tell.** The compiler does not judge the test. `Assert(txn.Sender != Zero())`, or a
test on only one of several paths, takes a method off the list. A method that relies on something else
is listed, for example one that checks only the receiver of a payment, or a secret. A manual router has
no list. So an empty list is no proof that a contract checks its callers.
