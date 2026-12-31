# TealGo 0.9

Look up the rules for writing and compiling TealGo contracts. For a first application, follow the [guide](GUIDE.md) or try the [editable counter](../examples/golden/testdata/beginner/counter.go).

**Status: normative.** `tealgo build -o DIR contract.go` implements it. It fixes the meaning of a source and the least that a conforming compiler does. The [built-in index](INTRINSICS.md) defines the names, effects and diagnostics of the built-in operations, and the [AVM instruction appendix](AVM14.md) what becomes of each opcode. Every accepted program satisfies these rules at each optimization level.

A contract has two programs, approval and clear. A build produces both as deterministic AVM binaries with the TEAL that belongs to them. The language is defined over the experimental Future consensus profile of go-algorand `ea4fb39a870de590de6a06064944d6fdb0a04f05`, called GA here, which has AVM 14. `-avm 13` builds for consensus v43 of the same revision. References to the evaluator, the transaction rules and ARC-4 mean that revision and revision `9a42d07c6cd6dc4678e46bc336bb1fe450610f4a` of the ARCs. Building for Future says nothing about its activation on a network.

- [Source files](#source-files): [Declarations of a file](#declarations-of-a-file), [Worked example](#worked-example)
- [Directives and routes](#directives-and-routes): [Directives](#directives), [Method names](#method-names), [Generated dispatch](#generated-dispatch), [Wire types](#wire-types), [Arguments of a method](#arguments-of-a-method), [References and transactions](#references-and-transactions), [Raw arguments and results](#raw-arguments-and-results), [Results of a method](#results-of-a-method), [Manual dispatch](#manual-dispatch), [Standards](#standards), [Exceptions to the static checks](#exceptions-to-the-static-checks)
- [Types](#types): [Built-in types](#built-in-types), [Integer widths and fixed point](#integer-widths-and-fixed-point), [Fixed-point values](#fixed-point-values), [Declared types](#declared-types), [Short literals and named arrays](#short-literals-and-named-arrays), [Zero values](#zero-values)
- [Constants](#constants): [Constant declarations](#constant-declarations), [Constants in functions](#constants-in-functions), [Array lengths](#array-lengths), [Sizes, selectors and literals](#sizes-selectors-and-literals), [Template variables](#template-variables)
- [Expressions](#expressions): [Order and failure](#order-and-failure), [Arithmetic on every width](#arithmetic-on-every-width), [Wide and wrapping operations](#wide-and-wrapping-operations), [Big integers](#big-integers), [Bit operators on wide integers](#bit-operators-on-wide-integers), [Comparing records, arrays and text](#comparing-records-arrays-and-text), [Bytes and numbers](#bytes-and-numbers), [Text and characters](#text-and-characters), [Slices](#slices), [Growing arrays](#growing-arrays), [Searching and joining](#searching-and-joining), [Built-in functions of Go](#built-in-functions-of-go)
- [Statements](#statements): [Variables](#variables), [Assignment](#assignment), [Assignment with an operator](#assignment-with-an-operator), [Assigning to several elements](#assigning-to-several-elements), [if](#if), [switch](#switch), [Labels](#labels), [Loops](#loops), [Loops that end at run time](#loops-that-end-at-run-time), [Bounds](#bounds), [Loops with a start and a step](#loops-with-a-start-and-a-step), [Loops over bytes](#loops-over-bytes), [Loops without a name and blocks](#loops-without-a-name-and-blocks), [Ends of paths](#ends-of-paths), [Unused variables](#unused-variables)
- [Functions and methods](#functions-and-methods): [Private functions](#private-functions), [Transactions in private functions](#transactions-in-private-functions), [Methods](#methods), [Methods that change a variable](#methods-that-change-a-variable), [Generic functions](#generic-functions)
- [Storage](#storage): [Storage like variables and maps](#storage-like-variables-and-maps), [Global and local state](#global-and-local-state), [Schema](#schema), [Box maps](#box-maps), [Keyed state and single boxes](#keyed-state-and-single-boxes), [Explicit storage operations](#explicit-storage-operations), [Boxes of other applications](#boxes-of-other-applications)
- [Accounts and fields](#accounts-and-fields): [Fields](#fields), [Other transactions of the group](#other-transactions-of-the-group), [Ledger reads](#ledger-reads), [Scratch slots](#scratch-slots)
- [Calls and inner transactions](#calls-and-inner-transactions): [Inner transactions](#inner-transactions), [Transaction literals](#transaction-literals), [Typed calls](#typed-calls), [Programs of other contracts](#programs-of-other-contracts), [Explicit inner transactions](#explicit-inner-transactions), [Opcode budget](#opcode-budget)
- [Events and errors](#events-and-errors): [Assertions and logs](#assertions-and-logs), [Named errors](#named-errors), [Errors that log their code](#errors-that-log-their-code), [Events](#events)
- [Cryptography and data formats](#cryptography-and-data-formats): [Curves, proofs and field hashes](#curves-proofs-and-field-hashes), [Base64 and JSON](#base64-and-json)
- [Packages](#packages): [Shared packages](#shared-packages), [Where packages are](#where-packages-are), [What a package may contain](#what-a-package-may-contain), [Names of a package](#names-of-a-package), [Packages in the output](#packages-in-the-output)
- [Signature programs](#signature-programs): [Arguments of a signature](#arguments-of-a-signature), [Available operations](#available-operations), [Decisions about the account](#decisions-about-the-account), [Size and budget](#size-and-budget), [Files of a signature program](#files-of-a-signature-program), [Limits on the fee](#limits-on-the-fee)
- [Limits](#limits): [Rules of the ledger for a call](#rules-of-the-ledger-for-a-call), [Limits of the target](#limits-of-the-target), [Sizes of some forms](#sizes-of-some-forms), [Room for variables](#room-for-variables)
- [Build failures](#build-failures)
- [What stays](#what-stays)
- [Differences to Go](#differences-to-go)

## Source files

One UTF-8 `.go` file holds one application or one signature program. It can import [packages](#packages). The first directive of a file, in the comment before the `package` clause, says what it is.

| Directive | File |
|---|---|
| `//tealgo:app`, with the [options](#directives) `global=`, `local=`, `extra=`, `miss=` and `action=` | A contract |
| `//tealgo:package` | A part of a [shared package](#packages) |
| `//tealgo:lsig` | A [signature program](#signature-programs) |

**These directives name no version.** A file has the language of the compiler that builds it, so [keep that version](#what-stays) for a project. A file that names a version is E_DIRECTIVE. `tealgo fix FILE` rewrites a file that names version 2, the form of the preview, to that of today. `manifest.json` records the version of the language as `language`, now `0.9`.

The syntax is that of Go. A file must parse with the scanner and `go/parser.ParseFile` with comments of Go 1.27.1, revision `862c888e612ac346c7c4d99c9392bdfd265f33b0`. Then the rules of this page apply, and a form that is not on it is refused. A compiler built with another version of Go must accept the same set. A program runs with the values, failures and resources of the AVM. To run a Go translation on a computer is no reference for its behavior.

```go
//tealgo:app
package counter

var count = Global[uint64]("n")

//tealgo:bare create NoOp
func Create() { count = 0 }

//tealgo:method
func Add(delta uint64) uint64 {
	count += delta
	return count
}

//tealgo:clear
func Clear() bool { return true }
```

Everyone can call this counter. Its creation writes an integer. Adding one to the highest number fails before the write. A call with the selector `ff9a73d6` and the argument `0000000000000001` (hex), while the counter is 41, stores 42 and logs `151f7c75000000000000002a`. A call with one more argument fails. There is no route for an update, an opt-in or a deletion.

### Declarations of a file

- At the top level stand constants, types, [storage](#storage), [errors](#named-errors), [programs of other contracts](#programs-of-other-contracts) and functions with bodies. They hold for the whole file, in any order, and each name is declared once. Constants, types, variables and imports can stand in groups.
- There is no code that runs before an entry point, no ordinary variable of the package and no build tag. A function cannot have the name `init` or `main`.
- These names cannot be declared: the keywords of Go, `true false nil iota`, the operations `Assert Reject Trap Template`, the namespaces `global app avm itxn`, the storage constructors `Global Local BoxMap`, and the types `bool byte uint8 uint16 uint32 uint64 uint128 uint256 uint512 bytes string address biguint legacyuint cell Raw txn pay keyreg acfg axfer afrz appl account application asset`. A field of a record can have such a name. Names such as `uint24` and `ufixed64x6` are not on the list. `txn` is a type where a type stands and a namespace before a point.
- Every other built-in name gives way to a declaration of the source with that name, in packages too. So will every one that a later compiler adds. `avm.F` always means the built-in one, except for the storage constructors and `Program`. `avm` needs no import. The [index](INTRINSICS.md#name-resolution) has the rules. The names of fields, algorithms, curves and kinds of transactions are read only in their own places, and nothing hides them there.
- A built-in function of Go that this page does not name has no meaning.
- **No name hides another one.** A variable cannot have the name of a variable around it, or of a function, constant, type or variable of the package. The one exception is an [else if](#if).
- All code is checked, also a function that nothing calls. There are no cycles among functions, constants and types: E_CYCLE.
- Ordinary comments never change a program. The comment of a declaration can give its [description](BUILD.md#interface) in the ARC-56 file.

There are no closures, maps in memory, reflection, `defer`, `go`, `select`, `goto`, channels, recursion or inline TEAL. [Differences to Go](#differences-to-go) has the whole list.

### Worked example

The [price oracle](examples/testdata/oracle.go) is one complete contract. It has two integer slots for the price and the round, and two byte slots for the administrator and an optional successor. The administrator chooses each price. The limit of 10 percent holds for each round, so repeated changes add up. It is an example of the language with one trusted publisher.

| Input | Expected behavior |
|---|---|
| Alice creates at 125 in round 499 | Price 125, round 499, admin Alice, pending absent |
| Alice tries 138 in round 500 | Fails before any write. Integer division limits the change to 12 |
| Alice publishes 137 in round 500 | Stores 137 and 500. A second one in that round fails |
| Read `quote(uint64)(uint64,uint64)` with maxAge 2 in round 502 | Selector `4260b66b`, last log `151f7c75000000000000008900000000000001f4`. No writes |
| Repeat in round 503 | Fails before the log of the result |
| Alice nominates Bob and cancels | Bob's accept fails at the missing entry |
| Alice nominates Bob again and Bob accepts | Pending is gone, Bob can publish 124 and Alice can no longer write |

In `var pending = Global[address]("pending")` the brackets give the type and the text the key on the chain. In `Accept`, `nominee := pending` reads the entry, and a missing entry, one of another kind or one that has not 32 bytes fails the call. The assertion after it checks the caller before the control changes hands.

## Directives and routes

### Directives

These are all directives, in exactly this form. Brackets mark an optional part and a vertical bar separates the choices. One space stands between two words, and options keep the order shown. A directive takes a whole line in the comment right before its declaration. An unknown, repeated, detached, conflicting or misplaced `//tealgo:` line is E_DIRECTIVE. A comment with another prefix is an ordinary one.

```text
//tealgo:app [global=U,B] [local=U,B] [extra=N] [miss=trap|reject] [action=trap|reject]
//tealgo:implements NAMES
//tealgo:package
//tealgo:lsig
//tealgo:create [name=NAME]
//tealgo:method [name=NAME] [trailing=ignore] [readonly]
//tealgo:readonly [name=NAME] [trailing=ignore]
//tealgo:method PHASE ACTIONS [name=NAME] [trailing=ignore] [readonly]
//tealgo:bare PHASE ACTIONS
//tealgo:router
//tealgo:wire PHASE ACTIONS SIGNATURE
//tealgo:wire PHASE ACTIONS bare
//tealgo:clear
//tealgo:clear version-only
//tealgo:sign any|pay|keyreg|acfg|axfer|afrz|appl [allow=RISKS]
//tealgo:allow RULE "reason"
```

| Short form | Stands for |
|---|---|
| `//tealgo:create` | `//tealgo:method create NoOp` |
| `//tealgo:method` | `//tealgo:method call NoOp` |
| `//tealgo:readonly` | `//tealgo:method call NoOp readonly` |

- `global=U,B` and `local=U,B` reserve U integer slots and B byte slots, see [schema](#schema). `extra=N` reserves N extra program pages, zero without it, and the compiler never adds one by itself. All are decimal numbers without a sign and without zeros in front.
- PHASE is `create` if the application ID of the transaction is zero, otherwise `call`. ACTIONS is a list with commas and without spaces or repetitions from `NoOp`, `OptIn`, `CloseOut`, `UpdateApplication` and `DeleteApplication`. A creation allows `NoOp`, `OptIn` and `DeleteApplication`, for manual routes too. A creation with a deletion at once is a real operation. ClearState has a program of its own.
- `//tealgo:create` is a method with a selector, also without parameters. Of the options it takes only the name: write `//tealgo:method create NoOp name=x trailing=ignore` for more. A creation without arguments is `//tealgo:bare create NoOp`.
- An entry point has one directive. `method` directives of one function, and `bare` ones, can repeat for different phases and actions if their options are the same. A router can have `wire` lines. A contract has at least one entry point of the approval program and exactly one clear function.
- An entry point cannot be called from the source: E_ROUTE. It has parameters with names, none of them `_`, no `...` and no type parameters.

`//tealgo:clear` stands before a function without parameters that returns a bool. `//tealgo:clear version-only` stands before exactly `func Clear() {}` and makes a program of the single byte `0e` without an instruction. Its evaluation fails, because it leaves no result. The build fails where the ledger does not accept such a program. It is never replaced by one that returns a bool.

### Method names

What clients can call has a directive and a capital letter: methods, actions, the clear program and the function that a [signature program](#signature-programs) starts with. Every other function of a contract has a small first letter.

```go
//tealgo:method
func Deposit(payment pay) uint64 { return credit(payment.Amount) } // clients call deposit

//tealgo:method name=transfer_ownership
func HandOver(to address) { owner = to }

func credit(amount uint64) uint64 {
	total += amount
	return total
}
```

- **The name for clients is the same with a small first letter.** `Deposit` is `deposit` in the selector, the ARC-56 file and the manifest, and `Arc200_transfer` is `arc200_transfer`.
- `//tealgo:method` stands for `//tealgo:method call NoOp`, also with options behind it: `//tealgo:method name=x readonly`. `//tealgo:readonly name=x` is the same as that, and `//tealgo:create name=x` is `//tealgo:method create NoOp name=x`. The long form stays, and other actions need it: `//tealgo:method call NoOp,OptIn name=x`.
- `name=` gives any other name. `Transfer_ownership` without it and `TransferOwnership` with `name=transfer_ownership` both give `transfer_ownership`.
- A name that starts with two capitals, such as `IDOf`, needs `name=`, because it does not tell whether clients call `iDOf`, `idOf` or `IDOf`. Without it the build fails with E_ABI.
- A name for clients can start with underscores, such as `__postInit` of a Solidity contract. It needs `name=`, since no capital letter leads to it. The underscores belong to the selector.
- A capital letter without a directive is E_NAME, and so is a directive on a function with a small letter. The message has the name to write.
- The rule is for functions. The methods of a [type](#methods), constants, types, errors and variables can start with either letter.
- **Global and local state, maps and boxes** have the same rule in the ARC-56 file: `var Total = Global[uint64]("t")` is `total` there. The key on the chain is the text in quotes. A name that starts with two capitals stays as it is, and so do the names of records, events and fields.
- An [event](#events) has the name of its record. If a method has the same one, give the function another: `//tealgo:method name=transfer` with `func DoTransfer` next to `type Transfer struct`.
- In a [package](#names-of-a-package) a capital letter means that other files can use the name.

### Generated dispatch

A call without arguments goes to the `bare` function of its phase and action. Otherwise the first argument must be exactly one of the four-byte selectors.

- **Miss.** A call without arguments that no bare function takes, a first argument of another length and an unknown selector take the miss path.
- **Action.** A known selector with a phase or an action that its method does not have takes the action path.
- Both paths fail the call unless the app directive says otherwise: with `miss=reject` or `action=reject` the program returns false there. This never changes the check of arguments.
- Bare functions have no parameters and no results. Two bare functions for one phase and action, a repeated one, and two signatures with one selector are E_ROUTE. A signature belongs to one function for all its routes, and two methods cannot have one name for clients.

**Selectors.** A selector is the first four bytes of the SHA-512/256 of `name(inputs)result`, with the types of the [wire table](#wire-types), commas between them and no spaces. No result is `void`, one result its type and several a tuple. `getCurrentPrice()uint64` has `d1717fe5`. A name matches `_*[A-Za-z][A-Za-z0-9_]*` as a whole, so it has a letter. The same holds for `name=` and for [events](#events). [`Selector`](#sizes-selectors-and-literals) gives the four bytes when the program is compiled. A malformed signature is E_ABI, and letters keep their case.

**`readonly`** is a promise of the author for a call with NoOp to an existing application. The compiler checks it through all functions that the method calls: no write to state or boxes and no inner transaction, else E_READONLY. Reads, scratch slots and logs are allowed. A method without it is never marked by the compiler.

### Wire types

| Source | Type for clients and encoding |
|---|---|
| Unsigned integers from `uint8` to `uint512` | The same name, big-endian with the exact width |
| `ufixedNxM` | The same name, the integer behind it |
| `byte`, `[N]byte`, `bytes` | `byte`, `byte[N]`, `byte[]`. `bytes` is the only list of bytes that can grow. An array of fixed length has no count |
| `string` | `string`: a uint16 with the number of bytes, then the bytes. UTF-8 is assumed as in ARC-4 and not checked, see [`ValidUTF8`](#text-and-characters) |
| `address`, `bool` | `address` with 32 bytes, `bool` as a packed bit, see below |
| `[N]T`, `[]T` | `T[N]`, `T[]`, for each type here. `[32]uint8` is `uint8[32]`. N is 1 to 65,535 |
| A record | A tuple of its fields in their order, also for one field. The names are not in the encoding |
| A [declared type](#declared-types) | That of the type behind it |
| References and transactions | See [below](#references-and-transactions). They cannot be part of another type |

- A bool of its own is 0x80 or 0x00. Bools next to each other in a tuple or an array are packed, the highest bit first, and the rest of the byte is zero. A list starts with its number of elements as a big-endian uint16. The offsets of a tuple are big-endian uint16 values from the start of the tuple, or behind the count for the elements of a list.
- **Decoding is strict.** A value must be exactly the encoding that the compiler would write. Other padding, offsets, gaps, lengths or bytes at the end fail the call.
- A value and its encoding have at most 4,096 bytes. A record or an array whose encoding would be longer fails where it is made or changed. So `bytes` of 4,096 has no encoding, which would have two more. A type whose smallest encoding is longer is E_ABI, apart from a [box in parts](#large-boxes-and-parts).
- `Encode(x)` gives the encoding and `Decode[T](b)` reads one, for all types of this table but references and transactions.
- Empty tuples, arrays of length zero, `ufixed` with other numbers, integers whose width is no multiple of 8, and all other types of ARC-4 are E_ABI in a signature.

### Arguments of a method

After the routing the program checks the number of arguments. Then it reads the parameters in the order of the source, before the body runs. A missing one, one too many or one that is malformed fails the call.

- `trailing=ignore` accepts more arguments than the method has and leaves them to `txn.ApplicationArgs`. It never excuses a missing one.
- Up to 15 parameters have an argument each behind the selector. From 16 on, the first 14 do and the rest is one tuple in argument 15, which is decoded when its first member is read. Transactions do not count here.
- Parameters are [wire types](#wire-types), `Raw`, references and transactions. Results are wire types, or one `Raw`.

### References and transactions

- `txn pay axfer appl acfg afrz keyreg` are transactions that stand right before the call in the group, in the order of the parameters with the earliest first. `txn` takes every type. A missing one or one of another type fails the call. More than 15 are E_ABI. A parameter reads its [fields](#fields): `payment.Amount`. **It proves the type and the place only.** Who sent it, to whom, how much, and what else it does is for the contract to check.
- `account`, `asset` and `application` are references of ARC-4: an index of one byte into the list of the call. Account 0 is the sender and application 0 the called application, or zero during the creation. The others count from 1, assets from 0. An index outside the list fails the call. `Account(ref)`, `AssetID(ref)` and `ApplicationID(ref)` give the address or the ID. Among more than 15 parameters a reference is a uint8 of the tuple.
- The access list of a transaction does not fill these lists. With it only account 0 and application 0 can be used, and a transaction cannot have both. Take addresses and IDs for the other resources.
- A transaction can be [passed to a private function](#transactions-in-private-functions). Apart from that, a reference, a transaction and a `Raw` parameter cannot be assigned, stored, returned or passed to a function, and are no part of another type.

### Raw arguments and results

`Raw[T]` has the type T in the signature and is the argument exactly as it came, without a check. `RawBytes(x)` gives its bytes. T is a wire type, `account`, `asset` or `application`. `Raw` inside of `Raw`, for a transaction and as a member of the tuple of more than 15 parameters is E_ABI. The other parameters are checked as always.

`Btoi(RawBytes(x))` reads a short number, `Decode[T](RawBytes(x))` a strict one. For `admin Raw[account]` the expression `txn.Accounts[Btoi(RawBytes(admin))]` takes `0001` for index one, which the type `account` refuses.

A method whose only result has the type `Raw[T]` returns `RawResult[T](payload)`. The bytes go behind the prefix of the result as they are, and T is in the signature only. The expression stands directly behind `return` and nowhere else. The manifest marks such a result as unchecked. Use a router for other logs.

This part of a method keeps the behavior of an older contract. It assumes that the box and the counter exist.

```go
//tealgo:method name=addFluxTier trailing=ignore
func AddFluxTier(tier Raw[uint64], minimum Raw[uint64]) {
	i := Btoi(RawBytes(tier))
	Assert(txn.Sender == GMust[address]("admin_account"))
	record := Itob(i) + RawBytes(minimum)
	old, found := BoxGet("ft")
	Assert(found)
	Assert(i < 10)
	BoxPut("ft", Replace(old, 16*i, record))
	GPut("current_num_tiers", GMust[uint64]("current_num_tiers")+1)
}
```

The signature `addFluxTier(uint64,uint64)void` has the selector `5b47b18e`. A short tier is read as a number. A long minimum can overwrite the next record if it fits. A new contract with stricter arguments would be another one. The types here show the old behavior and do not make it safe.

### Results of a method

The results are the last log, `151f7c75` (hex) and the canonical encoding, several as one tuple. Then the program approves. A method without results approves without this log. Earlier logs keep their order. A result that cannot be encoded or logged fails the call. The bool of the clear function is the result of that program and is not logged.

### Manual dispatch

`//tealgo:router` stands before one function without parameters that returns a bool, the result of the approval program. It is for a contract that needs its own order of checks, failures or decoding.

- The contract then has no method, no bare function and no `miss=` or `action=`: E_ROUTE. The function reads `txn.ApplicationArgs`, `txn.ApplicationID` and `txn.OnCompletion` itself, checks the transactions before the call and writes all logs. It also decides about creations. Nothing is routed, decoded or logged for it. All other rules of the language hold.
- `//tealgo:wire` lines right behind the router line tell which routes it has, with a canonical signature or the word `bare`. They change no program. The rules for names, selectors and actions are those of generated routes, and one signature can have several lines for different routes. The manifest marks the interface as `manual`. The compiler neither finds methods by itself nor checks these lines against the code, so test each route.
- `switch txn.ApplicationArgs[0]` reads the first argument, also in a call that has none, and then fails. Check `txn.NumAppArgs` first where the old contract does.

### Standards

The implements directive makes the compiler compare the interface of a contract with ARCs.

```go
//tealgo:app
//tealgo:implements arc73,arc200
package token
```

| Name | Standard |
|---|---|
| `arc20` | [Smart ASA](https://github.com/algorandfoundation/ARCs/blob/main/ARCs/arc-0020.md) |
| `arc62` | [Circulating supply of an asset](https://github.com/algorandfoundation/ARCs/blob/main/ARCs/arc-0062.md) |
| `arc72` | [NFTs in a contract](https://github.com/algorandfoundation/ARCs/blob/main/ARCs/arc-0072.md), which includes `arc73`. Its extensions are `arc72-metadata`, `arc72-transfers` and `arc72-enumeration`, and each includes `arc72` |
| `arc73` | [Interface detection](https://github.com/algorandfoundation/ARCs/blob/main/ARCs/arc-0073.md) |
| `arc200` | [Tokens in a contract](https://github.com/algorandfoundation/ARCs/blob/main/ARCs/arc-0200.md) |

- One line follows the app directive, with the names separated by commas. It adds no byte to the programs. `arcs` in `contract.arc56.json` lists the numbers.
- Every method of the standard must be there with the same name and types, and accept a call after the creation. A method that the standard marks as readonly must be `readonly`. Every event must be logged by code that can run. More methods and events are fine.
- **It does not check what the methods do.** A transfer that moves nothing passes. The library has a tested [ARC-200 token](STDLIB.md#arc-200-tokens).
- A [manual router](#manual-dispatch) is compared by its wire declarations. They have no place for `readonly`, so that part is not checked.

`InterfaceID` gives the four bytes by which ARC-73 names an interface, the exclusive or of all its selectors. It takes a standard in quotes, with its events, or an [interface](#typed-calls) of the source, which has none.

```go
//tealgo:readonly
func SupportsInterface(id [4]byte) bool {
    return id[:] == InterfaceID("arc73") || id[:] == InterfaceID("arc200")
}
```

| Problem | Diagnosis |
|---|---|
| Unknown or repeated standard, a second line, or one before the app directive | E_DIRECTIVE |
| Method or event that is missing or has other types, or a method without the promise | E_ABI at the implements directive, one for each |

### Exceptions to the static checks

`//tealgo:allow RULE "reason"` accepts what one rule of [`tealgo vet`](VET.md) says about the function or the
statement that follows. It stands in the comment before a function, or on a line of its own before a
statement, in a contract or in a package. The rule must be one of the [list](VET.md#rules) and the reason must
not be empty, otherwise the source does not build with E_DIRECTIVE. A program does not depend on it.

```go
//tealgo:method
func Tip(to address) {
	//tealgo:allow payout-address "a tap for tests, it holds nothing of value"
	itxn.Submit(itxn.Payment{Receiver: to, Amount: 1000, Fee: 0})
}
```

## Types

### Built-in types

| Type | Values and operators |
|---|---|
| `uint64` | A machine word without a sign. `+ - * / %`, `& \| ^ &^`, `<< >>` and the complement `^x`. [Nothing wraps](#arithmetic-on-every-width) |
| `uint8` to `uint512`, `byte` | Unsigned integers of [every width](#integer-widths-and-fixed-point) that is a multiple of 8, with the same operators. `byte` is `uint8` |
| `ufixedNxM` | [Decimal numbers](#fixed-point-values) with M places. They compare and do not calculate |
| `bool` | `true` and `false`, with `!`, `&&` and `\|\|`. Only a bool is a condition |
| `bytes` | 0 to 4,096 bytes that do not change. `+` joins two and fails above 4,096. A [text in quotes](#comparing-records-arrays-and-text) is its exact bytes |
| `string` | Bytes that clients read as text. The compiler neither checks nor changes them |
| `address` | Exactly 32 bytes. Neither bytes nor an `account` |
| `biguint`, `legacyuint` | Whole numbers of any width for steps in between, see [big integers](#big-integers). They cannot be stored, encoded or passed by clients |
| `[N]T`, `[]T` | N values, or a list that [grows](#growing-arrays). N is a [constant](#array-lengths). An index outside fails the call |
| Records | `type Name struct { ... }` with one or more fields that have different names. No tags and no embedded fields |
| `cell` | A value of the AVM whose kind is not known, from the [operations without a check](#explicit-storage-operations). `CellBytes(c)` and `CellUint(c)` read it and fail if it is of the other kind. It can be kept in a variable and nothing else |

**Every value is a copy.** An assignment, an argument and a result never share memory. Arrays and records are values too, and a change of one leaves all others as they are.

An integer literal is decimal or has a prefix of Go, such as `1_000`, `0x1f` or `0b101`. It is a uint64 unless its place asks for another number type, and one that does not fit is E_TYPE. Numbers have no sign: `-x` is E_SYNTAX.

### Integer widths and fixed point

These are the numbers of ARC-4.

| Type | Values |
|---|---|
| `uint8`, `uint16`, `uint24` and so on to `uint512` | Every width that is a multiple of 8, and `byte` |
| `ufixed8x1` to `ufixed512x160` | `ufixedNxM` is an unsigned number with M decimals, 1 to 160. N is a width as above. It is stored as an integer of N bits that counts steps of 10 to the power of minus M |

```go
const floor ufixed64x6 = 0.01

type Offer struct {
    Amount uint40
    Price  ufixed64x6
}

var offers = BoxMap[uint24, Offer]("o")

//tealgo:method
func Cost(id uint24, tokens uint40) uint64 {
    price := offers[id].Price
    Assert(price >= floor, "price")
    // Millionths of a dollar. The scale is part of the calculation.
    return uint64(tokens) * Scaled(price)
}
```

- All widths follow the same rules. They compare, take literals that fit, convert with `Narrow`, `Big` and `Legacy`, and stand in parameters, results, records, arrays, box maps, events and typed calls. They [calculate](#arithmetic-on-every-width) and have bit operators as uint64 does. A template variable can have such a type.
- The names are written as in ARC-4, without leading zeros. A contract's own declaration with such a name takes precedence, except for the [names that cannot be declared](#declarations-of-a-file). `uint25` or `ufixed64x161` is an unknown name.
- ARC-4 encodes both as N/8 bytes, big-endian. Signatures, `contract.arc56.json` and literals for `Selector` use the same names. An argument, a result of another contract or a stored value of any other length traps.
- `Global` and `Local` hold uint64, bytes and address.

**Use `MulDiv(a, b, c)` for uint64.** It gives the same as `Narrow[uint64](Big(a) * Big(b) / Big(c))`, with the exact product, and fails in the same cases. A method that returns only this result has 77 bytes with `MulDiv` and 98 bytes with `Big`. The compiler does not point it out.

### Fixed-point values

- **Literals.** A decimal literal is digits, a point and digits, with `_` as a separator: `0.01`, `1_000.0`. It needs a place of a fixed-point type, like an integer literal its own. Its value is exact. More than M digits after the point are E_TYPE, even zeros. So is a value that needs more than N bits. `.5`, `5.`, exponents and signs are E_SYNTAX.
- An integer literal is E_TYPE here, because `5` could mean 5.0 or five steps.
- **Comparison.** `==`, `!=`, `<`, `<=`, `>` and `>=` take two values of the same type. Types with another N or M do not mix.
- **No arithmetic.** `+` and all other operators are E_TYPE, and so are `Narrow`, `Big` and `Legacy`. A product or quotient would have to be rounded, and only the author knows in which direction.
- **Steps.** `Scaled(x)` gives the integer behind a `ufixedNxM` as a `uintN`. `FromScaled[ufixedNxM](n)` takes a `uintN` and gives the value back. Neither changes a bit, costs an instruction or can fail. `Scaled(price)` is 1250000 for a `ufixed64x6` of 1.25.

To change the scale or the width, calculate with the integers and choose the rounding there:

```go
// From 6 to 2 decimals, rounded down.
cents := FromScaled[ufixed64x2](Scaled(price) / 10_000)
```

`-D RATE=1.25` gives a fixed-point template its value. The manifest lists it with all M decimals.

### Declared types

**Number types.** `type State uint64` declares a type of its own over a fixed unsigned type or over another such type.

```go
type State uint64

const (
    Idle State = iota
    Open
    Closed
)

var state = Global[State]("s")

//tealgo:method name=open
func DoOpen(count uint64) State {
    Assert(state.GetOr(Idle) == Idle, "not idle")
    state = Open
    next := State(count) + 1
    Log(Itob(uint64(next)))
    return state
}
```

- `State` and uint64 do not mix without `State(x)` or `uint64(s)`. Literals and constants without a type convert by themselves.
- Comparison and arithmetic are those of the type behind it and keep the type. A shift takes its count as `State`, uint64 or another type of up to 64 bits.
- It stands wherever the type behind it does: parameters, results, records, arrays, storage, `switch`, `Narrow[State](x)` and `Decode[State](b)`. Operations that ask for a uint64, such as `Itob`, an index or the bound in `i < n`, need `uint64(s)`. So do scratch slots.
- **Clients see the type behind it.** Signatures, selectors, `contract.arc56.json` and the manifest have `uint64` and never the name.
- The compiler does not check that a value is one of the constants. An argument of type `State` can be any uint64.
- A shared package exports a number type with a capital letter, like a record.

**Names for other types.** A declaration can stand over any type of values in the same way: decimal types, bool, string, bytes, address, [arrays](#short-literals-and-named-arrays) and records.

```go
type Role string
type Owner address
type Flag bool

type Seat struct {
    Who Owner
    As  Role
}
type Chair Seat

const Admin Role = "admin"

var roles = BoxMap[Owner, Role]("r")

func (r Role) Strong() Flag { return r == Admin || len(r) > 20 }

func seat(who address, name string) Chair {
    owner := Owner(who)
    roles[owner] = Role(name)
    if roles[owner].Strong() {
        return Chair(Seat{Who: owner, As: "admin"})
    }
    return Chair{Who: owner}
}
```

- Such a type does not mix with the type behind it or with another one. `Role(x)` and `string(r)` convert and add no code. E_TYPE names the conversion that is missing.
- **What has no type of its own fits, as in Go:** a text in quotes and a constant of it fit each type over string and bytes, `true`, `false` and comparisons such as `x > y` fit each type over bool. A `string` variable, or a call with a `bool` result, does not.
- **A type over bool is a condition** of `if` and `for` and an operand of `!`, `&&` and `||`, as in Go. `Assert`, a `bool` result, also that of a signature program, and a `case` of a `switch` without a value need `bool(x)`.
- `==`, `+`, `len`, slices, `range`, `!`, `&&`, `||`, `if` and `for` work as on the type behind it and keep the type. Two operands of `&&` have the same type. Built-in operations with a fixed parameter need the plain type: `Balance(address(owner))`, `Log(bytes(data))`, `Assert(bool(flag))`.
- `Role(b)` of bytes and `Data(s)` of a string convert as `string(b)` and `bytes(s)` do. An `Owner` from bytes is `Owner(AsAddress(b))`, which checks the length.
- A type over a record has its fields and not its methods, as in Go. Two records convert if they have the same fields with the same types in the same order. Two arrays convert if their elements and lengths are the same.
- **Clients see the type behind it**, as for numbers. A type over a record is a record of its own: `contract.arc56.json` names it `Chair`, with the fields of `Seat`. The signature is the same tuple.
- E_TYPE for a type over `biguint` or `legacyuint`, over an interface, and E_ABI over a transaction, `Raw` or a cell. These are no types for stored or encoded values.

**`byte` and `uint8`** are one type, as in Go. They mix without a conversion, also inside of others: a `[4]byte` fits a `[4]uint8`, and both fit the same constraint.

```go
type Seal struct {
    Kind byte
    Body [4]byte
}

//tealgo:method
func Stamp(kind uint8, mark byte, body [4]uint8) (Seal, uint8) {
    if kind > mark {
        kind = mark
    }
    return Seal{Kind: kind, Body: body}, mark
}
```

- **The ABI has both names, and a selector depends on them.** A signature has the spelling that stands in the source at that place: the parameters and results of the entry point, the fields of a record or event, the method of an interface, the types of stored state. Here it is `stamp(uint8,byte,uint8[4])((byte,byte[4]),uint8)`.
- What the compiler finds by itself, as the type of `x := b[0]` or of a type parameter, never reaches a signature. A second name gives the spelling of its type, and so does a declared type.
- A slice of `[N]byte` is `bytes` and one of `[N]uint8` is `[]uint8`, because these have different forms. For the same reason the type `[]byte` stays E_TYPE: write `bytes`, or `[]uint8` for an array that grows. `[]byte` stands for `bytes` only as a conversion, `[]byte(s)`, and as `[]T` of a generic function.
- **A type parameter keeps the spelling that it was given**, by the type in brackets or by the first argument that tells it. It decides the form of a slice: with `func id[T any](x T) T { return x }` the slice `id([4]byte{})[:]` is `bytes`, and `id([4]uint8{})[:]` is `[]uint8`.
- **For T = byte a `[]T` is plain `bytes`**, as `[]byte` is in Go. With `func last[T any](xs []T) T { return xs[len(xs)-1] }` the call `last(data)` takes bytes, and T is byte. The literal `[]T{x, y}` is two bytes. T is byte too if it comes from `b[i]` of bytes or from a loop over bytes. Bytes do not grow and do not change in place, so a function that uses `append`, `Pop` or `xs[i] = x` on its `[]T` is E_TYPE for T = byte. Give it a `[]uint8`, or `uint8(b[i])` as the value, for a list that grows. For a type over byte, as in `type Tiny byte`, a `[]T` is E_TYPE.
- A generic function that is called with both spellings is in the program twice. Convert one of them where the size matters.

**Second names.** `type ID = uint64` gives a type another name. Both are the same type everywhere and need no conversion.

```go
type ID = uint64
type Tag = [4]byte

type Leg struct{ Asset, Amount uint64 }
type Entry = Leg
```

- The right side is the name of a type, also one of a package as in `type Row = rows.Row`, or an array of them. The type of a record needs a name first: `type A = struct{…}` is E_SYNTAX.
- A package exports a second name with a capital letter. A method declared on it belongs to the type.
- Clients, listings and errors have the first name. A circle is E_CYCLE.

**Conversions.** `T(x)` converts between number types with the same type behind them, `uint64(x)` also takes a uint64, and any constant that fits converts to any of them. A smaller type converts to a larger one of at most 64 bits, as in `uint64(x)` of a uint16. That is no instruction, since both are one word on the stack.

**No conversion cuts a value off, unlike in Go.** `uint8(x)` of a uint16 is E_TYPE. Write `Narrow[uint8](x)`, which traps if the value does not fit. A type over 64 bits also needs `Narrow[uint256](x)`, because that adds the zeros in front. A constant that does not fit is E_TYPE.

### Short literals and named arrays

```go
type Digest [32]byte
type Leg struct { Asset, Amount uint64 }

func legs(a, b uint64) []Leg {
    return []Leg{{a, 1}, {Asset: b}, {}}
}

func sum(d Digest) uint64 {
    table := [2][2]uint64{{1, 2}, {3, 4}}
    primes := [...]uint64{2, 3, 5}        // [3]uint64
    steps := [10]uint64{9: 1, 1: 7, 8}    // index 2 has the 8, the others are zero
    empty := Digest{}
    if d == empty {
        return table[1][0]
    }
    return primes[2] + steps[2]
}
```

- **An element of an array literal can leave out its type**, on every level, for records and for arrays. A field of a record names it, as in Go: `Order{Leg: Leg{a, 1}}`. Anything else is E_SYNTAX.
- `[...]T{...}` counts its elements. It is only the type of a literal.
- **An index** in front of an element is a constant and says where it stands. The next one follows it. The indexes can stand in any order, and one that is given twice is E_TYPE. `[...]` counts up to the highest. What has no value is zero.
- The values are evaluated in the order of the source. A short literal gives the program of the one that names each type.
- **`type Digest [32]byte`** and `type Legs []Leg` are types of their own, with the elements, literals, `len`, `append`, slices and `==` of the array behind them, and [methods](#methods). Two of them do not mix without `Digest(x)`, which adds no code. As in Go an array without a name fits a named one of the same form and the other way round: `var d Digest = [32]byte{}`, `d == a`. That is for the array itself and not inside of another type: a `[2]Digest` is no `[2][32]byte`.
- A method with a pointer to one writes `(*d)[i]`, `len(*d)` and `range *d`. For an array of a fixed length `d[i]` is the same, as in Go.
- Bytes are no array: `Decode[Digest](b)` checks the length. `d[:]` of an array of byte is bytes.
- Clients see the array: signatures, `contract.arc56.json` and the manifest have `byte[32]` and never the name.

### Zero values

The zero values are 0, false, empty bytes, an empty string, the zero address, `Big(0)`, `Legacy(0)`, an empty `[]T`, and arrays and records of them. A `cell` and a transaction have none.

A record literal can leave out fields, and `[N]T{…}` can have fewer than N values. The rest is zero. The fields have to stand in the order of the declaration, other than in Go: `Pair{B: 1, A: 2}` is E_TYPE. Literals of inner transactions have [their own rules](#inner-transactions), where a field that is left out has the meaning given there.

**Literals without field names.** `Bid{last, note, marks}` is `Bid{Amount: last, Note: note, Marks: marks}`. As in Go it lists every field in the order of the declaration: a missing or extra value is E_TYPE, and so are values with and without names in one literal. It works for events too: `Emit(Paid{amount})`. The compiler cannot notice that two values of one type have changed places, so name the fields of a record with several of them.

**Cost.** The zero value of an array or record of fixed size is one block of zero bytes, whatever its length, and so are the elements that a literal of an array leaves out. A record with a string or a list in it, and the fields that a literal of a record leaves out, are written one by one. A literal that writes its zeros out is still made element by element.

## Constants

### Constant declarations

**Constants.** They can stand in groups, count with `iota` and be calculated.

```go
const (
    kib = 1 << (10 * (iota + 1)) // 1024
    mib                          // 1048576, the expression is repeated
    _
    tib
)

const half uint8 = (1<<8 - 1) / 2
const note = "paid"
```

- Constant expressions take integer constants, `+ - * / % << >> & | ^ &^` and parentheses. Intermediate values are exact and have at most 1,024 bits, and a shift counts to at most 1,024. E_TYPE if the result, or a step that has a type, does not fit its type. Constants of two different types do not mix.
- **A complement `^c` of a constant without a type is -c-1, as in Go**, in functions and declarations alike. A step can be negative, the result cannot: `^0 % 9 + 8` is 7, and `^0` or `x & ^1` is E_TYPE. Name the type, as in `^uint64(0)` for the highest uint64 and `x & ^uint64(1)`. `x &^ 1` does the same as the last one.
- A constant without a type behaves like its literal: `kib` is a uint64 and takes any other number type that the place asks for, if it fits. `note` is bytes, and `true`, `false` and decimal literals work too. Its value has at most 512 bits and cannot be negative.
- A conversion of a constant gives a constant of that type: after `type Role string`, `const admin = Role("admin")` is a Role. This holds for types over string, bytes, bool and numbers.
- `+` joins texts, as in `const key = prefix + "id"`. A text of type string gives its type to the ones in quotes. The sum has at most 4096 bytes.
- **Comparisons, `!`, `&&` and `||` of constants give a constant**, as in `const large = rows*2 > 100 && !test`. `==` and `!=` take numbers, texts and bools, the other comparisons numbers only. As in Go the result of a comparison has no type of its own, so it fits each type over bool. Go also orders texts with `<`: E_TYPE here.
- **`len` of a constant text is a constant**, as in Go: `const size = len(name) + 8`. It works where only a constant can stand: in a constant, in the [length of an array](#array-lengths) and in a `case`. The text can be a sum, a conversion, `FromHex("...")` or a [template](#template-variables). The result is a uint64, so another type needs a conversion, `uint8(len(name))`, as an `int` does in Go. The length of anything else is no constant here, also not that of an array, which Go takes. `Len` is the older name of the same operation. In the code of a function `len(name)` still counts when the program runs, so a constant is shorter.
- An error in a repeated expression names the line that repeats it.
- An expression over constants in a function has the type that its place asks for, or uint64 if none does: `small + (1 + 2)` and `wide & (1 << 200 - 1)` build. A value that does not fit is E_TYPE.
- [`Template[T]("NAME")`](#template-variables) stands alone.

### Constants in functions

**Constants in functions.** A function declares constants in the same forms, with groups and `iota`. They make no code.

```go
const rows = 4

type Board struct {
    Cells [rows * rows]uint8
    Names [rows][32]byte
}

func filled(b Board) uint64 {
    const (
        last = rows - 1
        step = rows + 1
    )
    var marks [rows]uint8
    for i := range rows {
        marks[i] = b.Cells[i*step]
    }
    return uint64(marks[last])
}
```

- The scope starts behind the declaration and ends with its block, as in Go. Two blocks can use one name. A name that a variable, a block around it or the package has already is E_NAME, as for variables.
- In a generic function a constant is calculated for the types of each call: `const size = SizeOf[T]()`.
- An unused constant is no error, as in Go. `Template` stands outside of functions only: E_SYNTAX.
- A function cannot declare a type: E_SYNTAX.
- Outside of functions several types can stand in one `type ( ... )` group. Each has its own comment.

### Array lengths

**Array lengths.** The length of an array type is an expression over integer constants from 1 to 65,535: `[rows]uint8`, `[2*rows + 1]byte`, `[sizes.Rows]uint64` of a package, `[SizeOf[Board]()]byte`, `[len(name)]byte`.

- The type is that of the number: `[rows]uint8` and `[4]uint8` are the same. Clients see `uint8[4]`.
- E_TYPE for a variable or another expression without a constant value, E_ABI for a value outside of the range.
- A constant that needs a [template](#template-variables) is E_TYPE there. Its value is known only when somebody builds, but the length is part of the type, and types are part of the selectors and the layout that clients see.

### Sizes, selectors and literals

```go
type order struct {
    Owner address
    Price uint64
}

const (
    magic = FromHex("151f7c75")
    row   = SizeOf[order]() // 40
)

//tealgo:method
func Fill(id uint64) uint64 { return id }

//tealgo:readonly
func Check(data bytes, log bytes) (uint64, bytes) {
    Assert(len(data) == row && ExtractUint64(data, 32) > 0)
    return DecodeLog[uint64](log), Selector(Fill)
}
```

- `SizeOf[T]()` is the number of bytes in every encoded value of `T`, a uint64 constant. A type without a fixed size, such as `string` or a growing array, is an error. The type may be an array that fits a box only.
- `Selector(m)` takes a method of the contract by the name of its function, or a method of an [interface](#typed-calls) as `Name.method`. It also takes a signature in quotes. A function that clients cannot call is an error.
- `FromHex`, `FromBase32` and `FromBase64` turn a literal, a constant or a template value into bytes when the program is compiled. Hexadecimal digits have either case and no `0x`. Base32 and base64 use the standard alphabets of RFC 4648, and the padding is complete or missing. Any other text is an error, also one with line ends or unused bits that are not zero. For text known at run time see [Base64Decode](#base64-text).
- `Address("…")` turns the 58 characters of an Algorand address into an address when the program is compiled, for example `const treasury = Address("Y76M3MSY6DKBRHBL7C3NNDXGS5IIMQVQVUAB6MP4XEMMGVF2QWNPL226CA")`. It takes a literal, a constant or a template value. A wrong checksum, length or character is E_TYPE, so a typing error cannot reach the program. For 32 bytes known at run time use `AsAddress`. `AsAddress` of a constant with another length is E_TYPE too, since it would always trap.
- `SizeOf`, `Address` and the three decoders can stand in constant declarations.
- `DecodeLog[T](log)` decodes the result of a method from its log. It traps unless the log starts with `151f7c75` and the rest is exactly one encoded `T`. [Typed calls](#results-of-the-call) make the same check.
- `ExtractUint16`, `ExtractUint32` and `ExtractUint64` read a big-endian number at an index in one instruction and trap if it does not fit the bytes. `Btoi(Extract(b, i, 8))` means the same and compiles to two instructions.
- A declaration of the source with one of these names takes precedence. `avm.SizeOf` and so on always mean the built-in ones.

### Template variables

A template variable is a package constant whose value is supplied when building.

```go
const fee = Template[uint64]("FEE")
const open = Template[bool]("OPEN")
const receiver = Template[address]("RECEIVER")
const key = Template[bytes]("KEY")
```

```sh
tealgo build -o out -D FEE=1_000 -D OPEN=true -D RECEIVER=Y76M3MSY6DKBRHBL7C3NNDXGS5IIMQVQVUAB6MP4XEMMGVF2QWNPL226CA -D KEY=0x6b6579 contract.go
```

- `Template` is allowed only as the whole value of a package constant. The type stands in brackets at the call and nowhere else. It is a fixed unsigned or [fixed-point](#fixed-point-values) type, bool, address or bytes, or a type that the source [declares](#declared-types) over one of them, as in `Template[Role]("ROLE")`.
- **Take the type that says what the value is.** The build then refuses a wrong one, and the code needs no conversion: uint64 for the ID of an asset, `uint64(txn.XferAsset) == usdc`, and address for an account, `txn.Receiver == receiver`. bytes is for a hash or a key. [`tealgo vet`](VET.md#rules) points out bytes that are a number or an address at every use.
- The name is a string literal matching `[A-Z][A-Z0-9_]*`. Each constant needs its own name.
- The name `Template` is reserved in every place. `avm.Template` means the same.

The compiler puts the value in place before any other check. The constant then works wherever a literal constant does, including cases, loop bounds and storage keys. A duplicate case or a key that is too long fails the build that supplies it. The programs are byte for byte those of a source with the literal written in place. The same source and values always give the same files.

#### Values of templates

| Type | Value |
|---|---|
| Fixed unsigned | Integer literal of the language, such as `1000`, `1_000` or `0x3e8` |
| Fixed-point | Decimal literal of the language, such as `1.25` |
| bool | `true` or `false` |
| address | The 58 characters of the address, without quotes. The checksum must be right, as for [`Address`](#sizes-selectors-and-literals) |
| bytes | `0x` and an even number of hex digits, or a quoted Go string. Quote it again for the shell: `-D 'KEY="fee"'` |

There are no defaults and nothing is read from the environment. A failed build writes no output.

| Problem | Diagnosis |
|---|---|
| Template without a value, or one name used by two constants | E_NAME at the constant's value |
| Value that no template asks for | E_NAME at the start of the file |
| Value of another type or out of range | E_TYPE at the constant's value |
| Malformed `-D` or a name given twice | Usage error, exit code 2 |

Messages name the template and never show its value. The value itself is no secret: it is part of the program and the manifest.

#### Templates in the manifest

`templates` lists every template by name, used or not.

```json
{"name":"KEY","type":"bytes","value":"0x6b6579"}
```

`value` is always a string: decimal digits, with a point for a fixed-point type, `true` or `false`, the 58 characters of an address, or `0x` with hex digits. Passing it back with `-D` repeats the build. The manifest does not say where a value sits in the program, because an optimizer may share or fold constants. To check a deployed program, build again with its values and compare. For a value that has to be written into a finished program, use [`Later`](#values-after-the-build).

Go callers use `compiler.BuildWith` with `Options`. Its `Templates` map a template name to the text of its value.

### Values after the build

A signature program can have values that are filled in after the build, without the compiler. One build then serves all customers of a service: each gets a program and an address of its own.

```go
//tealgo:lsig
package deposit

import "tealgo/lsig"

const treasury = Template[address]("TREASURY")

var customer = Later[uint64]("CUSTOMER")

//tealgo:sign pay
func Approve() bool {
    lsig.NoRekey()
    lsig.NoClose()
    Assert(txn.Fee == 0, "paid by another")
    return txn.Receiver == treasury && txn.Note == Itob(customer)
}
```

- `Later` is allowed only as the whole value of a package variable. The program reads the value and cannot change it. A value that no function reads still changes the address, for example the number of an invoice.
- The type stands in brackets at the call: a fixed unsigned or [fixed-point](#fixed-point-values) type, bool, address, bytes of a fixed length such as `[32]byte`, or a type that the source [declares](#declared-types) over one of them. The name follows the rules of a [template](#template-variables), and no template can have the same one.
- **The value is no constant.** It cannot stand in a `const`, in the length of an array or in the step of a loop, and a build takes no `-D` for it. The compiler knows only its type and size, so it cannot check the value itself. If the number zero would be a mistake, write an `Assert`.
- **Only a signature program can have it.** An application takes such a value as an argument of its creation and stores it: E_TARGET. A [package](#shared-packages) with such a value can be imported by signature programs alone.
- Use a template for all that is the same for everybody, such as the treasury above. The optimizer works with its value, so the program is smaller and the review is for one value.

#### Files of an unfilled program

The build writes `program.unfilled` in place of `program.bin`. **It is no program yet, and nobody can use it by mistake:** its first byte, the version, is 127, and every node refuses that. The manifest has no `address`, and no other program can embed it. In `program.teal` a value is `TMPL_CUSTOMER`. The manifest says where the values belong:

```json
{"avm":13,"later":[{"at":[66],"bytes":8,"name":"CUSTOMER","type":"uint64"}],"salt":83,"check":"9a875dcd…"}
```

| Key | Meaning |
|---|---|
| `later` | Name, type, number of bytes and all places of each value. A place counts from the start of the program |
| `salt` | Place of the byte that moves the address off the curve |
| `check` | SHA-256 over the program and the rows above. It finds damage and files of two builds. It does not stop somebody who can write the manifest, because they can compute it again. So keep both files as safe as the finished programs |

#### Filling in values

Services in Go use the package [fill](../fill/fill.go). It needs no compiler and no network:

```go
p, err := fill.Open(manifest, unfilled) // the two files
if err != nil {
    return err
}
one, err := p.Fill(map[string]string{"CUSTOMER": "4711"})
if err != nil {
    return err
}
fmt.Println(one.Address) // one.Program signs for it
values, err := p.Values(one.Program) // CUSTOMER is 4711
```

- A value has the [text that a template takes](#values-of-templates). `[n]byte` takes `0x` and exactly two hex digits for each byte, or a quoted text of n bytes.
- `Fill` needs a value for each name and takes no others. An error names the value and never shows it.
- `Values` reads the values back, for example from a program on the network. It fails for every program that `Fill` did not make from this build. So it also tells whether a program is yours.
- For AVM 14, `Salted` is the [second account](#files-of-a-signature-program) of the program.

**In another language** follow these steps. [fill.ts](../tealtest/clients/fill.ts) does it in TypeScript in about 70 lines, and a test compares it with the Go package, also for wrong files and values:

1. Check that the files belong together, or a mistake gives an address that nobody can use. The first byte is 127. `check` is SHA-256 in hex over the program and this text: a line `avm 13 salt 99`, then a line such as `CUSTOMER uint64 8 12 57` for each entry of `later`, with name, type, number of bytes and all places. Each line ends with a line feed.
2. Write `avm` to the first byte and each value to all its places. Refuse a missing or unknown name, a value of another type or length, and a place that is not zero yet. A number has the most significant byte first, a fixed-point number is the scaled one, a bool is the byte 0 or 1, and an address has its 32 bytes.
3. Write 0, then 1 and so on up to 127, to the place `salt`, until the address is no point of the Ed25519 curve. The address is SHA-512/256 over the text `Program` and the program. Without this step somebody could in theory have a key for the account, and the node refuses about half of all programs.

**Keep the two files of the build that made the addresses.** Another version of the compiler can write [other bytes](#what-a-change-has-to-name), and then every customer has another address.

## Expressions

### Order and failure

- An expression is evaluated from left to right: the value in front of a point or a bracket, indices, arguments, elements, results. Each part runs once. Only the chosen branch runs. `&&` and `||` leave out the right side when the left one decides.
- **There is no catch.** A failed assertion, an impossible calculation, a malformed value and a failed operation of the AVM end the call at once, and the ledger undoes the whole group. Everything that could be observed before stays in its order.
- The optimizer changes neither the first failure nor the order of what can be observed. An expression that always fails, such as `Extract("abc", 5, 1)`, builds and fails when it runs. **One exception:** a constant key, signature, proof, digest, point or context of a length that its instruction never accepts is E_TYPE, such as a key of 31 bytes for `VerifyEd25519`, also from `-D`. The account of such a signature program would take money and never pay it out. Constant expressions with a result that does not exist or fit are E_TYPE, also in code that never runs.
- Expressions are names, literals, calls, the operators, fields, indices, slices, conversions, parentheses and literals of records and arrays. A call that gives several results stands alone on the right of an assignment or behind `return`.
- `==` and `!=` compare two values of one type: numbers by value, bytes and strings exactly, addresses, bools, [records and arrays](#comparing-records-arrays-and-text). `< <= > >=` take two numbers of one type. The conditions of `if` and `for` are bools: E_TYPE for a number.
- The result of a call has to be used: `f()` alone is E_TYPE if f returns something, also for `BoxCreate`, `BoxDelete` and the like. Write `_ = f()`, which still runs it.

### Arithmetic on every width

```go
type Cents uint32

func rebate(price Cents, percent uint8, paid uint128) (Cents, uint128) {
    off := price * Cents(percent) / 100
    paid -= Narrow[uint128](off)
    percent++
    return price - off, paid * 2
}
```

`+ - * / %`, `& | ^ &^`, `^x`, `<<` and `>>` with their assigning forms, `++` and `--` take every unsigned integer from uint8 to uint512 and every type over one. Both sides have one type, which the result keeps. A number without a type and an expression over such numbers take the type of the other side and have to fit it: E_TYPE.

- **Nothing wraps.** A result that does not fit the type, or lies below zero, fails the call, as with uint64. `uint8(200) + 100` in constants is E_TYPE. **Differs from Go**, where the high bits get lost. This holds for each step: `x * y / z` fails if `x * y` does not fit. For the exact product on the way write `MulDiv`, or `Big` and `Narrow`.
- Division by zero fails, and is E_TYPE for a constant zero.
- A shift to the left loses the bits that leave the type, as in Go. The count of `<<` and `>>` has any type of up to 64 bits. **A count from the width of the type on fails the call**, in both directions and for every width: 8 for a uint8, 512 for a uint512. **Differs from Go**, which gives zero. A constant one is E_TYPE.
- Types of up to 64 bits calculate in one machine word. A sum and a product get a test of the limit, which costs 4 units and 6 bytes for a uint8, and `<<` and `>>` one of the count for 2 and 4 units. There is none where the types and constants show that the result fits, as in `x%16*15`. `-`, `/`, `%` and the bit operators never need one, because a machine word fails below zero by itself.
- Wider types use byte arithmetic. For uint128 a sum costs 24 units and 10 bytes, and a difference 19 and 5. A chain such as `a + b + c` puts the zeros in front once, at its end.
- Fixed-point values do not calculate. Use [`Scaled`](#fixed-point-values).

### Wide and wrapping operations

- `MulDiv(a, b, d)` takes three uint64 and gives the whole part of `a * b / d` with the exact product of 128 bits. It fails for a zero d and for a quotient above uint64. `a*b/d` is never widened in this way, so it fails if `a*b` does not fit.
- `MulWide(a, b)` gives the high and the low word of the product. `DivWide(high, low, d)` gives the quotient, and fails if d is zero or it does not fit. `AddWrap`, `SubWrap` and `MulWrap` give the low 64 bits.
- `Narrow[T](x)` takes an unsigned integer of any width, a biguint or a legacyuint, and fails if the value does not fit the unsigned type T.

### Big integers

`biguint` holds the steps of a calculation that a fixed width does not hold.

- `Big(x)` takes an unsigned integer and gives it without zeros in front, empty for zero. `BigBytes(b)` takes bytes as they are, with all zeros. `Magnitude(x)` gives the bytes back.
- `+ - * / %`, `+=` and the like, and `== != < <= > >=` take two biguints and are `BigAdd`, `BigSub`, `BigMul`, `BigDiv`, `BigMod`, `BigEq`, `BigLT` and `BigLE`. `BigSqrt(x)` is the whole part of the root. A literal is no biguint: write `Big(5)`.
- They have the limits of the byte arithmetic of the AVM. A negative result, a zero divisor and a result that is too long fail. Results have no zeros in front.
- **On AVM 13 an operand has at most 64 bytes.** With `-avm 13` an operation is E_TARGET unless every operand is [proven to fit](BUILD.md#targets), or the program fails for a longer one later in any case. Then AVM 13 fails earlier, at the operation, and lacks the logs that AVM 14 writes before it fails, also the code of a [logged error](#errors-that-log-their-code).
- `Narrow[uint256](Big(a) * Big(b) / Big(d))` checks the width at the end only.

`legacyuint` is for ports of programs older than AVM 14. `Legacy(x)`, `LegacyBytes(b)`, the operators and `LegacyAdd`, `LegacySub`, `LegacyMul`, `LegacyDiv`, `LegacyMod`, `LegacyEq`, `LegacyLT`, `LegacyLE` and `LegacySqrt` are the same with one more check, the rule of that time: **an operand of more than 64 bytes fails**, zeros in front counted. All operands are evaluated first and checked before the calculation. A product can be longer and fails at its next use. The costs are those of today. The two families do not mix. Go through `Magnitude` and `BigBytes` or `LegacyBytes`, which keep all zeros.

### Bit operators on wide integers

```go
type Rights uint256

const (
    mayPay Rights = 1 << iota
    mayClose
    owner = Rights(1<<200 - 1)
)

func change(now, more Rights) Rights {
    now |= more & owner
    if now&mayClose != 0 {
        now &^= mayPay
    }
    return now ^ 1
}
```

- `& | ^ &^`, `&= |= ^= &^=` and the complement `^x` take uint72 to uint512, every width between them, and types over these. They mean the same as for uint64. The result keeps the type, and they cannot fail.
- Both values have one type. A literal and a constant without a type take that of the other one. So does an expression such as `1 << 200`.
- uint8 to uint56 have them too, see [arithmetic on every width](#arithmetic-on-every-width). Fixed-point values have none: E_TYPE. Neither have biguint and legacyuint, because their values have no fixed length. Use `BytesAnd`, `BytesOr`, `BytesXor` and `BytesNot` on `Magnitude(x)`.
- An operator costs 6 units in AVM 13, and `^x` 4. In AVM 14 each is 1 and 1 more for each 32 bytes begun. `x &^ y` is `^y` and `&`.

### Comparing records, arrays and text

```go
type Point struct { X, Y uint64 }

func classify(p, q Point, names [2]string, kind string) uint64 {
    if p == q || p == (Point{X: 1, Y: 1}) || names == [2]string{"a", kind} {
        return 1
    }
    switch p {
    case Point{X: 2, Y: 2}, Point{X: p.Y, Y: p.X}:
        return 3
    }
    switch kind {
    case "buy", "sell":
        return 2
    }
    kind += "!"
    return len(kind)
}
```

- `==` and `!=` compare two records or two arrays `[N]T` of one type by value, as in Go: they are equal if every field and every element is. It is one instruction, because a value has one encoding only. A literal of a record needs parentheses in the header of an `if`, as in Go.
- A growing array `[]T` has no `==`, nor has a type that contains one: E_TYPE. This is Go's rule for slices. `Encode(xs) == Encode(ys)` compares two of them by value. Bytes and strings do compare. **Differs from Go**, whose `[]byte` has no `==`.
- **A text in quotes** is bytes when nothing else says so: `x := "abc"` is bytes. **Differs from Go**, where it is a string. Where a string is expected it is one: next to a string in `==`, `!=` and `+`, in an assignment, a declaration with a type, a literal, an argument, a result, a key and a `case`. So is a constant without a type that stands for a text, and a sum of texts. It adds no code.
- A variable keeps its type: after `x := "abc"` write `string(x)` for the string, or declare `var x string = "abc"`.
- Text has no order: `<` is E_TYPE for string and bytes.

### Bytes and numbers

- `Itob(n)` gives the eight big-endian bytes of a uint64. `Btoi(b)` reads up to eight bytes, none as zero, and fails for more.
- `AsAddress(b)` fails unless b has 32 bytes. `AddressBytes(a)` gives them back. `Zero()` is the zero address.
- `Len(v)` is the number of bytes of bytes or a string, or of the elements of an array, as a uint64. `len` is the same.
- `Extract(b, start, n)` gives exactly n bytes, also none. `Replace(b, start, part)` gives b with that range overwritten, at the same length. Both fail if the range does not lie in b. A sum of start and n above uint64 does not wrap.
- `ByteAt(b, i)` is one byte as a uint64. Offsets, lengths and indices are uint64.
- `AsString(b)` and `StringBytes(s)` are [`string(b)` and `bytes(s)`](#text-and-characters). `ValidUTF8(b)` tells whether b is well-formed UTF-8, in a loop that costs budget for each byte.

The [index](INTRINSICS.md#signatures) lists all operations, also those for bits, roots, powers and hashes.

### Text and characters

```go
func upper(name string) string {
    text := bytes(name)
    for i := range len(text) {
        if c := text[i]; c >= 'a' && c <= 'z' {
            text = SetByte(text, i, ByteAt(text, i)-'a'+'A')
        }
    }
    return string(text)
}

func decimal(n uint64) string {
    text := Itob(n%10 + '0')[7:]
    for n >= 10 {
        n /= 10
        text = Itob(n%10 + '0')[7:] + text
    }
    return string(text)
}
```

- `string(b)` of bytes is `AsString(b)` and `bytes(s)` of a string is `StringBytes(s)`. Both keep every byte and add no code. As in Go, `string` does not check for UTF-8. `ValidUTF8(b)` does.
- The way back is `bytes(s)`, or `[]byte(s)` as in Go. Both give `bytes`. **Differs from Go:** in every other place `[]byte` is E_TYPE, write `bytes`. `[]uint8` is a [growing array](#growing-arrays) here, which has its length in front of the elements, so `[]uint8(s)` is E_SYNTAX.
- `string(n)` of a number is E_TYPE. In Go it is the character with that number and not its digits, which `go vet` reports. The function `decimal` above gives the digits. `bytes(n)` of a number or an address is E_TYPE too: write `Encode(n)`.
- A text in quotes is bytes, and a string [where one is expected](#comparing-records-arrays-and-text). `StringBytes("ALGO")` is `"ALGO"`. A value or constant of type bytes is no string.
- A character such as `'a'`, `'\n'` or `'\x7f'` is a number without a type, like 97. It is a uint64 unless the place asks for another number type. It works in constants, cases, array literals and calculations, and `'b' - 'a'` is 1.
- **Beyond ASCII** a character is its code point, as in Go. `'é'` is 233 and fits uint8, but the text `"é"` has two bytes, 0xc3 and 0xa9, and neither of them is 233. `'€'` is 8364: a uint64 holds it, and for uint8 it is E_TYPE. Compare text beyond ASCII as bytes, as in `text[i:i+2] == "é"`.

### Slices

The slices of Go work on bytes and on arrays whose elements have a fixed size.

```go
b[i:j]    // the bytes from i up to, but not including, j
b[i:]     // from i to the end
b[:j]     // the first j
b[i]      // one byte, as a value of type byte
xs[i:j]   // the same for an array: a []T with copies of the elements
```

- **Bounds.** A slice traps unless `i <= j` and `j` is at most the length. `i == j` gives an empty value, also at the end. `b[i]` traps unless `i` is below the length. Bounds are uint64, so `-1` is no bound.
- **Order.** The value is evaluated first, then `i`, then `j`. After that comes one check of both bounds. A constant pair in the wrong order, such as `b[3:2]`, traps when it runs, like any other constant operation that fails.
- **Copies.** A slice is a new value. Nothing shares memory with it, so there is no capacity and no `b[i:j:k]`, which is E_SYNTAX. Nothing can be assigned to `b[i]` or `b[i:j]`. Use `SetByte` or `Replace`.
- **Bytes.** `b[i]` has type `byte`, as in Go, and compares with literals: `b[0] == 0x41`. `ByteAt(b, i)` is the same as uint64. `b[i:i+1]` is the same as bytes.
- **Arrays.** `[N]T` and `[]T` both give `[]T`. `[N]byte` gives bytes. Arrays of bool, or of elements with a dynamic part such as string, have no slices: E_TYPE.
- **Strings.** A string has no slices and no index: E_TYPE. Positions count bytes, so a cut could split a character and leave an invalid string. Write it with conversions: `string(bytes(s)[i:j])`. The two conversions produce no code and do not check the result. `ValidUTF8` does.

Constant bounds use the immediate forms of the AVM. No slice takes more bytes than the `Extract` for the same range.

Python moves bounds into range where TealGo traps, and so does PuyaPy: `b[2:9]` of five bytes gives three bytes there. TealGo has no built-in for that. Two short lines do the same:

```go
to := min(j, len(b))
part := b[min(i, to):to]
```

### Growing arrays

```go
xs := []uint64{}
xs = append(xs, 7)                // one or more elements
xs = append(xs, a, b)
xs = append(xs, ys...)            // all elements of another []uint64
rest, last := Pop(xs)             // the array without its last element, and that element
```

Arrays are values in TealGo, so nothing changes in place. `append` and `Pop` return a new array, and every copy of the old one stays as it was.

- `append` takes a `[]T` and at least one `T`, or two `[]T` with `...` after the second, which can have another name. T is any element type. A literal takes the type of the element. `[N]T`, bytes and strings are E_TYPE. Join bytes with `+`.
- `Pop` takes a `[]T` and returns `([]T, T)`. It traps if the array is empty. Assign both results, `xs, _ = Pop(xs)` or `xs, x = Pop(xs)` if `x` exists.
- **Order.** The operands are evaluated from left to right before the array is built.
- **Limit.** The encoding of an array has at most 4,096 bytes, two of them for the count. `append` traps beyond that, at 511 elements of uint64 or 32,752 of bool. The count of 65,535 can never be reached.
- The result of `append` must be used, as in Go. For slicing `xs[i:j]` see [Slices](#slices).
- A function of the contract with the name `append` or `Pop` takes precedence. `avm.append` and `avm.Pop` always mean the built-in ones.

**Cost.** An array lies in its ARC-4 encoding. Appending an element of fixed size costs about 12 units besides the element itself, whatever the length of the array. `Pop` costs about 25. With elements of variable size all offsets move, which takes 60 to 70 units in AVM 14, and in AVM 13 about 35 more for each element. `append(xs, ys...)` costs as much as one element, except for bool, where each element of ys costs about 40.

Of these 12 units, 10 keep the count up to date. A loop that only collects can save them. It joins bytes and puts the count in front at the end:

```go
all := ""
for i := range n {
    all += Itob(price(i))
}
xs := Decode[[]uint64](Itob(n)[6:] + all)
```

### Searching and joining

| Call | Result |
|---|---|
| `HasPrefix(v, part)`, `HasSuffix(v, part)` | bool: whether `v` starts or ends with `part` |
| `Contains(v, part)` | bool: whether `part` stands anywhere in `v` |
| `Join(xs, sep)` | All elements of `xs` in order with `sep` between them. No separator stands before the first or behind the last |
| `a + b` for strings | Concatenation, as for bytes |

- The operands are both bytes or both string, and the elements of `Join` have the type of `sep`. A text in quotes as the second one takes the type of the first, as in `HasPrefix(name, "nfd.")`. Anything else is E_TYPE.
- Every value starts with, ends with and contains the empty value. A `part` longer than `v` gives false.
- To look for one byte, search for a value of length one: `Contains(b, "x")`, or `Contains(b, Encode(c))` if `c` is a byte.
- `Join` takes `[N]T` and `[]T`. No elements give an empty result, one element gives that element alone.
- `Join` and `+` trap if the result has more than 4,096 bytes. The three searches never trap.
- They have no effects and work in every program, also in readonly methods, clear programs and signature programs.
- A function of the contract with one of the four names takes precedence.

**Cost.** `HasPrefix` and `HasSuffix` cost about 20 units for any length. `Contains` tries each place from the last one down, at 13 or 14 units each, so a value of 1,000 bytes that does not contain `part` costs about 13,000 units. `Join` costs about 27 units for each element. The compiler adds no budget by itself, see [`EnsureBudget`](#opcode-budget).

The proven bounds follow what is known about the length. For `Contains(b[:64], part)` or after `Assert(len(b) <= 64)` the bound is about 940 units. Without a limit it is that of 4,096 bytes, for an argument too. For `Join` an unknown number of elements counts as 1,024, the most that fit into a value.

All uses of a search share one routine. The source map gives a failure inside `Join` the place of the first use.

### Built-in functions of Go

```go
const reason = "too late"

func payout(amount uint64, limit uint64, memo bytes) uint64 {
    if global.LatestTimestamp > 2_000_000_000 {
        panic(reason)
    }
    Assert(len(memo) <= 32, "memo")
    return min(amount, limit, 1_000_000)
}
```

- `len(x)` is `Len(x)` for bytes, strings and arrays. The result is a uint64. Of a constant text it can stand [in a constant](#constant-declarations).
- `min` and `max` take two or more numbers of one fixed unsigned or fixed-point type, or biguints. The result has that type. Constants take it from the other arguments in any order: `min(1+2, small)` is `min(small, 1+2)`. A call that has only constants counts as one, as in `min(9, max(low, 3), small)` for a constant low. Every argument is evaluated once, from left to right. The result is that of `a := x`, `b := y` and `if b < a { a = b }`, but the program selects one of two values and has no jump.
- `panic("text")` is `Trap()` and ends its path. The text is in the source map only, like that of `Assert`, so it adds no bytes. It is a string literal, a string constant, a sum of these such as `"the vote " + closed`, or a [declared error](#named-errors), also in `Assert(ok, reason)`. The texts of an error can be such sums too. There is no `recover`.
- A function, constant, type or variable of the source with one of these names takes precedence, in shared packages too. `avm.len`, `avm.min`, `avm.max` and `avm.panic` always mean the built-in ones.

## Statements

A statement is a declaration, an assignment, `x++`, a call without a result, `if`, `switch`, `for`, `return`, `break`, `continue` or a block. Anything else is E_SYNTAX.

### Variables

**Variables.** `var` works in functions. Without a value the variable has the zero value of its type.

```go
type Bid struct {
    Amount uint64
    Note   string
    Marks  [3]uint8
}

func bids(amount uint64) Bid {
    var count, total uint64
    var last = amount
    var (
        seen bool
        best Bid
    )
    if !seen && last > total+count {
        best = Bid{Amount: last} // no note and three marks of zero
    }
    return best
}
```

- The zero values are 0, false, empty bytes, an empty string, the zero address, `Big(0)`, `Legacy(0)`, an empty `[]T`, and arrays and records of them. A [`cell`](#built-in-types) has none, so it needs a value: `var c cell = x`. A [transaction](#transactions-in-private-functions) is no variable, and `h := Group(i)` only gives it a name.
- `var a, b uint64` makes the program of `a, b := 0, 0`. Two declarations, one for each name, can put the variables into other scratch slots.
- `var x T = v` gives the literal `v` the type T. It does not convert a value of another type.
- Outside of functions `var` declares storage and [errors](#named-errors) only. A group can hold both, one name to a line. The comment above a line belongs to its name and reaches clients. The comment above the group does not.

```go
var (
    // Sum of all payments.
    paid  = Global[uint64]("p")
    marks = BoxMap[address, uint64]("m")

    ErrClosed = errors.New("closed")
)
```

`:=` declares at least one new name. The other names on its left must be variables of the same block, and keep their type: after `price := 1` the statement `price, ok := feed.Get()` sets `price` and declares `ok`. A parameter belongs to the block of the function. A name of a block around it is E_NAME. The right side still sees the old names. A variable exists from its declaration to the end of its block. Parameters are variables.

### Assignment

- `x = y` needs a variable that exists and a value of its type. `a, b = b, a` evaluates all values first, from left to right, and then writes. One call can give all values. A variable twice on the left is E_NAME. `_ = x` evaluates x and drops it.
- `row.Amount = x` and `list[i] = x` change one field or element of a variable, a parameter or a named result, at any depth: `rows[i].Legs[2].Asset = 7`. The old value is copied with the change. No other copy, nor the caller, nor the storage sees it. The indices run once, from left to right, each with its check of the bounds, and then the right side.
- Not assignable are the variables of a loop, transactions and references, `b[i]` of bytes, results and literals.

A function that gets an array works on its own copy:

```go
type Row struct {
    Amount uint64
}

func scale(rows [4]Row, factor uint64) [4]Row {
    for i, row := range rows {
        rows[i].Amount = MulDiv(row.Amount, factor, 100)
    }
    return rows
}
```

### Assignment with an operator

`x op= y` is `x = x op y`, for `+ - * / % & | ^ << >> &^`.

```go
paid += amount
rows[n].Amount *= 2
note += "!"
flags &^= 4
count++
```

- The types are those of the plain operator: `+=` also joins bytes and strings, and the arithmetic ones take two biguints or two legacyuints. `x++` and `x--` take every unsigned integer.
- The left side is a local variable, a parameter, or a field or element of one. Its indices are evaluated once, from left to right, before the right side. `rows[next()].Amount += x` calls `next` once and makes the same program as `i := next()` and `rows[i].Amount = rows[i].Amount + x`.
- The left side can also be a value in [storage](#storage-like-variables-and-maps). So can a [part of a box](#large-boxes-and-parts), `rows.Part(k).Amount += x`. The result of any other method, such as `total.Must()`, is E_TYPE.
- `a &^ b` is `a & ^b`, for uint64 and [wide integers](#bit-operators-on-wide-integers).

### Assigning to several elements

```go
type Slot struct { Low, High uint64 }

func order(xs []uint64, i, j uint64, s Slot) ([]uint64, Slot) {
    if xs[i] > xs[j] {
        xs[i], xs[j] = xs[j], xs[i]
    }
    if s.Low > s.High {
        s.Low, s.High = s.High, s.Low
    }
    i, xs[i] = xs[i], j    // writes to the element that i named before
    return xs, s
}
```

- A target is a variable, a field or an element of one, a [value in storage](#storage-like-variables-and-maps), a [part of a box](#large-boxes-and-parts) or `_`, in any mixture. `v, ok = m[k]` and a call with several results take the same targets.
- **The order is Go's.** First the indexes on the left, then the values on the right, each from left to right and each once. Then the writes, from left to right. If two targets are the same element, the last one stays.
- A target cannot be a part of another one, as in `xs, xs[0] = ys, 1`: E_TYPE. **Differs from Go**, which writes to the old slice there. Two elements `rows[i]` and `rows[j].Low` count as such, since `i` can be `j`. Write two statements.
- `:=` declares names only.
- Each write to a variable makes a new value of it, so a swap in an array is two writes, no cheaper than the three statements with a variable in between.

### if

A short declaration, an assignment or a call can stand before the condition, and `else if` needs no braces.

```go
if balance, ok := balances[who]; ok {
    paid = balance
} else if balance, ok := deposits[who]; ok {
    paid = balance + 1
} else if part := amount / 10; part > 5 {
    paid = part
} else {
    paid = amount
}
```

- `if v := f(x); v > 5 { … }` gives the same program as a [block](#loops-without-a-name-and-blocks) with the two parts, `{ v := f(x); if v > 5 { … } }`. On a line before the `if`, without the block, `v` keeps its place until the end of the block around it. Variables declared later can then get other scratch slots, so the program can have other bytes. The names of the first statement exist in the condition, the body and every `else`, and are free again afterwards. A call there has no result, as in `if settle(); debt > 0`. One that ends its path, such as `panic("x")`, is E_FLOW.
- The first statement of an `else if` can declare the names of the `if` and `else if` before it again, also with other types. Its condition, its body and every `else` after it see the new ones, and its right side still sees the old ones. The program is that of a source with new names.
- **Differs from Go:** no other name hides one, as everywhere in TealGo. A statement in a body cannot declare `balance` again, and neither can an `else if` declare a name from outside of the `if`.

### switch

A `switch` evaluates its subject once and runs the one case that has its value. It can have a first statement too, with the rules of [`if`](#if), several values in a case, its default at any place or none, and no subject.

```go
switch kind := amount % 8; kind {
case 0, 1:
    paid = 1
default:
    paid = 2
case 5:
    if on {
        break
    }
    paid = 3
}
switch {
case amount > 100, on:
    paid = 4
case amount > 10:
    paid = 5
}
```

- **The subject is any value that `==` compares**, as in Go: integers of every width, fixed-point values, bool, string, bytes, address, biguint, and [records and arrays](#comparing-records-arrays-and-text) `[N]T`. A list `[]T` or a type that contains one is E_TYPE, as is a transaction. Bytes work too, **unlike in Go**.
- **Equal means the same as with `==`:** numbers of every kind have the same value, a biguint also with zeros in front. Texts, bytes and addresses have the same bytes. Records have equal fields and arrays equal elements, down to the last part.
- **A case is any value of the same type**: a constant, a variable, a literal such as `case Point{1, 2}, origin:`, or a call. For a biguint write `case Big(7):`. The subject is evaluated once, then the cases from left to right and from top to bottom, up to the first that is equal. What stands behind that one does not run, also not its calls. Two equal constants are an error, as in Go. Literals of records and arrays are no constants, so nobody compares them with each other. A literal of a record as the subject needs parentheses, `switch (Point{x, y}) { … }`.
- Without a subject each value is a bool: Go compares it with a `true` of that type, so a type of your own over bool needs `case bool(x):`. They are evaluated in the order of the source, up to the first that holds. The default runs if none does, wherever it stands. Without a default nothing happens then, and the switch does not count as the end of a function.
- `break` leaves the switch, `continue` goes on with the loop around it. There is no `fallthrough`.
- **Long form.** A switch on an integer or a text whose cases are all constants is one `match` instruction or one `switch` instruction for small numbers. The values of one case have the same target. If the values are in the program anyway, comparisons can take fewer bytes than a `match`. The optimizer then writes `if v == 0 || v == 1 { ... } else if v == 5 { ... } else { ... }` for a switch that has a case with several values. Every other switch is always such a chain, `if p == a { ... } else if p == b { ... }`. Its subject goes to a variable of its own first, unless it is the name of one that no case changes.

### Labels

`break` and `continue` can name a loop around them, and `break` also a switch.

```go
search:
for i := range 4 {
    for j := range 4 {
        if grid[i][j] == amount {
            paid = i*4 + j
            break search
        }
        if grid[i][j] == 0 {
            continue search
        }
    }
}
```

- A label stands before a loop or a switch, once in a function, and has to be used: E_NAME. A variable can have the same name. A label of a statement that is not around the jump is E_FLOW. There is no `goto`.
- The rules for the end of a function, for [bounds](#bounds) and for an open inner group are those of any other jump out of a loop. A loop without a condition goes on behind it if a `break` with its label leaves it.
- These jumps have no longer form. Neither has a `break` that leaves a switch. The optimizer makes the same program as without the jump where one can write that. `-O 0` keeps each jump where it stands.

### Loops

```go
for i := 0; i < 200; i++ { visit(i) } // from 0 to 199
for i := range 200 { visit(i) }       // the same
for i, v := range row { add(i, v) }   // the elements of an array
```

- The index is a uint64. It and the element cannot be assigned in the body. They are new names and end with the loop. With one name `range` gives the index. `_` can stand for one of two.
- `range` evaluates its array once and takes a copy of each element, so a change of the variable in the body does not count.
- `break` leaves the nearest loop or switch, `continue` goes on with the next turn of the nearest loop.
- A bound tells how often a loop runs at most and not whether the budget is enough for it. No loop is written out and none gets budget by itself, see [`EnsureBudget`](#opcode-budget).

### Loops that end at run time

```go
for debt > 0 && round < 10 {      // the condition is evaluated before each turn
    debt, round = settle(debt), round+1
}
for i := range len(data) {        // the number is evaluated once
    sum += ByteAt(data, i)
}
for i := 0; i < slots(); i++ {    // the bound is evaluated before each turn
    visit(i)
}
for _, row := range rows {        // rows may be []T
    total += row.Amount
}
for {                             // only break or return leaves it
    if done(at) { break }
    at = next(at)
}
```

All of them have the meaning of Go. `break`, `continue`, scopes and the rules for the names are those of [all loops](#loops).

- **Condition.** It is a bool. `continue` goes to the next evaluation. The loop has no variable of its own, so its body changes locals of the enclosing block.
- **Index.** The bound is a uint64. For `for i := range bound` it can also be a smaller integer or a type over one, and then `i` has that type, as in Go: with `n uint8` the loop `for i := range n` gives a `uint8`. The index starts at zero, rises by one and cannot be assigned. For others see [loops with a start and a step](#loops-with-a-start-and-a-step). In `for i := 0; i < bound; i++`, and in a loop with a start and a step, the bound is evaluated before each turn. It can read `i` and sees what the body has changed in variables and storage. In `for i := range bound` it is evaluated once, before there is an `i`. If it is a literal, also with a prefix as in `for range 0x10`, or the name of a constant, the number of turns is certain, also in parentheses.
- **Array.** The array is evaluated once. The loop visits the elements that it had then, also if the body changes the variable, appends or pops. For bytes see [loops over bytes](#loops-over-bytes). A string has no range.
- **End.** A loop without a condition ends its path like `return`, unless a `break` leaves it. What follows is then unreachable and E_FLOW. No other loop counts as the end of a function, whatever its condition.
- **Inner transactions.** The [rules for an open group](#explicit-inner-transactions) hold for every loop. A loop that ends at run time guarantees no turn, so its members do not count towards `InnerField`.

### Bounds

An endless loop runs until the budget is used up, and then the call fails. It is no error in the source.

The manifest shows a [bound](BUILD.md#resources) for each route, never a guess. A loop with an index has at most as many turns as the highest bound that the program lets through. State it with an ordinary assertion, which the program enforces:

```go
Assert(n <= 50, "too many")       // or: Assert(len(rows) <= 50, "too many")
for i := range n { visit(i) }     // at most 50 turns in the manifest
```

An `if` that leaves, `n % 50` and a value with a known range such as `len` work as well. An array without an assertion counts as many elements as fit in 4,096 bytes. A loop without an index has no bound that the compiler looks for. Then `cost`, `calls` and what else the loop adds to are `{"unknown": "a loop without a known bound", "at": [start, end]}`, and `at` is the head of the loop. To keep a bound, count the turns:

```go
for range 50 {
    if debt == 0 { break }
    debt = settle(debt)
}
Assert(debt == 0, "too many")
```

### Loops with a start and a step

```go
for i := first; i < last; i++ {      // from first, not from zero
    visit(i)
}
for at := 0; at < len(data); at += 40 { // the start of each row
    total += ExtractUint64(data, at)
}
```

- **Start.** It is evaluated once. The index has its type, uint64 or a type over it, and the bound and the step need the same one. A literal is a uint64: write `State(1)` for a type over it.
- **Bound.** It is evaluated before each turn. There is no turn if it is not above the start.
- **Step.** `i++`, or `i += k` with a constant k of 1 or more. It can be a constant expression such as `4 * 8` or `SizeOf[Row]()`. A step of zero or one that is known only at run time is E_TYPE.
- **A variable from before the loop** can count too: `for i = 0; i < n; i++`. It keeps its last value, so after a `break` it says where the loop ended. It is a variable, a parameter or a named result of type uint64 or a type over it, not a field and no storage. The index of a loop around it is none either: only its own loop changes it. Go allows that.
- The index cannot be assigned in the body, nor can such a variable. `continue` makes the step, `break` does not, and both can name the loop by its label.
- **Differs from Go:** a step beyond 64 bits fails the call. Go starts again at a small number. This can only happen with a bound close to the highest number.
- **Up only.** `i--`, `i -= k`, `i > b` and `i >= b` are E_SYNTAX. Use `for j := range n` and `n - 1 - j`, which cannot fail below zero. So are `i <= b`, for which `i < b + 1` stands, and every condition with more than the comparison. Test the rest in the body and leave with `break`.
- **Bounds.** The [bound in the manifest](#bounds) counts turns, not numbers: the highest limit less the lowest start that the program lets through, divided by the step and rounded up. After `Assert(n <= 80)` the loop `for i := 0; i < n; i += 8` has 10 turns. If start, bound and step are literals, also with a prefix or in parentheses, or names of constants, the number of turns is certain, also for `InnerField` after a loop that adds members.

The program is that of a variable before a loop with a condition. That one has no bound, and its `continue` skips the step.

### Loops over bytes

```go
func digits(b bytes) (n uint64) {
    Assert(len(b) <= 20, "length")
    for i, c := range b {
        Assert(c >= '0' && c <= '9' && (i > 0 || c != '0'), "digits")
        n = n*10 + uint64(c-'0')
    }
    return n
}
```

- `for i, c := range b` takes each byte of `b` in turn. `i` is a uint64 and `c` a byte. `for i := range b`, `for _, c := range b` and `for range b` leave out what is not used. `b` is evaluated once, and a change of it in the loop does not count.
- It gives the program of `for i := range len(b)` with `c := b[i]`, and has its [bound](#bounds): as many turns as an assertion about `len(b)` in front of the loop allows, else 4,096.
- **A string is E_TYPE.** In Go such a loop gives characters, which can have several bytes. Write `range bytes(s)` for its bytes. So is a text in quotes: `range bytes("abc")`.

### Loops without a name and blocks

```go
for range rounds { // as often as rounds says
    seed = Hash(sha256, seed)
}
{
    part := seed[:8]
    total += Btoi(part)
}
{
    part := total / 10
    total -= part
}
```

- `for range x` is `for i := range x` with an index that nobody reads. x is an integer of at most 64 bits, an array or a growing array, as in the [loop with an index](#loops), and is evaluated once. Everything else about the loop is the same, also its bound. x can be [bytes](#loops-over-bytes) too. There is no loop over a record. `for _, _ = range xs` is the same loop as `for range xs`, for whatever has elements. A number has one binding, so there it is an error.
- `for _ = range x` means the same. `for _ := range x` is E_SYNTAX, as in Go, because `:=` declares nothing there.
- A block in braces has names of its own. They end with it, and the next block can use them again, also with another type. **Differs from Go:** a block cannot declare a name from outside of it, as everywhere in TealGo. A `return` in a block ends the function, and `break` leaves the loop around it. A block takes no label.
- A block adds no code. Its variables give their places back at its end.

### Ends of paths

- `return`, `Reject()`, `Trap()`, `panic(...)`, `break` and `continue` end a path. So do a block and an `if` with an `else` if each of their ways ends, a `switch` with a default if each of its ways ends and no `break` leaves it, and a loop without a condition that no `break` leaves.
- A statement behind such an end is E_FLOW. **Differs from Go**, whose compiler takes it and only `go vet` reports it. A function with results must end on every path, else E_FLOW. One without results can run to its end.
- `Assert(false)` and a call of a function that always fails do not count as an end.

### Unused variables

A local variable that is declared and never used is E_FLOW, as in Go, and the measure is that of Go's own compiler. An assignment to the name alone is no use of it. `x++`, `x += y`, `x.F = y`, `xs[i] = y` and a call of a method on it are, and so is `_ = x`.

```go
kept, _ := two()          // _ for a result that nobody needs
for range 3 { n *= 2 }    // no index, no name
_ = kept
```

Parameters, receivers, named results, constants and package variables need no use. A function with another error is not searched, because the repair of that one can use the variable.

## Functions and methods

### Private functions

A function without a directive is private and has a small first letter.

- Its parameters and results are the values of a contract: numbers, bool, bytes, string, address, `biguint`, `legacyuint`, records, arrays and types over them. A parameter can also be a [transaction of the group](#transactions-in-private-functions). References, `Raw` and `cell` are E_ABI, and so is a transaction as a result.
- It can have several results. As in Go a call can give all arguments of another one: `pay(quote(n))` for a `quote` with as many results as `pay` has parameters. This works for functions, also generic ones, and for methods that do not change their receiver. Built-in functions, [typed calls](#typed-calls) and methods with a `*` receiver need a statement for the results first.
- There is no `...` parameter, and a function is no value.
- A parameter that the function does not need can have the name `_`, or several of them, also in a method and a generic function. The argument is evaluated all the same. An entry point needs a name for each, because clients see them.
- A function that reaches itself is E_CYCLE.

**Results with names.** They are variables that start as zero, and `return` alone returns them.

```go
func split(amount uint64) (part uint64, ok bool) {
    if amount < 10 {
        return
    }
    part = amount / 10
    ok = true
    return
}
```

- `return a, b` still works. A name is not `_`. A function that ends without `return` is E_FLOW, as in Go.
- The names do not reach clients, since ARC-56 has no place for them. A raw result has no name, and neither have the results of an [interface for typed calls](#typed-calls).

### Transactions in private functions

A function can take a transaction of the group, with the same types as a method: `txn pay axfer appl acfg afrz keyreg`.

```go
var token = Global[uint64]("token")
var total = Global[uint64]("total")

// received checks a transfer to this application.
func received(tokens axfer) uint64 {
    Assert(tokens.AssetReceiver == app.Address, "receiver")
    Assert(tokens.XferAsset == token, "asset")
    kept(tokens)
    return tokens.AssetAmount
}

func kept(t txn) { Assert(t.RekeyTo == Zero(), "rekey") }

//tealgo:method
func Deposit(fee pay, tokens axfer) {
    kept(fee)
    total += received(tokens)
}
```

- **The type says what is checked.** A parameter of type `axfer` takes only another one of type `axfer`, of a method or of a function, so the transaction has this type for certain. A parameter of type `txn` takes every transaction: each of these, `txn` itself, `Group(i)` and a name for it, as in `h := Group(i)`. `Group(i)` for an `axfer` is E_TYPE, because nothing has checked it.
- What the function gets is the place in the group, so it costs what an index of type uint64 costs. It can only read [fields](#fields) and pass the transaction on. A transaction is no value: it is no result, no variable, no part of a record or an array, and `==` does not compare it.
- `check(txn)` passes the transaction that runs or signs the program. An index is E_TYPE, and the message names the transaction to pass, `p` for `p.GroupIndex` and `Group(i)` for `i`.
- It works in [packages](#packages), for [methods](#methods) of a type and next to type parameters, as in `func paid[T any](p pay, x T)`. A type parameter itself cannot be a transaction.
- The checks of [`tealgo vet`](VET.md) and of [signature programs](#decisions-about-the-account) count what the function tests.

### Methods

A type that the source [declares](#declared-types) can have methods: a record, and a name for a number, bool, string, bytes, address or an array.

```go
type State uint64

const Open State = 1

func (s State) Next() State { return s + 1 }

type Position struct {
    Amount uint64
    State  State
}

// Value is what the position is worth at a rate.
func (p Position) Value(rate uint64) uint64 {
    return MulDiv(p.Amount, rate, 1_000)
}

var positions = BoxMap[address, Position]("p")

func total(rows [2]Position, who address) uint64 {
    Assert(rows[0].State.Next() == Open)
    return rows[1].Value(5) + positions[who].Value(2)
}
```

- **Long form.** A method is a private function with the receiver as its first parameter. `p.Value(rate)` makes the program of `value(p, rate)` with `func value(p Position, rate uint64) uint64`.
- It can be called on any value of the type: a variable, a field or an element, a result, a stored value, a literal, a constant. The receiver is evaluated first, then the arguments from left to right, each once. The method works on a copy.
- A type cannot have two methods of one name, or a method with the name of a field. Methods of different types can have the same name. A method can also be called like a function, a constant, storage or a built-in operation. No name has a special meaning, also not `String`.
- A receiver that the method does not need can have the name `_` or none, also with `*`: `func (Position) Unit() uint64 { return 1_000 }`. It is evaluated all the same.
- A method belongs to the package that declares its type. Other packages can call it if its name starts with a capital letter.
- The listing and the source map call it `Position.Value`, or `shares.Position.Value` if package `shares` declares it.
- A method takes no directive, because an entry point is a plain function. Built-in types such as uint64 and `[4]byte` have no methods, declare a type over them.
- There are no method values: `f := p.Value` and `Position.Value` are E_TYPE. A record cannot embed another one, and a method that calls itself is E_CYCLE.

### Methods that change a variable

With `*` in front of the type a method changes the variable that it is called on.

```go
type Account struct {
    Balance uint64
    Moves   uint64
    Last    [2]uint64
}

func (a *Account) Add(amount uint64) {
    a.Balance += amount
    a.Moves++
}

// Take pays out at most the balance.
func (a *Account) Take(amount uint64) (paid uint64) {
    paid = min(amount, a.Balance)
    a.Balance -= paid
    a.note(paid)
    return
}

func (a *Account) note(amount uint64) { a.Last = [2]uint64{amount, a.Last[0]} }

func (a *Account) Reset() Account {
    old := *a
    *a = Account{}
    return old
}

var accounts = BoxMap[address, Account]("a")

func move(from address, rows [2]Account, amount uint64) uint64 {
    own := accounts[from]
    paid := own.Take(amount)
    accounts[from] = own

    rows[1].Add(rows[0].Take(paid))
    return rows[1].Reset().Balance
}
```

- **Long form.** The function takes the value and returns the new one behind its other results. `a.Add(x)` is `a = add(a, x)`, and `paid := a.Take(x)` is `paid, a := take(a, x)`. For a part of a variable `n := rows[i].Take(x)` is `v, row := take(rows[i], x)`, `rows[i] = row` and `n := v`. A call inside of an expression is like one on the line before, with its result in a variable.
- It can be called on a local variable, a parameter, a named result, and on a field or an element of one. In a method that has a pointer itself, `a.note(paid)` and `a.Last[0]` work on the variable behind it.
- `a.Balance` reads and writes the field, `*a` reads or replaces the whole value. `a` alone cannot be passed on, stored, compared or returned. For a number type `*s` is the number, as in `*s += 1`.
- **Order as in Go.** The indices of the variable come first, then the arguments. Then the receiver is read, the body runs, the new value is written, and the results are used. So `p.Add(p.Take(1))` adds to what `Take` left. In `rows[i].Balance = rows[j].Take(1)` the assignment keeps what `Take` changed, also for equal `i` and `j`.
- Go does not say whether a variable is read before or after a call in the same expression, such as `p.Balance + p.Take(1)`. **TealGo reads from left to right**, so this one has the balance from before the call.
- E_TYPE for a stored value: copy it to a variable, change that and write it back, as above. E_TYPE also for loop bindings, constants, results and literals, which have no place that could change. Go allows loop bindings here.
- There are no other pointers. `&x`, a pointer as a parameter, field, result or variable, and `nil` are errors.

### Generic functions

A function can have type parameters. The build has one private function for each set of types that the source uses.

```go
type Shares uint64

type Quote struct {
    Price uint64
    Asset uint64
}

type Amount interface{ ~uint64 | ~uint128 }

// clamp works for uint64, uint128 and all types declared over them.
func clamp[T Amount](v, low, high T) T { return max(low, min(v, high)) }

func pick[T any](first bool, a, b T) T {
    if first {
        return a
    }
    return b
}

func index[T comparable](list []T, v T) (at uint64, found bool) {
    for i, x := range list {
        if x == v {
            return i, true
        }
    }
    return
}

func example(s Shares, n uint64, a, b Quote, who []address) uint64 {
    s = clamp(s, 1, 1000)
    n = clamp(n, 1, uint64(s))
    best := pick(a.Price < b.Price, a, b)
    at, found := index(who, txn.Sender)
    Assert(found, "unknown account")
    return best.Price*n + pick[uint64](at > 3, 1, 2)
}
```

- **Long form.** One function for each set of types, with the types written out. Listings and maps name them `clamp[Shares]` and `clamp[uint64]`.
- **Constraints.** A constraint is `any`, `comparable`, or a list of types with `|`, such as `[T uint64 | Shares | Quote]`. An `interface` with such a list on one line gives it a name, which another list can contain and a package can export. `any` and `comparable` stand alone. A constraint is no type for values.
- **`~uint64` stands for uint64 and every type declared over it**, such as `type Shares uint64`, also one that only the contract knows when the function is in a package. So does `~` before any other number type, bool, string, bytes and address. Go also takes `~[]T` and `~struct{…}`, here they are refused.
- **A type parameter is a type of its own, as in Go**, also if its constraint lists only one type. `func f[T bool](x T) bool { return x }` is E_TYPE, and `return bool(x)` is right. The same holds for assignments, arguments, fields, results and both sides of an operator. The way back is `T(y)`. `bytes`, `address`, `biguint` and the wide numbers are types with a name in this sense. Numbers, texts in quotes and truths without a type fit T without one, such as `x + 1` or `x == y`. An array type without a name, such as `[3]uint64`, fits a T over it and the other way round. A conversion changes no bytes and costs nothing.
- **T is no type of a constant**: `const c T = 1`, `const c = T(1)` and `[T(2)]uint64` are E_TYPE. A `case x:` in a `switch` without a value needs `bool(x)`.
- **The declaration is checked for each type of its constraint**, called or not, so `a > b` is E_TYPE for `[T uint64 | bool]`. The text ends with the type that has no such operation. `for i := range v` over a number needs a constraint whose types are over one and the same type, as in Go. With several type parameters the check changes one of them at a time and keeps the first type of the others. Any other set is checked when it is used, and an error in it stands at the call.
- With `any` a value can be passed, stored in variables and arrays, returned, encoded and decoded, and there is `var v T`. `comparable` adds `==` and `!=`, for all types but growing arrays and what contains one. As in Go a record behind a type parameter has no fields and no methods, not even if the constraint lists only records. If it lists one, `Position(v).A` reads a field.
- **Types come from the arguments**, also from the elements of an array for a parameter like `list []T`. Numbers, texts in quotes and truths without a type, and expressions over constants such as `1 + 2`, take the type that the other arguments give, whether they stand before or behind them, and `uint64`, bytes or bool if none does. The call can name the types, all of them or the first ones: `pick[uint64](c, 1, 2)`. It has to if no argument tells the type.
- If the types of a constraint have different forms, such as `[T []uint64 | [3]uint64]`, there is no literal `T{…}`, no slice and no `range` of a T, as in Go.
- A generic function that reaches itself through other generic functions is E_CYCLE at once, whatever its types.
- An entry point and a method have no type parameters, and neither have types.

## Storage

The storage of a contract is declared outside of functions as `var name = Constructor[types](key)`. The key is a [constant expression](#constant-declarations) of type bytes, such as `"t"`, `prefix + "t"`, `FromHex("00ff")` or the name of a constant. A text of type string is E_TYPE, write `bytes(name)`. All rules for keys, the manifest and the interface see the text that comes out. The declaration writes nothing and runs no code, and another name in the source leaves the key as it is.

| Declaration | Storage |
|---|---|
| `Global[T](key)`, `Local[T](key)` | One value for the application, or for each account that has opted in |
| `GlobalMap[K, V](prefix)`, `LocalMap[K, V](prefix)` | [Many values in state](#maps-in-state) |
| `Box[T](name)`, `BoxMap[K, V](prefix)` | [One box](#single-boxes), or one for each key |

Such a name is no value. It cannot be passed, returned, copied or compared.

### Storage like variables and maps

A value in storage can be read and written by its name, and an entry of a map by its key. Every form stands for a [method](#global-and-local-state) of the storage and makes the same program, apart from `=` on a box whose [value can have any length](#a-value-of-another-length). Both can be mixed.

```go
type Row struct {
    Amount uint64
    Open   bool
}

var total = Global[uint64]("t")
var credits = Local[uint64]("c")
var balances = BoxMap[address, uint64]("b")
var marks = LocalMap[uint64, uint64]("m")
var rows = BoxMap[uint64, Row]("r")

//tealgo:method
func Move(to address, amount uint64) uint64 {
    from := txn.Sender
    balances[from] -= amount                           // fails if there is no entry
    balances[to] = balances.GetOr(to, 0) + amount      // the entry can be new
    credits++                                          // of the sender
    credits[to] = 0                                    // of another account
    if mark, ok := marks[from][7]; ok && mark > 5 {
        delete(marks[from], 7)
    }
    total += amount
    return total
}

//tealgo:method
func Close(id uint64) {
    row := rows[id]
    row.Open = false
    rows[id] = row
}
```

| Form | Method | `Global`, `Box` | `Local` | `BoxMap`, `GlobalMap` | `LocalMap` |
|---|---|---|---|---|---|
| Value | `Must` | `total` | `credits`, `credits[who]` | `balances[k]` | `marks[who][k]` |
| `= x` | `Set`, and in a box [any size](#a-value-of-another-length) | `total = x` | `credits = x`, `credits[who] = x` | `balances[k] = x` | `marks[who][k] = x` |
| `op= x`, `++`, `--` | `Must`, then as `=` | `total += x` | `credits += x`, `credits[who] += x` | `balances[k] += x` | `marks[who][k] += x` |
| `v, ok` | `Get` | `total.Get()` | `credits[who]` | `balances[k]` | `marks[who][k]` |
| `delete` | `Delete` | `total.Delete()` | `delete(credits, who)` | `delete(balances, k)` | `delete(marks[who], k)` |

- **A missing entry fails, unlike in Go.** `balances[k]` traps if there is no entry, and so does `total` before its first write. Go gives zero there, which in a contract hides a wrong key. Use `v, ok := balances[k]` if the entry can be missing. A counter that may not exist yet is `balances[k] = balances.GetOr(k, 0) + x`.
- `Local` without an index is the state of the sender. With an index it is that of the account. A `LocalMap` always names the account first, like a map of maps in Go.
- `v, ok` works with `:=`, `=` and `var`, in the first statement of `if` and `switch`, and with `_` for either name. A name without an index has no such form. Use `Get` or `Exists`.
- `delete` drops the result that `Delete` has for boxes. A function, constant, type or variable of the source with the name `delete` takes precedence, and `avm.delete` always means the built-in one.
- **Order.** `balances[k] op= x` evaluates `k` once, reads the old value, evaluates `x` and writes. It is `balances.Set(k, balances.Must(k) + x)` if `k` is the name of a variable or constant or a literal, and `i := k` goes before it for any other key. So `balances[next()] += x` calls `next` once.
- **Several targets.** `balances[a], balances[b] = balances[b], balances[a]` evaluates the keys, then all values, and then writes from left to right. It is `v, w := balances.Must(b), balances.Must(a)` and the two calls of `Set`. Local variables can stand between the targets. If the statement changes a variable that is also a key, the key has the old value, as in Go.
- **A part of a value can be read, but not assigned.** `rows[k].Amount` and `lists[k][i]` read the whole value and then its part. `rows[k].Amount = x` is E_TYPE, as in Go. This also holds for the value of a single box. Read the value into a variable, change that and write it back, or use [`Part`](#large-boxes-and-parts) for a box, as in `rows.Part(k).Amount = x` and `rows.Part(k).Amount += x`. Reading with `Part` is cheaper too if the value is large.
- A [method](#methods) of the type can be called on what is stored: `rows[k].Full()`, and `state.Next()` for a single value. If the storage has a method with that name, it takes precedence. These are `Must Get GetOr Exists Set Delete Create Part Other`, all of them for state too. A name that storage gets later gives way to the method of the type. A method that changes its receiver needs a variable: E_TYPE.
- If a statement calls a method that changes a variable, keys keep the value that they had before: `marks[s], x = s.Next(), k` writes under the old `s`.
- `rows.Other(app)[k]` is the entry of [another application](#boxes-of-other-applications) in all of these forms.
- A map in storage is no value of its own. It cannot be passed, compared, copied or returned, has no `len`, and `range` cannot list its entries: E_TYPE. Keep the number of entries or an array of the keys in storage if you need them.
- The checks are those of the methods. An assignment to storage in a readonly method is E_READONLY, also in a function that the method calls, and any use of a box in a clear program is E_CLEAR.

### Global and local state

```go
var admin = Global[address]("admin")
var credits = Local[uint64]("credit")
var positions = BoxMap[address, uint64]("position:")

func credit(who address, amount uint64) {
	previous := credits.GetOr(who, 0)
	credits.Set(who, previous+amount)
	positions.Set(who, amount)
}
```

`Global[T]` and `Local[T]` hold uint64, bytes, address and types over them. For `Local` the account is the first argument of each method. Arguments are evaluated once, from left to right.

| Method | Stands for | Result |
|---|---|---|
| `g.Must()` | `GMust[T](k)` | The value. A missing entry fails |
| `g.Get()` | `GLookup[T](k)` | The value and whether it is there |
| `g.GetOr(v)` | `GGetOr[T](k, v)` | The value, or v, which is always evaluated |
| `g.Exists()` | `GExists(k)` | Whether it is there, of any kind |
| `g.Set(v)` | `GPut(k, v)` | |
| `g.Delete()` | `GDelete(k)` | |

A value of the other kind, or an address that has not 32 bytes, fails when it is read. Two entries of one scope with the same key are E_SCHEMA, and so is a key above 64 bytes. Global and local state can have the same key.

### Schema

The contract reserves its slots when it is created. Each `Global` and `Local` is one slot, also one that nothing uses: an integer slot for uint64, a byte slot for bytes and address. The local ones count for each account that opts in. Boxes need none.

- Without `global=U,B` the reservation of that scope is the number of its declarations. `local=U,B` works the same way, and one can stand without the other.
- A number in the directive must cover the declarations of each kind and the limits of the target. It is used as it stands.
- **It has to be stated** if the source writes or deletes by an operation such as `GPut` or `LDelete` in that scope, also in a function that nothing calls, for a [map in state](#maps-in-state) and for state in a [package](#what-a-package-may-contain). The compiler cannot count such entries.
- E_SCHEMA for a missing or a too small reservation. An entry more than reserved fails when it is written. The manifest marks uses with keys that are not declared or not known. The compiler cannot tell whether such a key is that of a declaration.

### Box maps

`BoxMap[K, V](prefix)` has a box for each key. Both are [wire types](#wire-types). The name of the box is the prefix and `Encode(k)`, without a separator, and its contents are `Encode(v)`. So an address adds 32 bytes to the name, and bytes and strings keep their two count bytes.

| Method | Behavior |
|---|---|
| `m.Must(k)` | Reads the box, fails if it is missing, and decodes it strictly |
| `m.Get(k)` | The value and true, or the zero value and false if it is missing |
| `m.GetOr(k, v)` | The value, or v, which is always evaluated |
| `m.Exists(k)` | Whether the box is there, without decoding it |
| `m.Set(k, v)` | Writes the encoding. A box that exists must have that size |
| `m[k] = v` | Writes the encoding and [replaces a box of another size](#a-value-of-another-length) |
| `m.Delete(k)` | Deletes the box and returns whether it was there |

- A name has 1 to 64 bytes. A key that cannot fit is E_SCHEMA. Two maps that could mean one box are [E_SCHEMA](#collisions).
- A box whose contents are malformed fails when it is decoded, also in `Get` and `GetOr`.
- For other layouts use the [operations on boxes](#explicit-storage-operations).

### Keyed state and single boxes

`GlobalMap` and `LocalMap` keep many values in state, and `Box` is a single box.

```go
//tealgo:app global=10,0 local=0,3
package votes

type Row struct {
	Owner  address
	Amount uint64
	Closed bool
}

var votes = GlobalMap[uint64, uint64]("v:") // one global slot per entry
var marks = LocalMap[uint64, bool]("m")     // one local slot per entry
var rows = Box[[300]Row]("rows")            // one box

//tealgo:method
func Vote(id uint64, amount uint64) {
	votes[id] = votes.GetOr(id, 0) + amount
	marks[txn.Sender][id] = true
	rows.Part()[id].Amount = amount
}
```

These three names can be declared by the source. The storage is then not available.

#### Maps in state

`GlobalMap[K, V](prefix)` and `LocalMap[K, V](prefix)` take any wire types. The key of an entry is the prefix followed by `Encode(k)`, exactly as for `BoxMap`. A bytes or string key therefore keeps its two count bytes. The prefix can be empty.

| V | Stored as |
|---|---|
| uint64 and types over it | Integer slot, as in `Global[uint64]` |
| bytes, address and types over them | Byte slot with the bytes themselves, as in `Global` |
| Any other wire type | Byte slot with `Encode(v)` |

The methods are those of `BoxMap`: `Must`, `Get`, `GetOr`, `Exists`, `Set` and `Delete`. For a local map the account comes first: `marks.Must(who, k)`. All but `GetOr` and `Exists` have [a form with an index](#storage-like-variables-and-maps), such as `marks[who][k]`. `Delete` has no result. A present value of another kind, width or encoding traps on reading, also in `Get` and `GetOr`. A local map traps for an account that has not opted in, also in `Exists`.

**The app directive must reserve the scope of a map**, with `global=U,B` or `local=U,B`. The compiler cannot know how many entries there will be. A missing reservation is E_SCHEMA at the map. Each map counts as one slot of its kind in the minimum that the reservation must reach. One entry too many traps at run time.

The ledger allows 64 bytes for a key, and 128 bytes for key and value together unless the value is an integer. If even the smallest entry of a map is too long, the declaration is E_SCHEMA. A key that is too long at run time traps on `Set`. On reading it is a missing entry, since nothing can be stored there.

#### Single boxes

`Box[T](name)` is one box with exactly that name and the contents `Encode(v)`. It has the methods of a `BoxMap` entry without the key: `config.Must()` and `config.Set(c)`, for which `config` and `config = c` [can stand](#storage-like-variables-and-maps). The name has 1 to 64 bytes.

#### A value of another length

A value with bytes, a string or an array that grows can have another length than the one in the box. **`=` stores it as in Go, and `Set` fails.** This holds for `BoxMap` and `Box`, for `op=` and for several targets.

```go
var names = BoxMap[uint64, string]("n")
var motto = Box[string]("motto")

//tealgo:method
func Rename(id uint64, name string) {
	names[id] = name // a box of any size, or none
	motto.Set(name)  // fails if the box has another size
}
```

- `=` deletes the box and stores it again, always for such a type. That is one `box_del` more, and as many bytes as the name takes. If the type has a fixed size, `=` and `Set` make the same program.
- **The minimum balance of the application follows the size**: 400 microalgos for each byte. A longer value needs that much more in the account, otherwise the call fails. A shorter one frees it, and it stays in the account. If callers pay for their boxes, compare `MinBalance(app.Address)` before and after, or use `Set`.
- Nothing of the old value stays, and no other call can see the box missing. A failure undoes both steps.
- A malformed box, or one that another form wrote with the wrong size, is replaced too.
- `BoxPut` is as strict as `Set`.

#### Large boxes and parts

The value type of `Box` and `BoxMap` can be a fixed array of up to 32,768 bytes. Each element must still fit an AVM value. Such a box is never read as a whole. It has only `Create`, `Part`, `Exists` and `Delete`. Other methods are E_TYPE.

`Create(k)`, or `Create()` for a single box, makes a box of `SizeOf[T]()` bytes that are all zero, which is the zero value of T. It returns false and changes nothing if the box exists with that size. It traps if the box has another size. T must have a fixed size.

`Part(k)`, or `Part()`, names the contents of a box without reading them. At least one field or index must follow. The result can be read or assigned:

```go
amount := rows.Part()[id].Amount
rows.Part()[id].Closed = true
rows.Part()[id].Amount += 5
rows.Part()[a].Amount, rows.Part()[b].Amount = 0, amount
```

- Only the bytes of that part are read or written, with one `box_extract` or `box_replace`. A bool needs both, because it shares its byte.
- The part must lie at a fixed offset and have a fixed size. A string or a dynamic array on the way, or as the part itself, is E_TYPE. Read the whole value for these.
- The size and contents of the rest of the box are not checked. The part itself is checked like any value. A missing box or one that is too short for the part traps.
- An index is checked against the length of the array and traps outside it.
- `op=`, `++` and `--` stand for the assignment with the operator written out. `rows.Part(k).Amount += x` is `rows.Part(k).Amount = rows.Part(k).Amount + x`, and the program is the same. The application, the key and the indices are evaluated once, from left to right. Each one other than the name of a variable or constant or a literal goes to a variable first. Then the part is read, then `x` is evaluated, then the part is written.
- With several targets all operands come first, then all values, then the writes from left to right, as for other [storage](#storage-like-variables-and-maps).
- A part of any unsigned integer calculates: `rows.Part(k).Rate++` is right for a uint16 and fails above 65,535.

#### Order of the steps

The account comes first, then the key, then the indices with their bounds, then the value or fallback. Only then is the name built and state accessed. A map entry whose key is an unchanged variable, a constant or a field such as `txn.Sender` has its name built once for all operations that follow on the same path. This changes cost only.

#### Collisions

**Two declarations of one scope never mean the same entry.** The build refuses with E_SCHEMA two equal keys or prefixes, a single key that an entry of a map could have, and two maps whose entries could have the same name. Otherwise whoever can write one map could write into the other. Global, local and box names never collide with each other.

What counts is the length of the names, up to the limit of 64 bytes, and the bytes that are known:

| Key type of a map | Behind the prefix comes |
|---|---|
| A fixed size | Any bytes of exactly that size |
| bytes, string and types over them | The count in two bytes, and that many bytes |
| Any other variable length | Any bytes, at least as many as in the shortest encoding, also if no key encodes to them |

| Next to `BoxMap[uint16, address]("a")` | Result |
|---|---|
| `BoxMap[uint8, address]("ab")` | E_SCHEMA. `"a"` with the key 0x6278 and `"ab"` with 0x78 are the same three bytes |
| `BoxMap[uint8, address]("a")` | E_SCHEMA, the same prefix |
| `BoxMap[address, address]("ab")`, `BoxMap[bytes, address]("ab")` | Builds. No name of theirs has three bytes |
| `BoxMap[uint8, address]("b")` | Builds |

Prefixes such as `"o:"` and `"d:"`, of which none begins with another one, never collide. An empty prefix begins every other one. Next to `BoxMap[[]uint64, uint64]("p")` a `Box[uint64]("pabc")` is refused, and `"pa"` is not. No manifest has the key `overlappingPrefixes` any more, in which the preview listed such pairs. The compiler does not know the names that [explicit operations](#explicit-storage-operations) such as `BoxPut` write.

#### Stored bytes next to PuyaPy

A map or box has the same names and contents in PuyaPy 5.8.1, with these exceptions:

| PuyaPy | Stored there | Same bytes in TealGo |
|---|---|---|
| Key `Bytes` or `String` | Without a count | No map. Use `GPut`, `LPut` or `BoxPut` with `"n:" + name`. Or use `arc4.String` in PuyaPy |
| Value `bool` | 0 or 1 as an integer slot in state and as eight bytes in a box | uint64. Use `arc4.Bool` in PuyaPy for the bool here |
| Value `Bytes` or `String` in a box | Without a count | `BoxPut` and `BoxGet` |

PuyaPy behaves differently in three ways. It returns stored values without checking their width or encoding. It has no strict form such as `Set`: assigning to a box always replaces one of another size. `Box.length`, `resize`, `splice` and access to arbitrary bytes are methods there. Here they are the operations `BoxLen`, `BoxResize`, `BoxSplice`, `BoxExtract` and `BoxReplace` with the name of the box.

#### Storage in the interface

`contract.arc56.json` lists maps of all scopes under `state.maps` and single boxes under `state.keys.box`. The value type of a map in state is `AVMUint64`, `AVMBytes`, `address` or the ABI type of its encoding. The manifest gives a map its `keyType`. A single box has none.

### Explicit storage operations

These operations take keys and names as exact bytes. They add no prefix, no hash and no encoding, and they count no slots. T is uint64, bytes, address or a type over one.

| Operation | Meaning |
|---|---|
| `GLookup[T](key)` | The value and whether it is there. A missing entry gives zero, empty bytes or the zero address, and false |
| `GMust[T](key)`, `GGetOr[T](key, v)` | A missing entry fails, or gives v, which is always evaluated |
| `GPut(key, value)`, `GDelete(key)` | Writes the value, or deletes. To delete a missing entry is allowed |
| `GExists(key)` | Whether it is there, of any kind |
| `LLookup`, `LMust`, `LGetOr`, `LPut`, `LDelete`, `LExists` | The same with the account in front. It must be available and opted in, otherwise they fail. That is never a missing entry |
| `OtherGlobal[T](app, key)`, `OtherLocal[T](app, account, key)` | Reads an entry of an application that the call can reach, like `GLookup`. IDs are uint64 |
| `GRaw(key)`, `LRaw(account, key)`, `OtherGlobalRaw(app, key)`, `OtherLocalRaw(app, account, key)` | A `cell` and whether it is there, without a check. A missing one is the integer zero |
| `BoxGet(name)`, `BoxLen(name)` | The bytes or the length, and whether the box is there. `BoxGet` fails above 4,096 bytes |
| `BoxCreate(name, n)`, `BoxDelete(name)` | True if the box was created or deleted. `BoxCreate` gives false for a box of that size and fails for one of another size |
| `BoxPut(name, data)` | Creates the box or overwrites it. One that exists must have the length of data |
| `BoxResize(name, n)` | The box must exist. It is cut or gets zeros at its end |
| `BoxExtract(name, start, n)`, `BoxReplace(name, start, data)` | Reads or overwrites a part. The box must exist and the range must lie in it. What is read must fit a value |
| `BoxSplice(name, start, n, data)` | Replaces n bytes by data and moves what follows, at the same size of the box |

- Every typed read checks the kind of the value and the 32 bytes of an address. A comparison with other bytes is no such check. For a value that may have another width read bytes or a `cell`: 31 bytes in a cell are unequal to an address and fail nothing.
- All writes happen in the order of the source. A missing reference, permission or balance is a failure and never a missing entry.
- State has keys of up to 64 bytes. A box name has 1 to 64 bytes. All box operations here mean the boxes of this application. For others see the [next section](#boxes-of-other-applications).

### Boxes of other applications

`Other(app)` in front of a method of `Box` or `BoxMap` selects the box of another application. Nothing else about the method changes. Two applications that share a layout declare the same storage.

```go
type Row struct {
	Owner  address
	Amount uint64
	Open   bool
}

var rows = BoxMap[uint64, Row]("r")

//tealgo:method
func Credit(vault uint64, id uint64, amount uint64) {
	Assert(vault == 1234, "vault")
	rows.Other(vault).Part(id).Amount += amount
}

//tealgo:readonly
func Open(vault uint64, id uint64) bool { return rows.Other(vault)[id].Open }
```

- `app` is the uint64 ID of the application and is evaluated first. It must be the number itself. Zero does not mean the current application, and a place in the reference list does not work, unlike in `OtherGlobal`. For an `application` input use `ApplicationID(input)`.
- All methods work: `Must`, `Get`, `GetOr`, `Exists`, `Set`, `Create`, `Delete` and `Part`. The checks of stored values are the same. Global and local state have no `Other`. Use `OtherGlobal` and `OtherLocal`.
- Every use of another application's box has `Other` in the source, also each write.
- Without permission the operation traps. `Get`, `GetOr` and `Exists` do not turn that into a missing entry.
- The declaration describes this application's storage if at least one use has no `Other`, or if nothing uses it. Otherwise it stays out of `contract.arc56.json`, and its name can be the same as that of another declaration. The manifest marks it with `"other": true`. If one of these uses names an application by anything but a constant, that can be this application, so the [manifest](BUILD.md#interface) also lists `box` under `arc56.partial`.

Nine operations take a name of raw bytes. They are `OtherBoxGet`, `OtherBoxLen`, `OtherBoxExtract`, `OtherBoxCreate`, `OtherBoxDelete`, `OtherBoxPut`, `OtherBoxResize`, `OtherBoxReplace` and `OtherBoxSplice`. Each is the operation without `Other` with the application's ID as its first argument.

#### Access settings

An application decides who else may use its boxes. Both settings are off in a new application.

```go
//tealgo:method create NoOp
func Create() { AppParamSet(AppForeignBoxReads, true) }

//tealgo:method
func Share(on bool) {
	Assert(txn.Sender == app.Creator, "creator")
	AppParamSet(AppFamilyBoxAccess, on)
}
```

`AppParamSet(F, on)` changes a setting of the current application. There is no form for another application. F is one of these names, and `on` is a bool:

| Setting | Meaning when true |
|---|---|
| `AppForeignBoxReads` | Every application can read all boxes |
| `AppFamilyBoxAccess` | Every application of the same creator, now or in the future, can read, write, create and delete all boxes |

`AppParam(app, F)` reads both settings of any available application. A readonly method cannot change them (E_READONLY), and a signature program cannot either (E_TARGET). A clear program can. The ledger allows that, and the change stays only if the program approves.

**`AppFamilyBoxAccess` trusts code that does not exist yet.** Whoever controls the creator account can create an application that empties every box. The creator is the account that sent the creation. Applications that one application creates are therefore a family of their own, without the application that created them.

#### Rules of the ledger

These rules are the same for AVM 13 under consensus v43 and AVM 14 under the future protocol.

| Question | Answer |
|---|---|
| Who may read | The application itself, everybody with `AppForeignBoxReads`, and applications of the same creator with `AppFamilyBoxAccess` |
| Who may write, create, resize and delete | The application itself, and applications of the same creator with `AppFamilyBoxAccess` |
| When the settings count | At each access, so a change works at once, also within the group |
| Reference | The transaction group must name the box together with its application. A name without that application traps. The operation does not need the application in another list |
| Quota | Existing referenced boxes count against the read quota of the group, and changed ones against its write quota, 2,048 bytes for each reference. It makes no difference whose boxes they are |
| Minimum balance | The owner's account pays for a box and gets it back. The caller never does. If the owner lacks the Algo, no instruction fails, but the ledger refuses the group |
| Missing box | `Get`, `Exists`, `Delete` and their raw forms report it. Part, extract, replace, splice and resize trap |
| Wrong size | `Set`, `Create` and their raw forms trap, as for own boxes |
| No permission, no reference, a name of 0 or more than 64 bytes | Trap in every operation |
| Deleted application | Trap in every operation. Its boxes stay on the ledger, and nobody can use them |
| Own ID | Allowed without any setting |
| Clear program | Every box operation fails there. The compiler refuses them with E_CLEAR |
| Readonly method | Reads are allowed. Writes are E_READONLY |
| Nested calls | While a family member that used a family-shared box waits for a call to an application of another creator, no member called from there can write such a box. It traps. Reading is allowed, and so are writes when only family members call each other |

A box is family-shared if its owner has `AppFamilyBoxAccess` and the same creator as the running application, which can be the owner. The last rule knows only accesses that were made while the setting was on. An application that turns it on after its access, or off before its write, is not protected.

#### Access in the manifest

The manifest has a key `access` if one of the programs uses boxes of other applications or changes a setting. It lists the instructions, which are easy to find in the listing.

```json
"access": {"reads": ["app_box_extract"], "writes": ["app_box_replace"], "settings": ["AppFamilyBoxAccess"]}
```

The [resources](BUILD.md#resources) of each route tell what a single method does. `otherBoxes` counts its references and written bytes separately from `boxes` and names the applications, and `settings` lists the settings it can change. Both kinds of boxes share the quotas, so add the two bounds.

## Accounts and fields

### Fields

The fields of the transaction, the block and the application are values. They are read without parentheses. `txn`, `global` and `app` are no values themselves, so `(txn).Fee` is E_TYPE.

| Form | Fields |
|---|---|
| `txn.F` | The transaction that runs the program: `txn.Sender`, `txn.Fee`, `txn.NumAppArgs`. A list has an index, as in `txn.ApplicationArgs[0]` |
| `global.F` | The network and the group: `global.Round`, `global.LatestTimestamp`, `global.MinTxnFee`, `global.GroupSize`, `global.OpcodeBudget` |
| `app.F` | This application: `app.Address`, `app.ID`, `app.Creator`, and `app.CallerID` and `app.CallerAddress` for the one that called it |
| `Group(i).F`, `payment.F` | Another transaction of the group, by its index or as an argument |

- The names are those of the AVM. `global` has no `ZeroAddress`, which is `Zero()`, and none of the five fields of `app`.
- `app.ID` is the ID of this application, also while it is created, when `txn.ApplicationID` is zero.
- An effect such as `LastLog` exists only after a transaction has run. `Group(i).LastLog` reads it from an earlier one, and `txn.LastLog` is E_TYPE.
- Each field has this one form. Parentheses after it, `Global(F)` and `Field(payment, F)` are E_NAME, with the form to write in the message.
- What does something, takes an argument or can fail to find a value stays a function: `Balance(app.Address)`, `AssetParam(id, AssetTotal)`, `Block(round, BlkSeed)`, `itxn.DefaultFee()`.

### Other transactions of the group

- `Group(i)` names a transaction by its place in the group, from 0, and does not check it. A place outside the group fails when a field is read. So `_ = Group(99)` does nothing. `h := Group(i)` keeps it in a variable, which cannot change. `Group(i).F` and `Group(i).Accounts[j]` evaluate i, then j, once.
- The fields are those that GA can read with `gtxn` and `gtxna` in version 14, by their exact names. `StackAddress` of GA is address here, `StackBoolean` bool, integers are uint64 and other fields bytes. Fields that are written in inner transactions have the same types. A list needs an index and another field has none: E_TYPE. A field of another type of transaction gives its default value.
- To read an effect of a later transaction, or of the running one, fails.
- **The name of a transaction proves nothing.** The contract must check type, place, sender, receiver, amount, close-out and rekey as its rules need.

### Ledger reads

| Call | Result |
|---|---|
| `Balance(account)`, `MinBalance(account)` | microAlgos as a uint64 |
| `OptedIn(account, app)` | bool |
| `Holding(account, asset, F)` | The field of the holding, `AssetBalance` or `AssetFrozen`, and whether the account has one |
| `AssetParam(asset, F)`, `AppParam(app, F)` | The field and whether the asset or application exists |
| `AccountParam(account, F)` | The field and whether the account has a balance |

- Accounts are addresses, assets and applications are uint64 IDs: `Holding(app.Address, usdc, AssetBalance)`, `AssetParam(coin, AssetTotal)`, `AppParam(vault, AppAddress)`. F is a name of the pinned table, and its type follows the rules for [fields](#other-transactions-of-the-group).
- If nothing is found, `Holding`, `AssetParam` and `AppParam` give the zero value of the type. `AccountParam` gives the field as the ledger has it, because the second result tells only whether the balance is above zero.
- `HoldingRaw`, `AssetParamRaw`, `AppParamRaw` and `AccountParamRaw` give a `cell` instead, exactly as the AVM leaves it.
- An account, asset or application that the call cannot reach fails the call.
- **A small number can mean a place in a list.** The AVM takes the ID of an asset or application first as a reference that is available, then as an index into the lists of the call, and application zero as the current one. The node never finds an asset or application with an ID up to 255, and no list is that long. So a number above 255 is always the ID itself: if one comes from a client, write `Assert(id > 255)`. The hint [`small-id`](VET.md#a-place-in-the-group-or-in-a-list) finds the cases where it matters. In an inner transaction an ID is never a place.
- A read gives the state at that moment. Nothing is kept over a change: after an inner transaction `Balance` is read again.

### Scratch slots

`ScratchPut(slot, v)`, `ScratchGet[T](slot)` and `GroupScratch[T](i, slot)` use numbered slots that other transactions of the group can read. The slot is a constant from 0 to 255, T is uint64 or bytes. `ScratchRaw(slot)` and `GroupScratchRaw(i, slot)` give a `cell`.

- A slot that was never written holds the integer zero. A read of the other kind fails, and a slot can change its kind.
- `GroupScratch` reads a slot of an earlier application call of the group.
- The variables of the compiler never use a slot that the source names. No other slot has a promised content. The compiler cannot know which slots another program expects.

## Calls and inner transactions

### Inner transactions

```go
func payAndTransfer(who address, amount uint64, id uint64) {
    itxn.Submit(
        itxn.Payment{Receiver: who, Amount: amount, Fee: 0},
        itxn.AssetTransfer{Asset: id, Receiver: who, Amount: 1, Fee: 0},
    )
}
```

`itxn.Submit` sends 1 to 16 transactions as one group: all of them happen or the call fails. Its arguments are literals that stand there directly, with field names. A literal is no value: it cannot be kept in a variable or returned.

| Literal | Required besides `Fee` | Optional besides `Sender`, `Note` and `RekeyTo` |
|---|---|---|
| `itxn.Payment` | `Receiver`, `Amount` | `CloseRemainderTo` |
| `itxn.AssetTransfer` | `Asset`, `Receiver`, `Amount` | `AssetSender`, `AssetCloseTo` |

- **Every literal needs `Fee`**: an amount, also 0, or `itxn.DefaultFee()`, which leaves the fee that the AVM calculates. With 0 the group must have paid. `itxn.DefaultFee()` has no other place.
- A required field that is missing and one that stands twice are E_INNER, an unknown one E_TYPE. An optional one that is left out keeps what GA gives it: the sender is the application.
- The values are evaluated in the written order, each right before its field is set. The program is that of the [explicit form](#explicit-inner-transactions).
- `Asset`, `Receiver` and `Amount` of an `itxn.AssetTransfer` are the fields `XferAsset`, `AssetReceiver` and `AssetAmount`.
- Inner transactions are E_CLEAR in a clear program and E_READONLY in a readonly method, also through functions.

### Transaction literals

[`itxn.Submit`](#inner-transactions) takes three more literals. They follow the same rules: every literal needs a `Fee`, a field stands once, and the values are evaluated in the written order. The program has the same bytes as with `InnerBegin`, `InnerSet` and `InnerAppend` in that order, apart from the check of an ID.

```go
itxn.Submit(itxn.ApplicationCall{ApplicationID: registry, ApplicationArgs: []bytes{Selector("add(uint64)void"), Itob(n)}, Fee: 0})
itxn.Submit(itxn.KeyRegistration{VotePK: vote[:], SelectionPK: selection[:], StateProofPK: proof[:],
    VoteFirst: first, VoteLast: last, VoteKeyDilution: dilution, Fee: 0})
itxn.Submit(itxn.KeyRegistration{Fee: 0})                                            // offline
itxn.Submit(itxn.AssetConfig{Total: 1_000_000, Decimals: 6, Name: "Gold", UnitName: "GLD", Manager: app.Address, Fee: 0})
itxn.Submit(itxn.AssetConfig{Asset: id, Manager: next, Reserve: Zero(), Freeze: Zero(), Clawback: Zero(), Fee: 0})
itxn.Submit(itxn.AssetConfig{Asset: id, Fee: 0})                                     // destroys the asset
```

| Literal | Fields besides `Fee`, `Sender`, `Note` and `RekeyTo` |
|---|---|
| `itxn.ApplicationCall` | Those of a [typed call](#fields-of-the-call), and `ApplicationArgs` as a literal `[]bytes{a, b}`. It needs an `ApplicationID` or a program |
| `itxn.KeyRegistration` | `VotePK`, `SelectionPK`, `StateProofPK`, `VoteFirst`, `VoteLast`, `VoteKeyDilution`: all six or none. `Nonparticipation` |
| `itxn.AssetConfig` | `Asset`, `Total`, `Decimals`, `DefaultFrozen`, `UnitName`, `Name`, `URL`, `MetadataHash`, `Manager`, `Reserve`, `Freeze`, `Clawback`. These are the fields `ConfigAsset`, `ConfigAssetTotal` and so on |

- **Arguments** are the raw bytes that the other application gets, with the selector first. Nothing checks them against a signature. A [typed call](#typed-calls) does, and it sets the arguments itself, so its literal has no `ApplicationArgs`. More than 16 arguments trap.
- **Creation of an asset** has no `Asset` and needs a `Total`. All other fields are optional.
- **Another configuration** names the `Asset` and all four addresses. The ledger removes an address that is left out, and nobody can ever set it again. Write `Zero()` to remove one. The other fields never change after the creation, so they cannot stand next to `Asset`.
- **Destruction** names the `Asset` alone. The ledger reads a configuration whose four addresses are all zero in the same way.
- **A literal that names an ID never creates anything.** An `Asset` that is zero, and an `ApplicationID` that is zero next to a program, fail the call with the message `Asset is zero, which would create an asset` or `ApplicationID is zero, which would create an application`. The ledger takes a zero if the call lists the asset or application 0, which any caller can do, and would lock 0.1 Algo of this application for the new one. The check comes right after the value, costs 2 units and 2 or 3 bytes, and is left out where the program has asserted `id != 0` before. A constant zero is E_INNER. Without programs the ledger itself refuses the application 0, so that literal has no check. `InnerSet(ConfigAsset, id)` and `InnerSet(ApplicationID, id)` have none either.
- A field name that the literal does not have is E_TYPE. A missing or repeated field is E_INNER.
- An asset freeze has no literal.

### Typed calls

An interface declares methods of another application. They have a capital letter, and the [rule for names](#method-names) gives the one that is called. `//tealgo:method name=buy_it` on the line before gives another. A literal of that interface describes one call, and the method after it takes the arguments.

```go
type Vault interface {
    Deposit(memo string, payment pay, amount uint64) uint64
    Price() (uint64, bool)
    Close(who account)
}

//tealgo:method
func Buy(vault uint64, holder address, amount uint64) uint64 {
    price, open := Vault{ApplicationID: vault, Fee: 0}.Price()
    Assert(open && price < 100, "price")
    return Vault{ApplicationID: vault, Fee: 0}.Deposit("buy",
        itxn.Payment{Receiver: holder, Amount: amount, Fee: 0}, amount)
}
```

- The declaration follows the rules of a [method](#arguments-of-a-method): the same types, names and packing of more than 15 arguments. Parameter names are optional. `Raw` is refused. The interface is only a name for calls, never the type of a value.
- The statement builds one inner group, submits it and reads the result. It is a group of [explicit inner transactions](#explicit-inner-transactions) written shorter, so their rules hold. It is E_INNER inside another open group, E_CLEAR in a clear program, E_READONLY in a readonly method and E_TARGET in a signature program. `InnerField` reads the group afterwards.
- In the header of an `if`, `switch` or `for`, put the call in parentheses. This is a rule of Go's grammar.

#### Declarations from an ARC-56 file

`tealgo interface` writes the interface for an application from its ARC-56 or ARC-4 file, with a record for each struct.

```sh
mkdir shop
tealgo interface shop.arc56.json > shop/shop.go
tealgo interface -name Kiosk -m quote -m 'buy(pay,uint64)uint64' shop.arc56.json > kiosk/kiosk.go
```

The result is a [shared package](#shared-packages), called as `shop.Shop{ApplicationID: id, Fee: 0}.Quote(item)`. Its declarations also work when pasted into a contract.

- Every method was compiled on its own and has the selector of its signature. A comment at the end lists the methods that are left out and why, for example because of a signed integer or a name that Go cannot declare. With `-m` such a method is an error.
- A second method of the same name goes to another interface, such as `Shop2`.
- Methods get a capital letter, and `//tealgo:method name=` where the rule does not lead back to the name in the file.
- A name that TealGo cannot use gets a number or an ending. Names of arguments and fields do not matter for a call. If a struct does not encode like the type of its argument, the type counts.
- Descriptions become comments. They come from the author of the file, like everything else in it, so read them as claims. **The compiler cannot confirm that an application follows its file.**

For many files at once, name a directory, for example a clone of ARC56Registry, a public collection of the files on GitHub:

```sh
tealgo interface -o interfaces ARC56Registry/clients
rg arc200_transfer interfaces/interfaces.tsv
```

This writes a package for every distinct interface in the `*.arc56.json` files below that directory. `interfaces.tsv` lists the directory of each package with the contract, the ARCs whose methods it has, the signatures and all files that declare the same. `skipped.tsv` gives the reason for each file without a package. Copy the directories that you need into your module, and import two packages of the same name under names of your own, such as `import kiosk "…"`.

- The collection of 27 December 2026 gives 3,197 interfaces with 20,337 methods in about half a minute. It leaves out 400 methods, and 215 of 4,302 distinct files have no method that can be declared.
- Anybody can put a file on GitHub, and a file names no application. Check the methods against the application that you call, and use a constant for its ID.
- The files belong to their authors, and the collection has no licence. Look at the terms of the repository before you publish what you copied.

#### Fields of the call

| Field | Meaning |
|---|---|
| `Fee` | Required, as in every literal: an amount or `itxn.DefaultFee()`. With `Fee: 0` the group must have paid |
| `ApplicationID` | The application. Leave it out only when creating one |
| `Program` | An [embedded program](#programs-of-other-contracts) in place of the next two rows |
| `OnCompletion` | Number of the action, `0` for NoOp unless given |
| `ApprovalProgram`, `ClearStateProgram` or both as `ApprovalProgramPages`, `ClearStateProgramPages` | Programs for creation and update |
| `GlobalNumUint`, `GlobalNumByteSlice`, `LocalNumUint`, `LocalNumByteSlice`, `ExtraProgramPages` | Creation |
| `RejectVersion` | Fail if the application has this version or a later one |
| `Accounts`, `Assets`, `Applications`, and the two `Pages` fields | Extra entries as a slice literal, such as `[]address{a, b}` |
| `Sender`, `Note`, `RekeyTo` | As in `itxn.Payment` |

#### Arguments of the call

| Parameter | Argument |
|---|---|
| Wire type | A value of exactly that type. It is encoded like the arguments of a method |
| `account`, `asset`, `application` | An address, an asset ID or an application ID. It is added to the call's array after the entries of the literal, and its index is sent. Equal entries are not merged |
| `pay`, `axfer`, `appl`, `keyreg`, `acfg`, `txn` | A [literal](#transaction-literals) of that type with its own fee, for `txn` any of them. It becomes a member of the group before the call, in the order of the signature |
| `afrz` | No literal exists. The declaration is allowed and the call is E_ABI. Build such a group with `InnerBegin` |

Each operand is evaluated right before the step that uses it: transactions first, then the fields as written, then the other arguments.

#### Results of the call

The result is the last log of the called application. The first four bytes must be `151f7c75`, and the rest must be the canonical encoding of the declared type. Several results arrive as one tuple. Without results no log is read or needed.

| Failure | Place in the source map |
|---|---|
| Call rejected, trapped, or not covered by the fee | The whole call |
| No log, a log under four bytes or another prefix | The method name, with the message `NAME returned no result` |
| Encoding of another width or not canonical | The method name. Code that several places share, such as the check of a record, may show the first of them |

The declaration is a claim about the other application. The compiler cannot confirm it. The program must decide which application to trust.

### Programs of other contracts

`Program` builds another contract or signature program and puts the result into this one. A factory can so create and update applications without program bytes from outside.

```go
//tealgo:app
package factory

import "tealgo/tx"

const fee uint64 = 25

var counter = Program("contracts/counter.go", Template("FEE", fee), Template("NAME", "first"))
var better = Program("contracts/better.go")
var escrow = Program("contracts/escrow.go")

type Counter interface {
	Create(owner address) uint64
	Add(n uint64) uint64
	Update()
	Remove()
}

//tealgo:method
func Open(owner address) uint64 {
	first := Counter{Program: counter, Fee: 0}.Create(owner)
	id := InnerField(0, CreatedApplicationID)
	Assert(first == 0 && id != 0, "created")
	return id
}

//tealgo:method
func Improve(id uint64) {
	Counter{ApplicationID: id, OnCompletion: tx.ActionUpdateApplication, Program: better, Fee: 0}.Update()
}

//tealgo:method
func Collect(payment pay) {
	Assert(payment.Sender == escrow.Address(), "not from the escrow")
}
```

An [example factory](../m1/testdata/factory.go) uses all forms.

#### Declaration

`var name = Program(path, Template("NAME", value), ...)` stands among the package declarations of a contract, a signature program or a shared package.

- **Path.** A string literal with the path of the `.go` file below the [root of the module](#where-packages-are), as error messages show it. The rules for imports apply: the nearest `go.mod` marks the root, nothing outside it can be read, a linked file is refused, and there is no network. A file at the root is allowed. A directory can hold any number of contracts.
- **Values.** The declaration gives every [template](#template-variables) of the file a value, a literal or a constant of the package. The value must be one that `-D` takes for the type of the template. A string or a constant of type bytes is never a number, even if it holds digits. An address is `Address("…")` or a constant of this type. Values of `-D` never reach the other program. To pass one on, name it: `Template("FEE", fee)` with `const fee = Template[uint64]("FEE")`.
- **One declaration is one build.** The same file with other values is another program. Declare it twice.
- **Options.** The program gets the AVM version, the optimizer level and the [method lookup](BUILD.md#method-lookup) of this build. Its bytes are exactly those of `tealgo build` for its file with the same `-avm`, `-O`, `-lookup` and values. From about 17 methods on the default lookup makes it longer, by 17 to 56 bytes in our tests, and the outer program grows with it. `-lookup match` keeps the shorter bytes, for both.
- Its file is checked and built even if nothing uses the name. Only uses add bytes.
- A program can embed others. A file that needs itself, also through packages, is E_CYCLE.
- `Program` is not reserved. A declaration of the source with this name keeps it.

#### Creating and updating

`Program` is a field of the literals of a [typed call](#typed-calls) and of `itxn.ApplicationCall`. Its value is the name of a declared contract.

| Literal | What the field sets |
|---|---|
| Without `ApplicationID`: creation | `ApprovalProgramPages`, `ClearStateProgramPages`, `ExtraProgramPages`, `GlobalNumUint`, `GlobalNumByteSlice`, `LocalNumUint` and `LocalNumByteSlice`, all from the build of the contract. The numbers are those that its app directive reserves |
| With `ApplicationID`: update | The two programs only. `OnCompletion: tx.ActionUpdateApplication`, which is 4, is required, as a literal or a constant |

- None of the fields that `Program` sets can stand next to it. A contract that will grow reserves the room in its own app directive.
- An update keeps the pages and the schema of the application. If the new program needs more, the ledger refuses it or its writes. To change them, state `ExtraProgramPages`, `GlobalNumUint` and `GlobalNumByteSlice` in the literal. Unless all are zero, the ledger then replaces all three, a missing one by zero, and moves their minimum balance to the sender of the update. It refuses sizes that are too small for the program or the state. Local schema never changes.
- The new application raises the minimum balance of this contract's account. `Program` never sends Algo.
- The compiler checks a creation: the contract must have the method with exactly this signature, and it must accept creation with this action, which has to be a literal or a constant. Otherwise it is E_ABI. A contract with a [router](#manual-dispatch) is not checked.
- **An update runs the old program.** Its method decides about the update, so the compiler cannot check the call. The new program runs from the next call on.
- An `ApplicationID` that is zero when the program runs [fails the call](#transaction-literals). It never creates an application, neither with `Program` nor with the fields for programs as bytes.
- `ApprovalProgram`, `ClearStateProgram` and their `Pages` next to an `ApplicationID` are an update too. Another constant action, or none, is E_INNER, because the ledger takes programs for such an application only with an update.
- The ID of the new application is `InnerField(i, CreatedApplicationID)`, where `i` is the place of the call in its group. It is 0 unless transaction arguments stand before the call.

[`itxn.ApplicationCall{...}`](#transaction-literals) is a call without an interface. Without `ApplicationArgs` it is a bare call. It takes the fields of a typed call and stands in `itxn.Submit` with other literals, or as the `appl` or `txn` argument of a typed call. With `Program` for a creation, the first argument must be a constant, such as `Selector(...)`, and the contract must have the method. The compiler does not check the other arguments.

```go
itxn.Submit(itxn.ApplicationCall{Program: better, Fee: 0})                           // bare creation
itxn.Submit(itxn.ApplicationCall{ApplicationID: id, OnCompletion: 5, Fee: 0})        // bare deletion, 5 is tx.ActionDeleteApplication
```

#### Programs as values

| Call | Result |
|---|---|
| `name.Approval()`, `name.Clear()` | bytes: a program of a contract, for a comparison, a hash or a box. More than 4,096 bytes are E_TYPE, because no AVM value holds them. The field `Program` splits such programs itself |
| `name.Address()` | address: the contract account of a signature program |

A signature program has no other use here. Its transactions are signed outside. To trust it, compare a sender with its address.

#### Size

The bytes of a program count in full towards the program that holds them. With the optimizer several uses of one declaration share them, with `-O 0` each use has a copy. Two versions of a contract share nothing. If the program gets too large, E_SIZE tells how many bytes each embedded file takes, after the usual text: `...; 4166 of them are contracts/digits.go`.

The ledger adds rules for large programs. A program over 4,096 bytes cannot be read back with `AppParam`, which fails. A pair over 8,192 bytes needs a higher fee, and creating it or calling it needs byte budget from box references of the group, like a large box. This holds for the factory itself too.

#### Embedded programs in the output

Errors in the other file name it by its path below the root, such as `contracts/counter.go:9:24: E_TYPE: …`. If its base name could be mistaken for that of this contract, `./` stands in front.

`manifest.json` gets `embeds`, one row for each embedded build, also for those inside others:

```json
"embeds": [{"name": "contracts/counter.go", "sha256": "…", "templates": [{"name": "FEE", "type": "uint64", "value": "25"}],
  "imports": [], "files": {"approval.bin": "…", "clear.bin": "…", "manifest.json": "…"}}]
```

`sha256` is that of the source file. `imports` lists the packages of that build, and their `start` counts through its own text. `files` has the digests of the files that `tealgo build` writes for it. Source maps show an embedded program as part of the literal that uses it, not its own source.

| Problem | Diagnosis |
|---|---|
| `Program` in a function, a path that is no string literal, a second argument other than `Template(NAME, value)` | E_SYNTAX |
| No `go.mod`, path outside the module, missing or linked file | E_INPUT at the path |
| A file that needs itself | E_CYCLE at the path that closes the circle |
| Missing template value | E_NAME at the declaration |
| Value that no template asks for, or given twice | E_NAME at the value |
| Value of another type or out of range | E_TYPE at the value |
| Another field that `Program` sets, or an update without `OnCompletion: 4` | E_INNER |
| Creation with a method or action that the contract does not have | E_ABI |

### Explicit inner transactions

These statements build a group whose size or fields are known only at run time. The compiler follows the state of the group on every path. An error of this section is E_INNER.

1. `InnerBegin(K)` starts a group and its first transaction. K is `pay`, `axfer`, `appl`, `acfg`, `afrz` or `keyreg`. `InnerNext(K)` starts the next one.
2. `InnerSet(F, v)` sets a field once. `InnerAppend(F, v)` adds an element to a list. F is a field that GA can write with `itxn_field`, apart from `Type`, `TypeEnum` and `Fee`. Fields are set in the order of the source. A program that is data for an inner application must be given as bytes, or by [`Program`](#programs-of-other-contracts).
3. Each transaction needs exactly one `InnerFee(amount)` or `InnerDefaultFee()`. It need not be the last field.
4. `InnerSubmit()` sends the group. A failure in it fails the call. `InnerField(i, F)` and `InnerElement(i, F, j)` then read transaction i of the last group, a constant from 0, also its logs and created IDs.

- **Results.** They can be read only where a group was sent on every path before. The next group replaces them. A function cannot read those of its caller, and after a call of a function that can send a group they are gone. A place that the group cannot have is an error where the compiler knows it.
- **Functions.** A function sends each group that it starts, on each path. While a group is open, nothing else can send one: no `itxn.Submit`, typed call or `EnsureBudget`, and no function that has one.
- **Where paths meet**, a group is in the same state on each: none, a transaction with the same type, fields and fee, or one that is complete. A transaction is complete once it has a fee. If the paths have different ones, all must be complete, and then only `InnerNext` or `InnerSubmit` can follow.
- **Loops.** A loop can add whole transactions with `InnerNext` to an open group, or elements with `InnerAppend` to an open transaction whose fields and fee stay the same. The state is the same before the loop, at each `continue` and `break`, and after it, also for no turn. A loop cannot send or start a group that was open before it. It can send a group of its own in each turn. Only turns that are certain count for `InnerField`.
- The limits of the group and the number of its arguments are checked when the program runs.

A [typed call](#typed-calls) is the short form for a method of another application. By hand it is `appl` with the ID, `ApplicationArgs` with `Selector(...)` first and each encoded argument, the fee and the submission. Then check that `LastLog` starts with `151f7c75` and decode the rest, as [`DecodeLog`](#sizes-selectors-and-literals) does. An amount that another application logs is no proof of what it paid. Compare balances where it matters.

### Opcode budget

`EnsureBudget(n, payer)` raises the remaining opcode budget to at least `n`. The compiler never adds such calls by itself.

```go
EnsureBudget(20_000, GroupCredit)
x := ModExp(base, exponent, modulus)
```

While less than `n` is left, the program submits an inner transaction that creates and deletes a trivial application. If enough is left, it does nothing.

| Payer | Fee of each inner transaction |
|---|---|
| `GroupCredit` | 0. Other transactions of the group must have paid for it. The contract needs no Algo |
| `AppAccount` | The minimum fee, always paid by the contract, even if the group left a surplus |

The payer has no default. If the fee is not covered, the statement traps.

- **Yield.** Each inner call adds 700 units and uses 18 of them, so it adds 682 with this compiler. The number of calls is about `(n - left) / 682`, rounded up. A statement that does nothing costs about 12 units.
- **Limit.** A group can have 256 inner transactions for all of its members together. One outer call can therefore reach at most about 175,000 units. Beyond that the statement traps with the node's message `too many inner transactions`. An application at the deepest level of nested calls cannot make inner calls at all.
- **Promise.** Right after the statement, `global.OpcodeBudget >= n`. The routine keeps 10 units in reserve for its way back. An amount within 10 of the uint64 maximum traps. The group shares one budget, so `n` covers everything that still runs, including later members.
- The statement is an inner call for all rules of [inner transactions](#explicit-inner-transactions). It is E_INNER while a group is open, E_CLEAR in a clear program, E_READONLY in a readonly method and E_TARGET in a signature program. It replaces the last inner group, so read `InnerField` before it.
- All uses share one routine. The source map gives a failure inside it the place of the first use.
- The created application IDs are consumed.
- A function of the contract with the name `EnsureBudget` takes precedence. A declaration named `GroupCredit` or `AppAccount` also hides the payer, which is then E_TYPE. `avm.EnsureBudget`, `avm.GroupCredit` and `avm.AppAccount` always mean the built-in ones.

PuyaPy's `ensure_budget` works the same way with the same reserve. Its third payer, `Any`, is left out because it does not say who pays. PuyaPy defaults to the group's credit.

## Events and errors

### Assertions and logs

- `Assert(ok)` fails the call if ok is false. `Assert(ok, "reason")` says why. The reason is a UTF-8 text in quotes, a constant of one, or a [declared error](#named-errors). It stands in the source map only and adds no byte to the program.
- `Trap()` and [`panic("reason")`](#built-in-functions-of-go) fail the call.
- `Reject()` ends the program with false, also from a function. The call is refused too, and a node reports it in another way than a failure.
- `Log(data)` writes bytes to the log as they are.

None of them has a result, and none becomes another by itself.

### Named errors

A failure can have a name. It is declared once and used wherever that failure can happen.

```go
var ErrPaused = errors.New("paused")

var (
    ErrAmount = errors.New("amount is zero")
    ErrLate   = errors.New(tooLate)
)

const tooLate = "too late"

//tealgo:method
func Accept(paused bool, amount uint64, until uint64) uint64 {
    Assert(!paused, ErrPaused)
    Assert(amount > 0, ErrAmount)
    if global.LatestTimestamp > until {
        panic(ErrLate)
    }
    return amount
}
```

- `Assert(ok, ErrPaused)` and `panic(ErrPaused)` make the program and the source map of `Assert(ok, "paused")` and `panic("paused")`. The text is in the source map only and adds no bytes.
- The text is a string literal or a string constant. Two errors can have the same text. An error that nothing uses is allowed.
- `errors` is built in like `txn`. It has only `New` and [`Logged`](#errors-that-log-their-code), only for declarations outside of functions, and `import "errors"` is E_INPUT. A declaration or an imported package of the source with the name `errors` takes precedence.
- Errors can stand in a `var ( ... )` group. A shared package exports an error with a capital letter.
- **An error is no value, unlike in Go.** It cannot be a parameter, result, variable or part of storage, and it cannot be compared: E_TYPE. A failure undoes the whole transaction group, so there is nobody to return an error to. Return a bool if the caller should go on.
- `manifest.json` lists all declared errors under `errors`, sorted by name, each with `name` and `message`. Those of a package also have `package`, its import path. The key is absent if there are none.

### Errors that log their code

`errors.Logged` declares an error that writes a short code to the log before the call fails, as [ARC-65](https://github.com/algorandfoundation/ARCs/blob/acc94fe141f9bae13d615e4577040419463f9114/ARCs/arc-0065.md) describes. A wallet can then show the reason without any file of the contract.

```go
var (
    ErrPaused = errors.Logged("Paused", "the app is paused")        // logs ERR:Paused
    ErrLimit  = errors.Logged("Limit:at most 100", "over the limit") // logs ERR:Limit:at most 100
    ErrAmount = errors.New("amount is zero")                         // logs nothing
)

//tealgo:method
func Accept(paused bool, amount uint64) uint64 {
    Assert(!paused, ErrPaused)
    Assert(amount > 0, ErrAmount)
    if amount > 100 {
        panic(ErrLimit)
    }
    return amount
}
```

- **The declaration decides.** `Assert` and `panic` take both kinds. Literal texts and `errors.New` log nothing and keep their bytes.
- **The first text goes on the chain**, after `ERR:`. It is `code` or `code:message`. A code has only the letters A to Z and a to z, digits and `_`. The message is any UTF-8 text without a colon. An empty code, another colon and more than 1,024 bytes with `ERR:` are E_TYPE.
- **The second text does not.** It is the message in the source map, in ARC-56 and in `manifest.json`, where the row under `errors` also has the logged text as `log`.
- Two errors can have the same code if both texts are the same. Otherwise a client could not tell them apart: E_NAME, also across packages.
- A signature program has no log: E_TARGET. The log of a failed clear program is lost, so a clear program cannot use such an error, also not through a function: E_CLEAR. Readonly methods can.
- ARC-65 recommends short texts and none of exactly 8 or 32 bytes with `ERR:`. The compiler does not check that.

**Cost.** All places with one code share one block, which logs and fails. A call that succeeds costs what it costs with `errors.New`. Whole programs with one method, for AVM 13 and 14 alike:

| Bytes | `errors.New` | `errors.Logged` |
|---|---:|---:|
| One error | 121 | 137 |
| Five errors | 138 | 217 |
| One error in five places | 138 | 158 |
| `if x == 0 { panic(ErrA) }` | 128 | 142 |

From about five codes on, the optimizer also shares `ERR:` between them where that makes the program smaller. The cost that the manifest states is that of the dearest way, and this can be the one to an error: it is 96 instead of 92 units for the five errors.

**What a client gets.** A node answers a refused group with the program counter and the logs of the failed call:

```json
{"data": {"app-index": 1003, "eval-states": [{"stack": [0], "logs": ["RVJSOlplcm8="]}], "group-index": 0, "pc": 588},
 "message": "... err opcode executed. Details: app=1003, pc=588"}
```

The log is `ERR:Zero` in base64. It is the last one, behind those that the call made before. For an inner call it is one level deeper, under `inner-attrs`. A simulation returns it with the logs of the transaction. State does not change.

On AVM 13 a `biguint` of more than 64 bytes can fail the call at a calculation, before the check that would log a code. For the code on both versions check the length first.

A call has room for 32 logs and 1,024 bytes. If the call has used them up, it fails at the `log` in front of the error and the code is missing. The program counter still leads to the text of the error, since `log` and `err` both have it.

**Several places.** The program counter names the error and not the place, as many places can lead to one block. The [source map](BUILD.md#source-maps) lists them all. A trace of a simulation shows the jump, and its row has the one place.

### Events

`Emit` logs a record as an [ARC-28](https://github.com/algorandfoundation/ARCs/blob/main/ARCs/arc-0028.md) event. The type's name is the event's name and the fields are its arguments.

```go
// Swapped is logged for every trade.
type Swapped struct {
    A, B uint64
}

//tealgo:method
func Swap() {
    Emit(Swapped{A: 42, B: 100}) // logs 1ccbd925 and the two numbers
}
```

- The log is the first four bytes of the SHA-512/256 of `Swapped(uint64,uint64)`, then the ARC-4 encoding of the record. The limits are those of `Log`: 32 logs and 1,024 bytes for one call.
- An event is a record, and its name follows the [rule for the names of methods](#generated-dispatch): underscores, then a letter, then letters, digits and underscores. `_Swapped` is one and `_1` is not. Anything else is E_TYPE or E_ABI. Two events of one contract that start with the same four bytes are E_ABI, and so are two records with one name and the same field types, because the interface has one place for both.
- An event is an effect like any log. It works in methods, readonly methods and the clear program, and is E_TARGET in a signature program. ARC-28 wants events before the result of a method, which holds because the compiler logs the result last.
- A method can have the name of an event for clients, but not in the source. A token with the event `Transfer` and the method `transfer` is written so:

```go
type Transfer struct {
    From, To address
    Amount   uint64
}

//tealgo:method name=transfer
func DoTransfer(to address, amount uint64) {
    Emit(Transfer{From: txn.Sender, To: to, Amount: amount})
}
```

- A function of the contract with the name `Emit` takes precedence.

`contract.arc56.json` lists every event that the programs can log, and at each method those that the method or its helpers can log. The comment of the record is the description. A manual router does not tie events to methods, so they appear only for the contract. `manifest.json` lists `signature` and `selector` under `events`.

## Cryptography and data formats

### Curves, proofs and field hashes

These functions run one AVM instruction each. The first argument names the curve or the algorithm. It is a name from the table, never a value.

```go
x, y := RecoverECDSA(Secp256k1, digest, id, r, s)
Assert(CurveSubgroupCheck(BN254g1, a) && CurvePairingCheck(BN254g2, twos, ones), "proof")
output, ok := VerifyVRF(VrfAlgorand, data, proof, key)
```

| Function | Names | Operands | Result |
|---|---|---|---|
| `RecoverECDSA(C, digest, id, r, s)` | `Secp256k1` | 32 bytes, a number from 0 to 3, 32 bytes, 32 bytes | The public key as two coordinates of 32 bytes |
| `DecompressECDSA(C, key)` | `Secp256k1`, `Secp256r1` | 33 bytes that start with 2 or 3 | The same |
| `CurveAdd(G, a, b)` | A group | Two points | Point |
| `CurveScalarMul(G, a, n)` | A group | Point, scalar of 0 to 32 bytes | Point |
| `CurveMultiScalarMul(G, points, scalars)` | A group | At least one point, as many scalars of exactly 32 bytes | Point, the sum of the products |
| `CurvePairingCheck(G, a, b)` | A group | Points of `G`, as many points of its partner, at least one of each | `bool`: the product of the pairings is one |
| `CurveSubgroupCheck(G, a)` | A group | Point | `bool`: it is in the subgroup of prime order |
| `CurveMapTo(G, e)` | A group | Field element | Point in the subgroup |
| `VerifyVRF(V, data, proof, key)` | `VrfAlgorand` | Any length, 80 bytes, 32 bytes | The output of 64 bytes and a `bool` |
| `VerifyFalcon(F, data, sig, key)` | `FalconDet1024`, `FalconDet512` | Any length, any length, 1,793 or 897 bytes | `bool` |
| `VerifyMLDSA(M, data, sig, key, context)` | `MLDSA44`, `MLDSA65` | Any length, 2,420 or 3,309 bytes, 1,312 or 1,952 bytes, at most 255 bytes | `bool` |
| `MiMC(M, data)` | `BN254Mp110`, `BLS12_381Mp111` | One or more elements of 32 bytes | 32 bytes |
| `Poseidon2(P, data)` | `BN254t2`, `BLS12_381t2` | One or more elements of 32 bytes | 32 bytes |

All operands and results are `bytes`, except `id` and the `bool` results.

- The groups are `BN254g1` with its partner `BN254g2`, and `BLS12_381g1` with `BLS12_381g2`.
- A point is its two coordinates, uncompressed and big-endian: 64, 128, 96 and 192 bytes for the four groups. A coordinate of a `g2` group is two numbers, the real part first. Ethereum's format for BN254 has the imaginary part first. The point at infinity is all zeros.
- A field element for `CurveMapTo` is one number for a `g1` group, with any number of bytes. For a `g2` group it is two numbers, exactly 64 or 96 bytes. The maps are those of [RFC 9380](https://www.rfc-editor.org/rfc/rfc9380): SVDW with Z = 1 for BN254 and SSWU for BLS12-381. The cofactor is cleared. Hashing the message to the field is up to the program.
- `VrfAlgorand` is ECVRF-ED25519-SHA512-Elligator2 of draft-irtf-cfrg-vrf-03. RFC 9381 is another version, and its proofs do not verify.
- Falcon signatures have the compressed deterministic form of Algorand, which starts with `ba` or `b9`.
- `VerifyMLDSA` checks pure ML-DSA of [FIPS 204](https://csrc.nist.gov/pubs/fips/204/final), not the variant that signs a hash. The context separates uses of one key. Most signers leave it empty, then pass `""`.
- `MiMC` and `Poseidon2` are for circuits. Their security for other uses is less studied than that of `Hash`. They are not names of `Hash`, because `Hash` never traps.
- A function of the contract with one of these names takes precedence.

#### Trap or false

A trap ends the program. False and the listed values are ordinary results that the program must check.

| Function | Traps | Returns false or a value |
|---|---|---|
| `RecoverECDSA` | `id` above 3, `digest` not 32 bytes, `r` and `s` together not 64 bytes, no key found | A wrong digest or signature gives **another key**. Compare the key |
| `DecompressECDSA` | Another length or first byte, a number that is no coordinate | |
| `CurveAdd`, `CurveScalarMul`, `CurveMultiScalarMul` | A wrong length, a coordinate that is not below the modulus, a point off the curve, a scalar over 32 bytes | A point **outside the subgroup** is accepted, see below |
| `CurvePairingCheck` | As above, no points, different counts, a point outside the subgroup | False if the product is not one |
| `CurveSubgroupCheck` | A wrong length, a coordinate that is not below the modulus, a point off the curve | False for a point outside the subgroup. True for infinity |
| `CurveMapTo` | An element that is not below the modulus, for `g2` also another length | |
| `VerifyVRF` | `proof` not 80 bytes, `key` not 32 bytes | False and 64 zero bytes for any other failure |
| `VerifyFalcon` | `key` of another length | False for every wrong signature, also of a wrong length |
| `VerifyMLDSA` | `sig` or `key` of another length, `context` above 255 bytes | False for every wrong signature **of the right length** |
| `MiMC`, `Poseidon2` | Empty data, a length that is no multiple of 32, an element that is not below the order of the group | |

- `RecoverECDSA` accepts both forms of `s`. `VerifyECDSA(Secp256k1, ...)` accepts only the lower one.
- **Check the subgroup of points from outside.** For a point outside it, `CurveScalarMul` and `CurveMultiScalarMul` are not reliable. In our tests the node gave the right point for scalars of 101 bits. With 128 bits and more it gave another point, without an error. So a cofactor cannot be cleared this way.
- `RecoverECDSA(Secp256r1, ...)` is E_TYPE. The node lists that curve but always fails.

#### Cost and availability

The functions work in methods, readonly methods, the clear program and signature programs. AVM 13 has all of them except `FalconDet512` and `VerifyMLDSA`, which are E_TARGET there. The [resource bounds](BUILD.md#resources) use the longest operand that is possible. Assert a length to get a lower one.

| Function | AVM 13 | AVM 14 |
|---|---:|---:|
| `RecoverECDSA` | 2,000 | 2,000 |
| `DecompressECDSA`, k1 and r1 | 650, 2,400 | 210, 270 |
| `VerifyVRF` | 5,700 | 6,190, and 3 for each 64 bytes of data |
| `VerifyFalcon`, 1024 and 512 | 1,700, none | 1,410 and 690, and 5 for each 64 bytes of data |
| `VerifyMLDSA`, 44 and 65 | none | 3,700 and 5,850, and 5 for each 64 bytes of data |
| `MiMC` | 10, and 550 for each element | The same |
| `Poseidon2` | 7, and 350 for each element | The same |

| Units, the same in both | `BN254g1` | `BN254g2` | `BLS12_381g1` | `BLS12_381g2` |
|---|---:|---:|---:|---:|
| `CurveAdd` | 125 | 170 | 205 | 290 |
| `CurveScalarMul` | 1,810 | 3,430 | 2,950 | 6,530 |
| `CurveMultiScalarMul` | 3,600 | 7,200 | 6,500 | 14,850 |
| and for each point | 90 | 270 | 95 | 485 |
| `CurveSubgroupCheck` | 20 | 3,100 | 1,850 | 2,340 |
| `CurveMapTo` | 630 | 3,300 | 1,950 | 8,150 |
| `CurvePairingCheck` | 8,000 | 8,000 | 13,000 | 13,000 |
| and for each pair | 14,800 | 3,700 | 20,000 | 5,000 |

- **Name the `g2` group in a pairing check** and put its points first. The node counts the second operand in points of the named group, so the same check of two pairs costs 15,400 instead of 37,600 units on BN254. An odd number of pairs costs as much as the next even one.
- One application call has 700 units, so a pairing check needs `EnsureBudget` or a larger group. A signature program has 20,000 for each transaction.
- An ML-DSA signature is longer than all arguments that a call holds without a surcharge. The [test contract](../tealtest/testdata/mldsa.go) takes signature and key in parts into boxes.
- Arguments of one call hold 2,048 bytes without a surcharge. A Falcon-1024 key and its signature do not fit together. Read one of them from another member of the group, as in this [example](../m1/testdata/proofs.go), or from a box. A call with a higher fee can have up to 16,384 bytes of arguments, 4,096 in each.

### Base64 and JSON

```go
claims := Base64Decode(URLEncoding, payload)
user := JSONString(claims, "sub")
until := JSONUint64(JSONObject(claims, "act"), "exp")
```

| Function | Operands | Result |
|---|---|---|
| `Base64Decode(E, data)` | `URLEncoding` or `StdEncoding`, `bytes` | `bytes`, at most three quarters of the text |
| `JSONString(object, key)` | `bytes`, `bytes` | `string`, the decoded text of one entry |
| `JSONUint64(object, key)` | `bytes`, `bytes` | `uint64` |
| `JSONObject(object, key)` | `bytes`, `bytes` | `bytes`, the entry exactly as written, with its spaces |

Everything else traps. There is no form that reports a missing key instead. The functions work in every kind of program and on both AVM versions. A function of the contract with one of these names takes precedence.

#### Base64 text

- `StdEncoding` uses `+` and `/`, `URLEncoding` uses `-` and `_`, as in [RFC 4648](https://www.rfc-editor.org/rfc/rfc4648). Text of the other alphabet traps.
- Padding is all or nothing: `Zg==` and `Zg` are both `f`, `Zg=` traps. Nothing may follow the padding, so two encoded texts cannot be joined.
- Unused bits in the last character must be zero: `Zh==` traps.
- Carriage returns and line feeds are ignored everywhere, also inside the padding. Spaces and tabs trap. **So several texts decode to the same bytes.** Do not use the text as a unique key.
- Empty text gives empty bytes.

#### JSON text

The functions read one entry at the top level of one object. They cannot read a list, a boolean, `null`, a fraction or a negative number, and a key is not a path. The node parses the whole text at each call, so rules for the whole text apply to every entry.

| Text | Result |
|---|---|
| No object, a byte order mark, a missing or an extra comma, a comment, an unknown escape such as `\x`, a number beyond a 64-bit float | Traps for every key |
| Two equal keys at the top level, also when one is written with escapes | Traps for every key |
| A key at the top level that is not a string, such as `{1:2}` | Traps for every key |
| More than 1,022 nested levels inside the object | Traps for every key |
| Two equal keys inside a nested object | Accepted. A later read of that object traps |
| **Text after the end of the object**, such as `{"a":1} more` | Accepted and ignored |
| A key that is missing or differs in case | Traps |

- `JSONUint64` accepts digits only, from 0 to 18,446,744,073,709,551,615. A larger number, `1.0`, `1e2`, `-0`, `07`, `+7` and `"7"` trap. Such numbers do no harm in entries that are not read.
- `JSONString` replaces escapes. A pair of escaped surrogates gives one character. A single one and each invalid UTF-8 byte give U+FFFD, so the result can be longer than the text. A control character that is not escaped traps, and so does `\u` without four hex digits.
- `JSONObject` returns valid JSON only.
- **Keys follow other rules than strings.** Bytes and control characters stay as they are. `\u` without four hex digits gives U+FFFD. An escaped pair of surrogates also gives U+FFFD, though the node's description says otherwise. Such an entry is not found under its character.
- Another parser may accept or refuse other texts. A signature over the text does not change that: two programs can read different values. Compare exact bytes where that matters.

#### Cost

| Function | Units on both versions |
|---|---|
| `Base64Decode` | 1, and 1 for each 16 bytes of text |
| Each JSON function | 25, and 2 for each 7 bytes of the object |

A read from 1,000 bytes of JSON costs 311 units. To read several entries of a nested object, take the object out once with `JSONObject` and read from the smaller text. The [resource bounds](BUILD.md#resources) use the longest text that is possible.

## Packages

### Shared packages

A contract is one file. It can import packages that other contracts import too.

```go
// Package owner puts one account in control of a contract.
//
//tealgo:package
package owner

var Current = Global[address]("owner")

func Start() { Current = txn.Sender }
func Only()  { Assert(txn.Sender == Current, "only the owner") }
func Hand(to address) {
	Only()
	Current = to
}
```

```go
//tealgo:app global=0,1
package vault

import "example.com/shop/lib/owner"

//tealgo:bare create NoOp
func Create() { owner.Start() }

//tealgo:method name=transfer_ownership
func HandOver(to address) { owner.Hand(to) }
```

`tealgo build -o out contracts/vault.go` finds the package without an option. Two [example contracts](../m1/testdata/vault.go) share [three packages](../m1/testdata/shared).

### Where packages are

The [standard library](STDLIB.md) ships with the compiler. A two-component path such as `tealgo/math` selects its embedded source, even outside a module. Local imports follow the rules below.

The nearest directory above the contract with a `go.mod` is the root. Its `module` line gives the import path of the root. An import is `<module>/<directory>` and names a directory below it, or it is a [package of another repository](#packages-of-other-repositories).

- The compiler reads only that `module` line. It ignores all other lines, such as `require` and `replace`, and a `go.work` file. It never uses the network or the module cache, so a package from elsewhere has to be in your tree. `go mod init example.com/shop` makes the file.
- Nothing outside the root can be read. `..`, other modules without a copy and the Go standard library are refused. A directory below the root with a `go.mod` of its own is another module. A symbolic link to a directory works only if it is relative and stays below the root. A linked file is refused.
- A package is every `.go` file directly in its directory, apart from `_test.go` files and names that start with `.` or `_`. The root itself cannot be imported, nor can a contract. A contract can be [embedded](#programs-of-other-contracts).
- The build depends only on the text of the files and their paths below the root. The same tree at another place gives the same files, byte for byte.
- Without an import nothing of this applies, and no `go.mod` is needed.
- `go build ./...` and `go vet ./...` try to compile these packages and do not know the built-in operations. In a module that also has ordinary Go code, keep contracts and packages below a `testdata` directory, which Go skips, or name their directories in an `ignore` line of `go.mod`, for Go 1.25 or later.

### Packages of other repositories

An import with the path of another repository, such as `import "tealgo.dev/x/ratelimit"`, needs a copy in the tree. [`tealgo get`](BUILD.md#packages-of-other-repositories) makes it.

- The compiler looks up only paths outside of the own module, in the file `tealgo.sum` beside `go.mod`. The line `tealgo.dev/x v0.1.0/ratelimit h1:…` stands for the directory `_tealgo/tealgo.dev/x/ratelimit`. A path without a line is refused. The module needs its own line `tealgo.dev/x v0.1.0 h1:…` with the same version. The file is refused if a line has no version such as `v1.2.3`, or names a path that `tealgo get` never writes: one without a host such as `fmt` or `tealgo/…`, or one of the own module. One build reads the file once.
- The digest covers every file of the package that the compiler reads, its README, and the licenses and notices from there up to `_tealgo/tealgo.dev/x`. It is compared before the source is parsed. If it differs, the import is an error. Only copies that the build uses are compared.
- Packages in a copy import each other by the same paths. They keep the rules of every [package](#what-a-package-may-contain), with one more: they cannot [embed a program](#programs-of-other-contracts).

### What a package may contain

Each of its files has the line `//tealgo:package` in the comment before its `package` clause. So neither an ordinary Go file nor a contract is taken by mistake.

| Declaration | In a package |
|---|---|
| Constants, templates, records, [declared types](#declared-types), [methods](#methods), functions, [constraints](#generic-functions), interfaces for typed calls | As in a contract |
| Storage | Allowed. The contract must state its reservation, see below |
| [Errors](#named-errors) | As in a contract |
| `//tealgo:` directives on functions | E_DIRECTIVE. **A package has no entry points** |
| Imports of other packages | Allowed, but no cycles |

A package can never add a route, a bare action or a clear program. To reuse a method, write it in the contract and call the shared function, as `HandOver` does. The optimizer usually removes the extra call. All routes of an application thus stand in one file, with the name, the action and the argument names that clients see.

The storage of a package is the storage of the contract. It takes schema slots and raises the minimum balance. So a contract that imports a package with global or local state needs the explicit `global=` or `local=` option, even if no declaration is used. The message tells the least numbers. Functions of a package can do whatever functions of the contract can do: read the call, write state, log and send inner transactions. Review them like the contract.

### Names of a package

- `import "example.com/shop/lib/owner"` declares the package name in this file, `import own "…"` another one. Several imports can stand in one group, as in `import ( ... )`. `.` and `_` imports are refused.
- `owner.Only` works wherever a name of the contract does: calls, types, literals such as `fees.Split{Net: 1, Fee: 0}`, constants, storage keys, cases and loop bounds.
- **Only names with a capital letter can be used from outside.** Fields of a record can be used in any case, because they are the names that clients see. Go would hide the lower-case ones.
- Names of different packages do not clash, also not with those of the contract. A package that declares its own `Itob` hides the operation only for itself.
- Parameters, local variables and other declarations of the package cannot have the name of an import.
- Every import must be used in its file. Declarations of a package need no use. They are checked, and functions without a call add no bytes.
- Some names meet in the output of the build and must differ over all packages: templates, storage keys and prefixes of one scope, records in the interface, and storage of one scope and kind in the interface. The compiler asks to rename one.

All files have the meaning that they would have in one file. The same declarations written as one source give the same programs.

### Packages in the output

Errors name the file by its path below the root, such as `lib/owner/owner.go:7:16: E_NAME: …`. The contract keeps its base name. Errors are sorted by file, line and column.

`manifest.json` and the source maps get `imports`, one row for each file:

```json
"imports": [{"name": "lib/owner/owner.go", "package": "example.com/shop/lib/owner", "sha256": "…", "start": 412}]
```

The row of a file from another repository also has `module`, `version` and `digest`, as in `tealgo.sum`. The build has compared the files with the digest. The version is what `tealgo get` wrote down.

`input` stays the contract. Every source position in maps and manifest counts through the contract, one separating byte, the first file of `imports`, one byte, and so on. A position `p` is in the last file whose `start` is not above `p`, at byte `p - start`. A storage row of the manifest has `package` if a package declares it.

| Problem | Diagnosis |
|---|---|
| `.` or `_` as the name of an import | E_SYNTAX at the import |
| No `go.mod`, path outside the module, missing directory, linked file | E_INPUT at the import |
| Path of another repository without a line in `tealgo.sum`, a line there that `tealgo get` does not write, copy that is missing or was changed, `Program` in a copy | E_INPUT at the import, or at the path of `Program` |
| Package that needs itself | E_CYCLE at the import that closes the circle |
| Missing or other directive, entry point in a package | E_DIRECTIVE in the package |
| Name that is missing, not exported, used twice, or an unused import | E_NAME |
| State in a package without a reservation | E_SCHEMA at the app directive |

## Signature programs

A signature program approves a transaction instead of running as an application. An account that signs it lets everyone who holds it spend within its rules. Without such a signature it controls its own contract account. A source file holds either an application or one signature program.

```go
//tealgo:lsig
package escrow

import "tealgo/lsig"

const receiver = Template[address]("RECEIVER")
const lock = Template[bytes]("LOCK")

//tealgo:sign pay
func Approve(secret bytes) bool {
    lsig.NoRekey()
    lsig.MaxFee(10_000)
    // The close pays all at once. After it everybody knows the secret, but
    // nothing is left that they could burn with fees.
    Assert(txn.Amount == 0 && txn.CloseRemainderTo == receiver, "pay by closing to the receiver")
    return Hash(sha256, secret) == lock
}
```

```text
//tealgo:lsig
//tealgo:sign any|pay|keyreg|acfg|axfer|afrz|appl [allow=RISKS]
```

- The lsig directive replaces the app directive and has no options. The file has one sign function with a capital letter, which returns bool. All other functions are private. Every other directive is refused.
- The program first checks the named transaction type. With `any` it signs every type.
- `txn` is the transaction to sign, and `txn.F` reads its [fields](#fields).
- `Group(i)` reads the other members of the group.
- What differs from one account to the next, such as the number of a customer, can be [filled in after the build](#values-after-the-build).

### Checks from the library

Do not write the usual checks yourself. These packages of the [library](STDLIB.md) have them, with the same bytes as the lines written out:

| Package | What it has |
|---|---|
| [`tealgo/lsig`](STDLIB.md#lsig) | Checks of the fields that can cost the account: rekey, fee, close |
| [`tealgo/tx`](STDLIB.md#tx) | Names for the kinds of transactions and for the actions of a call, such as `tx.KindPayment` and `tx.ActionNoOp` |
| [`tealgo/guard`](STDLIB.md#guard) | One complete payment or transfer with an exact amount: `guard.Payment(txn, txn.Sender, to, amount)`. It checks no fee |

```go
// Package sweep sends all kinds of money to one receiver. Somebody else pays.
//
//tealgo:lsig
package sweep

import (
    "tealgo/lsig"
    "tealgo/tx"
)

const receiver = Template[address]("RECEIVER")

//tealgo:sign any
func Approve() bool {
    lsig.SponsoredNoRekey()
    lsig.NoClose()
    lsig.NoAssetClose()
    switch txn.TypeEnum {
    case tx.KindPayment:
        return txn.Receiver == receiver
    case tx.KindAssetTransfer:
        Assert(txn.AssetSender == Zero(), "clawback")
        return txn.AssetReceiver == receiver
    }
    return false
}
```

| Call | Accepts | Still open |
|---|---|---|
| `lsig.NoRekey()` | No rekey | Every fee and close |
| `lsig.MaxFee(most)` | A fee of up to `most` microAlgos | Many transactions that each pay it |
| `lsig.NoClose()` | No close of the account | The close of an asset holding |
| `lsig.NoAssetClose()` | No close of a holding | The close of the account |
| `lsig.CloseOnlyTo(to)`, `lsig.AssetCloseOnlyTo(to)` | No close, or one to `to` | Who sends the group, and when |
| `lsig.SponsoredNoRekey()` | No rekey, no fee, and a place after the first one | Both closes, and who the first member is |

- **None of them checks the kind, the receiver, the amount, the asset or a clawback.** Write these checks yourself, as above, or take `guard`.
- With `any` a program needs the checks of both closes.
- `SponsoredNoRekey` keeps the first place free for the member that pays the fees. **Two members of one group can still rely on the same other member**, and the compiler says nothing, because the program does test `txn.GroupIndex`. If the program reads another member, fix its distance, as in `Group(txn.GroupIndex - 1)`, or let that member name what it is for, for example in its note.
- A signature that an account gave is valid on every network. If the account exists on another one too, add `Assert(global.GenesisHash == network, "network")`. A contract account does not need it.

Two complete programs: [depositaddress.go](../examples/testdata/depositaddress.go) is an address without a key for each customer, which can only pay one receiver. With [subscription.go](../examples/testdata/subscription.go) somebody can take a fixed amount once in each period. Their [test](../tealtest/signatures_test.go) has the attacks, and takes out each check to see that one of them then succeeds.

**Values of a program.** What differs by network comes from the build, as a number if it is one: `const usdc = Template[uint64]("USDC")` and `Assert(txn.XferAsset == usdc, "asset")`. A value that differs from one account to the next, such as the number of a customer, is [filled in after the build](#values-after-the-build).

### Arguments of a signature

The parameters of the sign function are the arguments of the signature, in order. Each one is read and decoded before the body runs.

| Parameter | Argument |
|---|---|
| `bytes`, `string` | The whole argument as it is, without a length prefix and without a check |
| Any other wire type | Its canonical encoding, as for a [method](#wire-types). Everything else traps |

There is no `Raw`. Take `bytes` for unchecked data and use `Decode[T]` where a value is needed. A `bytes` field inside a record keeps its length prefix.

A missing argument traps. The program reads all its parameters, also those that the source ignores. The build fails with E_VERIFY if such a read got lost.

**Extra arguments depend on the network, not on `-avm`.** MainNet and TestNet run consensus v43, which accepts arguments that the program does not read. The next version, the one with AVM 14, refuses them, even empty ones and also for programs of AVM 13. The program cannot see extra arguments, and the number of the transaction stays the same with them. So do not rely on the node to refuse them, neither for a contract account nor for a signature that an account gave. This is from the source of go-algorand at commit `ea4fb39`, and [a test](../tealtest/signatures_test.go) tries both.

**No signature covers the arguments.** Whoever sees the transaction can replace them. The program must check every argument that matters against the transaction or a constant. A test of a field against an argument is [no check of the field](#decisions-about-the-account).

### Available operations

An operation or field that the node refuses in signature mode is E_TARGET at the place where it is written, also in helpers and unused functions. The rule comes from the instruction table, not from a list. It excludes state, boxes, logs, inner transactions, balances, parameters of assets, applications and accounts, effects of other members, and the round and time of the current block. Hashes, signature checks, arithmetic, group fields, scratch, `Block` and the remaining fields of `global`, also `global.OpcodeBudget`, work. Storage declarations are E_TARGET too.

### Decisions about the account

Some fields can cost the signer the whole account. **Every approval must depend on each of them**, or the directive must allow the risk:

| Risk | Field | Needed for |
|---|---|---|
| `rekey` | `txn.RekeyTo` | Every program |
| `close` | `txn.CloseRemainderTo` | `pay` and `any` |
| `asset-close` | `txn.AssetCloseTo` | `axfer` and `any` |
| `fee` | `txn.Fee` | Every program |
| `group` | `txn.GroupIndex` | Programs that read another group member. Otherwise two members can rely on the same payment. If each such read is at one fixed distance, as in `Group(txn.GroupIndex - 1)`, a test of what it reads counts too |

```go
//tealgo:sign appl allow=rekey,fee
```

A program that can accept without this is E_FLOW at the return that accepts. The node refuses transactions with fields of another type, so the named type removes the risks of the others.

Whoever sends the transaction chooses the arguments, all fields and the whole group, and has seen every earlier signature. So only two things check a field, on each path to an approval:

1. **A test that is computed from the field and from known values only**, and that refuses some values of the field.
2. **A signature over `txn.TxID` with a known key.** The ID stands for all fields, so this checks every risk.

**Known** are constants, templates, [values after the build](#values-after-the-build), the sender of the transaction, the fields of `global` that no sender chooses, such as `global.GenesisHash`, and what is calculated from them. An argument or another field becomes known on a path where it is equal to a known value, or where its hash is equal to one that the source has.

| Counts | Remarks |
|---|---|
| `Assert(txn.Fee < 9)`, `txn.Fee == 1 \|\| txn.Fee == 2`, `if txn.Fee > 9 { Reject() }` | Also in a helper or on its result, or first in a variable, `ok := txn.Fee < 9`, and later `Assert(ok)` |
| `txn.RekeyTo == Zero()`, `txn.RekeyTo == txn.Sender` | |
| `n == 5 && txn.Fee <= n`, `switch n { case 5, 6: … }` | `n` is known. The test that uses it comes later |
| `Extract(data, 0, 8) == TAG` | This slice is known, not `data`. `Btoi(a) == 1` makes the number known and not the bytes `a` |
| `Hash(sha256, terms) == LOCK && txn.Fee <= Btoi(terms[0:8])` | One value whose hash the source has is known with all its slices. The hash is sha256, sha512, sha512_256, sha3_256 or keccak256, and at least 16 bytes of it are compared |
| `VerifyEd25519(txn.TxID, sig, KEY)` | Also `VerifyEd25519Bare`, `VerifyFalcon`, `VerifyMLDSA` with a known context, `VerifyECDSA`, `VerifyRSA1024` and larger, and a key from `RecoverECDSA(…, txn.TxID, …)` that is equal to a known one |
| `VerifyEd25519(txn.TxID, sig, key) && Hash(sha256, key) == OWNER` | In any order |
| `if VerifyEd25519(txn.TxID, a, KEY1) { votes++ }`, and so on, then `votes >= 2` | |
| `Group(txn.GroupIndex).Fee < 9` | Also as [`tx.Fee()`](STDLIB.md) |

| Does not count | The way out |
|---|---|
| `txn.RekeyTo == next` with an argument `next`, `txn.RekeyTo == txn.Receiver`, `txn.Fee <= Group(0).Amount`, `n < 5000 && txn.Fee < n` | Compare with a known value |
| A signature over anything else: a message, a field, a hash or a piece of the ID, or the ID with something joined to it | Sign `txn.TxID`. If the key cannot do that, as in Ethereum wallets, which put a text of their own in front, check each field with a constant beside the signature, as [`lsig.NoRekey()` and `lsig.MaxFee(2000)`](STDLIB.md) do. A limit that is itself signed needs `allow=` |
| A key from an argument, `txn.Note` or `Group(0).Sender` | Compare the key or its hash with a constant |
| `Hash(sha256, limit+memo) == LOCK`, or `limit+memo == TERMS`: the sender can move bytes from one part to the other | Pass one argument and slice it: `terms[0:8]`, `terms[8:]` |
| The hash of the keys from `RecoverECDSA`, `Hash(keccak256, x+y)[12:] == ADDR` | Pass the key as one argument: `Hash(keccak256, key)[12:] == ADDR && x == key[0:32] && y == key[32:]` |
| A hash inside a hash, and so a tree: a node could pass for a leaf | Compare each hash with a constant |
| `keys[i]` or `limits[i]` with an argument `i` | `switch i { case 0, 1, 2: … }` around it |
| A read that no test uses, `txn.Fee < 9 \|\| x == 1`, a check in a loop that may not run, an `if` on the field that accepts on both ways | An `Assert` on every path |
| A calculation that fails for some values, such as `_ = 1000 - txn.Fee` | `Assert(txn.Fee <= 1000)` |
| A test with one possible answer that the compiler sees: a value compared with itself, a comparison that holds for every number, the length of a field | A test that can fail |
| `VerifyVRF`, `CurvePairingCheck`, `ModExp`, `VerifyRSA512`, `sumhash512`, `MiMC`, `Poseidon2`, and signatures that are added as numbers | Sign `txn.TxID` with a key from the list above |
| `Group(i).Fee < 9` for every other `i`, also `txn.GroupIndex + 0` | `txn.Fee` |

If your program is safe for a reason that is not in the first table, use `allow=`.

**The sender chooses the way through the program.** If one way reads `terms[0:4]` as the limit and another one `terms[0:8]`, the source has written both, and the sender can take either. The same holds for `if first { limit = 1000 } else { limit = 2000 }` and for a loop of up to 64 turns, as in `for i := range 10 { if i == tier { break }; limit *= 10 }`. A limit from a longer loop is a choice of the sender.

**Your own place in the group.** `Group(i).F` is the field `F` of the signed transaction if `i` is exactly the value of `txn.GroupIndex`, also in a variable or a slot with one assignment, a parameter, or the result of a helper with one `return`. If one of several values may arrive, the read is one of another member, even if each of them is the own place. This includes `min` and `max`. So it does not count, and the program needs a check of `txn.GroupIndex`. A read of the own place is no read of another member and no check of `txn.GroupIndex`. A read of an array field, such as `Group(i).ApplicationArgs[0]`, always counts as one of another member.

**What it does not tell.** The check does not judge which values the program lets through: `Assert(txn.Fee > 0)` passes, and so do tests that are always true, such as `Assert(min(txn.Fee, 1000) <= 1000)` or `Assert(txn.Fee / 2 <= 9223372036854775807)`, or a rejection behind two conditions that exclude each other. This list is not complete. Where it cannot follow the program, for example after more than 64 different states at one place, it may ask for a check that is there. Put the test into an `Assert` of its own or allow the risk.

It says nothing about the amount, the receiver, the sender or a clawback. It does not know what a key signs for other programs, and only `VerifyEd25519` is bound to the program. It does not notice reuse. A program that asks for no signature of the transaction accepts again and again until the account is rekeyed or empty, on every network where it is valid. Limit it with `txn.Lease`, `txn.LastValid` and `global.GenesisHash` where that matters, as [subscription.go](../examples/testdata/subscription.go) does. `tealgo vet` has [a hint](VET.md#signature-programs) for a program that limits nothing of this.

### Size and budget

| Limit of the pinned node | Rule |
|---|---|
| Program and arguments | 1,000 bytes each for every transaction of the group, shared by the group. More costs a fee for each byte |
| Absolute | 16,000 bytes of program and 16,000 bytes of arguments for one signature |
| Budget | 20,000 units for every transaction of the group, shared by its signature programs |

Only the absolute program size fails the build, with E_SIZE. The compiler does not know the group, and a larger program is valid if the group has room or pays. The manifest reports the size.

### Files of a signature program

| File | Contents |
|---|---|
| `program.bin`, `program.teal`, `program.map.json` | As for an application |
| `manifest.json` | See below |
| `program.unfilled` | In place of `program.bin`, if the source has [values after the build](#values-after-the-build). The manifest has other keys then |

There is no clear program, schema or route. The manifest shares the keys for source, target, templates and files with that of an application.

| Key | Meaning |
|---|---|
| `kind` | `signature`. The manifest of an application has no such key |
| `address` | Contract account of the program. Unused if an account signs the program |
| `salted` | Only for AVM 14: `address` and `salt` of the account that the same program has under the signature scheme `ls` |
| `signs`, `allow` | From the directive |
| `arguments` | Name, source type and `encoding`, which is the wire type or `raw` |
| `resources` | Proven [bounds](BUILD.md#resources) on cost, stack and scratch. Its `transactions` is the number whose budget holds the cost |
| `bytes`, `allowance`, `transactions` | Program size, free bytes for each transaction and the number of transactions whose allowance holds the program |

The address must not be a point of the Ed25519 curve, or someone could in theory hold its private key. Nodes refuse to submit such transactions. About half of all programs therefore end with an unused `intcblock`, which costs three bytes. Its number is the first one that works, so builds stay reproducible.

**A program has two accounts from AVM 14 on.** The consensus version of AVM 14 adds signatures that name their scheme. Under the scheme `ls` the address commits to the program and to a salt of one byte next to it. `salted` has the lowest salt that gives an address without a private key, like `goal`. The two accounts hold separate funds, and each needs its own form of signature. Until clients support the new one, use `address`. An account that already holds funds keeps working.

### Limits on the fee

A program that anyone can use should limit `txn.Fee`, or a caller can burn the account's money. **Do not set the limit to the minimum fee.** A transaction can need more:

- An account with a post-quantum key can sign a program, and its longer signature costs extra. With Falcon-1024 it is three times the minimum fee under consensus v43, and the next version prices each scheme by size and work.
- A program above its free bytes pays for the rest.

Choose the highest loss that is acceptable, such as `txn.Fee <= 10_000`. With a limit that is too low, another transaction of the group has to pay the rest.

## Limits

### Rules of the ledger for a call

- An approved call keeps its effects only if the whole group succeeds. A later failure undoes them. The program cannot catch a failure. To the ledger these are different: a result of false, a failure while running, a used up budget and a transaction that the protocol refuses.
- The ledger decides what is valid, which resources a call can reach and in which order the transactions apply.
- An update runs the old approval program. Then the new pair is checked and stored. It can change the global schema and the extra pages within the rules of the target, never the local schema. A deletion does not mean that all accounts have closed out before.
- The clear program needs an account that has opted in. The ledger removes the local state even if the program fails or refuses, and then drops what that run changed. If the application is deleted, nothing runs. A budget that is too small before the run can fail the transaction instead. No box and no inner transaction can be reached from a clear function: E_CLEAR.

### Limits of the target

These are the numbers of the pinned Future profile. The [target table](BUILD.md#targets) tells what differs for AVM 13.

| Quantity | Limit |
|---|---|
| Machine | 1,000 values on the stack, 256 scratch slots, 4,096 bytes for each byte value |
| Logs | 32 entries and 1,024 bytes together, with the prefix of the result |
| State | 64 global and 16 local entries. A key has at most 64 bytes, a byte value 128, both together 128 |
| Group | 16 transactions, 700 units of budget for each application call, shared by the group, 256 inner transactions, a depth of 8, and version 4 or later for an inner application |
| Arguments | 16 for a call. 2,048 bytes in total, up to 16,384 with a higher fee |
| Resources | Eight references in the lists of the call, boxes included, or an access list of up to 16. Not both. The rules for each kind and for pairs apply |
| Boxes | 32,768 bytes for a box. Each reference adds 2,048 bytes to the quotas for reading and writing |
| Programs | 2,048 bytes for each page, one page and up to three extra ones, up to seven with a higher fee and more balance. Each program and their sum must fit the reserved pages |

GA has the exact rules in `config/consensus.go`, `data/transactions/application.go`, `ledger/apply/application.go` and `data/transactions/logic/{eval,box,fields,opcodes}.go` at the pinned revision. If this page and GA differ there, this page is wrong and gets repaired. A source that built and whose program the node accepts is not refused for it without a note in the changelog, see [What stays](#what-stays).

### Sizes of some forms

These numbers are measurements of one compiler and no promise.

Some forms make a smaller program than the longer source that says the same. These are small contracts with one method that uses the form once, for AVM 14 with the optimizer: the bytes of the whole program and the bound for the cost of a call.

| Form | Bytes, longer source | Bytes | Cost, longer source | Cost |
|---|---:|---:|---:|---:|
| `min(x, y)` | 135 | 121 | 86 | 80 |
| `min` of four values | 170 | 145 | 114 | 105 |
| `min(max(x, 3), y)` | 149 | 128 | 94 | 86 |
| `min` of two uint256 | 139 | 121 | 90 | 81 |
| `min` of two biguints | 144 | 130 | 99 | 93 |
| `case 1, 2:` | 142 | 136 | 90 | 83 |
| `case 1, 2, 3:` | 149 | 138 | 94 | 83 |
| Two texts that the program has anyway | 176 | 176 | 95 | 95 |
| `var a [4]uint64` | 142 | 133 | 98 | 88 |
| `var a [20]uint64` | 190 | 135 | 150 | 93 |
| `var a [9]bool` | 172 | 134 | 127 | 90 |
| `var a [6]Pair`, two uint64 each | 189 | 145 | 138 | 99 |

Without the optimizer the forms are smaller too. One uint128 as `[1]uint128{}` takes one unit more and 15 bytes less.

Loops with a start or a step and bit operators on uint256, with the bounds for AVM 13 and 14. The bytes are the same for both. The loops run at most 10 times, which an `Assert` on x enforces.

| Longer source | v13 / v14 | Bytes | Form | v13 / v14 | Bytes |
|---|---:|---:|---|---:|---:|
| `BytesOr` with 1 | 88 / 84 | 157 | `wide \| 1` | 83 / 79 | 152 |
| `BytesAnd` | 88 / 84 | 124 | `wide & wide2` | 83 / 79 | 119 |
| `BytesAnd` and `BytesNot` | 92 / 86 | 125 | `wide &^ wide2` | 87 / 81 | 120 |
| `i := y` and `for i < x` | unknown | 155 | `for i := y; i < x; i++` | 220 / 220 | 155 |
| `range x - y` with y added | 250 / 250 | 175 | the same | 220 / 220 | 155 |
| `for i < x` with `i += 8` | unknown | 157 | `for i := 0; i < x; i += 8` | 222 / 222 | 157 |
| `range (x + 7) / 8` times 8 | 246 / 246 | 163 | the same | 222 / 222 | 157 |

### Room for variables

A program has 256 scratch slots and 1,000 values on the stack. Each variable, parameter and result of a function has a slot, and so has a value that waits for a later step. A slot is free again at the end of the block of its variable. Functions that call each other need their slots at the same time, others share them. A program that needs more is E_STACK. As for every rule but the size, the translation without the optimizer decides, so the level does not matter. A few large records or arrays take one slot each, whatever their length.

## Build failures

A source with an error gives no output. Each error has a file, a line, a column in bytes, an identifier and a reason, and they are sorted by file, line and column. The identifiers are those of the [index](INTRINSICS.md#diagnostics). Everything that the source alone decides is checked: syntax, types, schema, the target, the stack and layouts. What the compiler cannot build is an error and never a gap in the program. A resource need that is not known is marked as such in the manifest.

| Invalid source or program | Required diagnosis |
|---|---|
| Two unannotated helpers with no approval entry | E_ROUTE, no route |
| Method accepting `Raw[pay]` or a raw packed-tail parameter | E_ABI, invalid raw binding |
| `x, y := MulWide(1, 2)` followed by `z := x + true` | E_TYPE, Boolean operand |
| `if 1 {}` or `GPut("k", true)` | E_TYPE, Boolean condition required or unsupported stored type |
| Duplicate wire selector for one phase/action | E_ROUTE, ambiguous selector |
| `BigDiv(LegacyMul(x,y),z)` with legacyuint inputs x and y | E_TYPE, explicit family conversion required |
| `price.Set(true)` on Global[uint64] | E_TYPE, incompatible stored value |
| Low-level GPut with omitted global reservation | E_SCHEMA, explicit scope required |
| `itxn.Payment` without Fee in Submit | E_INNER, ambiguous fee |
| Readonly entry calls helper with Local.Set | E_READONLY, transitive write |
| Value function with a missing return path | E_FLOW, incomplete return |
| Inner member without a fee choice | E_INNER, ambiguous fee |
| Clear calls a helper that touches a box | E_CLEAR, forbidden effect |
| Serialized pair exceeds the declared pages | E_SIZE, report both sizes and required pages |

## What stays

**TealGo 0.9 is the first public version, and the language can still change before 1.0.** What people report decides what changes.

> **Preview: get your own audit before you put real money in. For contracts that can be updated, check the storage changes before you switch versions.**

- **No silent changes.** A new version may change the language. A source whose meaning would change is refused with a message. Where the compiler cannot do that, the changelog, `CHANGELOG.md`, says what changes, how you notice it and what to do.
- **`tealgo fix`** rewrites old forms where a tool can do it safely. Today those are the forms of the sources that name version 2, the type of a [template](#template-variables) that stands before the equals sign, and a place in the group as the argument of [`tealgo/guard`](STDLIB.md#guard).
- **Numbers.** 0.9.1 only repairs mistakes. 0.10 may change the language, the library or the names of stored data.
- **Your version of the compiler stays as it is.** For the same source, options and values of templates it always gives the same bytes. Each project should name its version of the compiler and keep it. `manifest.json` has it as `compiler`.
- **Contracts on chain never change** because of a new compiler. If you update one with a program from a new version, compare the storage keys, prefixes and types in both manifests first. State that the new program looks for under another name is lost to it.

### What a change has to name

The changelog has an entry for each difference in one of these parts:

| Part | What it covers |
|---|---|
| Interface | Names, signatures, selectors, actions and `readonly` of the methods, the encoding of arguments and results, and what `contract.arc56.json` says |
| Storage | Keys, prefixes and encodings, and the schema and pages that the contract reserves |
| Logs | Signature and bytes of each event, the text of a [logged error](#errors-that-log-their-code), and the order of all logs |
| Behavior | Which calls with enough opcode budget are approved, refused or fail, what they write and send, and which references they need. See the opcode cost below |
| Standard library | The functions, types, keys and behavior of the packages under `tealgo/`. [CryptoLab](https://github.com/AlgoNode/tealgo-cryptolab) is no part of them |
| Files and options | The names of the files, the options of `tealgo build`, and the meaning of each key in the manifest and the source map. `_tealgo` and `tealgo.sum` with the form of its lines too |
| Room | A program that fits its pages, the stack and the scratch slots with the options that it was built with, also one that embeds others. The direct translation after a [failed proof](BUILD.md#if-the-optimizer-is-wrong) can be too large |

These can be different in every version, also in 0.9.1, without an entry:

| Can differ | What follows |
|---|---|
| Bytes of a program | **A signature program gets another address**, and an embedded program another digest. A contract that compares or stores the hash, address or length of a program sees another value. Keep the `.bin` files of all that others know by its hash. A build that [leaves the optimizer out because of a mistake in it](BUILD.md#if-the-optimizer-is-wrong) has more bytes and says so, and with `--strict` it writes nothing |
| Opcode cost | Near the limit a call can fail that had enough budget, or the reverse. `global.OpcodeBudget` depends on it, and so does the number of calls that `EnsureBudget` makes, each with its fee |
| Everything that only describes a program | Texts of errors and notes, listings, positions in source maps, proven bounds, scratch slots that the source does not name. An identifier such as E_TYPE keeps its meaning, but a wrong source can get another one |
| Findings and hints of [`tealgo vet`](VET.md) | So `--strict` can refuse what it took before. The names of the rules stay valid in `//tealgo:allow` |
| Additions | What is refused today can be accepted later. New methods, packages, directives, keys and declared errors can come. A new built-in name never changes what a source means that built without it |

- **The network has rules of its own.** Fees, minimum balances and the limits of groups, references, pages and boxes belong to the network and can change without another AVM version. A call that fails or passes for that reason is no change of the compiler.
- **AVM 14.** Until a public network runs it, its instructions, limits and prices can change, and TealGo follows.
- **Defaults.** `-avm` without a number stays 14 in all versions 0.9. A later AVM version comes as another value of `-avm`, and 13 and 14 stay.
- **Figures.** The units, bytes and calls that this page gives as the cost of a form describe this version and are no rules. The limits of the network are rules.
- **Mistakes.** If a program does something else than this page says, the compiler is repaired, also in 0.9.1. The changelog names the form, the versions with the mistake and how to find out whether a contract has it.
- **Tests.** [`TestPromise`](../compiler/promise_test.go) and [`TestPromisedCalls`](../tealtest/promise_test.go) hold 67 sources with 1,583 calls and what this version did with them. A later compiler that does something else fails there until the changelog has its entry. [A table](../compiler/testdata/promise/held.tsv) names the source for each section of this page, each built-in and each function of the library.

### What 1.0 will promise

**A source that builds with 1.0 will build with every later compiler for the same `-avm` and values of templates, and the same calls will have the same results.** Then the parts in the first table above stay, not only with an entry in the changelog.

TealGo becomes 1.0 when all of this is true:

- At least three months of public use, the last six weeks without a change that breaks sources.
- At least three contracts by people outside of the team, one of them on MainNet.
- An audit by people, not only by models.
- AVM 14 runs on MainNet, or the default target is AVM 13.
- No open question about the core of the language.

## Differences to Go

Where a form of Go is accepted it means what it means in Go, apart from this list. [`TestFrozenForms`](../compiler/frozen_test.go) lists the forms of Go one by one, with the reason for each one that does not build. A few forms stand for a longer one, given with them as the long form, and make the same program.

**The same form with another meaning:**

| Form | Go | TealGo |
|---|---|---|
| `x + y`, `x - y`, `x * y`, `x++` out of range | Wraps | [Fails the call](#arithmetic-on-every-width) |
| `x << n`, `x >> n` with n from the width on | 0 | Fails the call, a constant n is E_TYPE |
| `m[k]` without an entry, a variable in storage before its first write | The zero value | [Fails the call](#storage-like-variables-and-maps). `v, ok := m[k]` works as in Go |
| `x := "abc"` | A string | [bytes](#comparing-records-arrays-and-text). `var x string = "abc"` is a string |
| `==` on bytes | Not allowed for `[]byte` | Compares them |
| Arrays that grow, `append`, `xs[i:j]` | Can share memory | [Copies](#growing-arrays) |
| `xs[5]` of a `[3]uint64`, `b[3:2]` with constants | Refused by the compiler | Builds, and [fails the call](#order-and-failure) |
| `append(xs, x)` alone, `f()` with an unused result | An error only for some built-in functions | [E_TYPE](#order-and-failure) for each result that is not used |
| `p.Balance + p.Take(1)`, where `Take` changes p | Not said | [From left to right](#methods-that-change-a-variable) |
| `for i := a; i < b; i += k` beyond 64 bits | Starts again at a small number | [Fails the call](#loops-with-a-start-and-a-step) |
| `else if` that declares a name again | Hides the old one | The same, and [no other name can hide one](#declarations-of-a-file) |
| `byte` and `uint8` | One type | One type, and [the ABI keeps the spelling](#declared-types) |
| A function name with a capital letter | Can be used by other packages | [Clients can call it](#method-names). In a package as in Go |

**Forms of Go that do not build:**

| Form | Instead |
|---|---|
| `int`, signed and floating numbers, `-x`, `complex` | Unsigned integers and [decimal numbers](#fixed-point-values) |
| `x := ^0`, which is -1 in Go | [`^uint64(0)`](#constant-declarations) |
| `any` and interfaces as the type of a value, type assertions, `error`, `nil` | Each value has one known type. [Generic functions](#generic-functions), [named errors](#named-errors) |
| `x := uint8(n)` that would cut a value | [`Narrow[uint8](n)`](#declared-types) |
| `Pair{B: 1, A: 2}`, the fields of a literal in another order | [The order of the declaration](#zero-values) |
| `var x uint8 = 1 << n`, `now \| 1<<n` for a uint256 now | `1 << n` is a uint64 whatever stands around it, so name the type: `uint256(1) << n` |
| `(1 << 1024) >> 1020`, a step of a constant above 1,024 bits | Smaller steps |
| Pointers, `&x`, `new` | [Receivers](#methods-that-change-a-variable) only |
| `map[K]V`, `make`, `copy`, `cap`, `xs[i:j:k]` | [Maps in storage](#storage), literals, assignment |
| A name in a block that a name around it has already, as `x := 1` for a second x | [Another name](#declarations-of-a-file), or `x = 1`. In Go a `:=` in place of `=` leaves the outer x as it was, without a word |
| `for i := 0; i != n; i++` | `i < n`. With `!=` a start above n, or a step that jumps over n, never ends the loop, and no bound can be shown |
| A target inside of another one, `xs, xs[0] = ys, 1` | [Two statements](#assigning-to-several-elements). In Go the second one writes to the old slice, which others can share. Here an array is a value, and there is no old one |
| Functions as values, closures, method values, `defer`, `go`, `select`, channels, `recover` | Functions with a name. A failure undoes everything |
| Recursion | [Loops](#loops) |
| A statement behind `return`, `break` or another [end of its path](#ends-of-paths) | Leave it out |
| `goto`, `fallthrough` | [Labels](#labels), several values in one case |
| Loops down, with `<=`, with two variables, over a string or a map, `for i = range x` | [Loops with a start and a step](#loops-with-a-start-and-a-step), [`range bytes(s)`](#loops-over-bytes) |
| `b[i] = c` on bytes, `s[i]` and `s[i:j]` on a string, `s < t` | `SetByte`, [slices of `bytes(s)`](#slices) |
| `[]uint8(s)`, `string(n)` of a number | [`bytes(s)`](#text-and-characters) |
| Embedded fields, field tags, a record without fields or without a name, types with parameters | A record with a name |
| Variables of a package with a value, `init`, types declared in a function | [Storage](#storage), constants |
| `func f(xs ...T)`, `f(x, g())` with several results of g, parameters without a name | An array, two statements, `_` as the [name](#private-functions) |
| Constants out of `max`, or out of `len` of an array | [Integer expressions, `len` of a text, sums of texts, comparisons and conversions](#constant-declarations) |
| `import "fmt"` and the rest of the library of Go, imports with `.` or `_` | The [library](STDLIB.md) and [your own packages](#packages) |
| `017`, `.5`, `5.`, `1e3` | `0o17`, `0.5`, `5.0` for a decimal type, `1000` |
| `fmt.Println`, `print` | [`Log` and `Emit`](#events-and-errors) |
