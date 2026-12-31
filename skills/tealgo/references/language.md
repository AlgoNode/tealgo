# The language in short

For a Go programmer who writes a contract. The [specification](../../../docs/TealGo.md) has every rule, the [index](../../../docs/INTRINSICS.md#signatures) every built-in operation.

## A source file

```go
// Package counter counts for its creator. This comment reaches the clients.
//
//tealgo:app
package counter

const most uint64 = 1_000

// Sum of all steps.
var count = Global[uint64]("count")

var ErrStep = errors.New("step is too large") // a sum of constants works too

//tealgo:create
func Create() { count = 0 }

//tealgo:method
func Add(step uint64) uint64 {
	onlyCreator()
	Assert(step <= most, ErrStep)
	count += step
	return count
}

// A function without a directive has a small letter. Nobody outside can call it.
func onlyCreator() { Assert(txn.Sender == app.Creator, "only the creator") }

//tealgo:clear
func Clear() bool { return true }
```

## Entry points

| Directive above a function | Who can reach it |
|---|---|
| `//tealgo:create` | The call that creates the application, once. `name=set_up` behind it gives it another name for clients |
| `//tealgo:method` | An ordinary call (NoOp) of a method with this name |
| `//tealgo:readonly` | The same, for a method that changes nothing. Clients can simulate it for free |
| `//tealgo:method call NoOp,OptIn` | A call with one of these actions |
| `//tealgo:bare call OptIn` | A call without arguments. The function has no parameters |
| `//tealgo:clear` | Clears local state. Exactly one, returns bool, cannot stop the account from leaving |

The actions are `NoOp`, `OptIn`, `CloseOut`, `UpdateApplication` and `DeleteApplication`. **An action that no directive names always fails.** So nobody can update or delete a contract without this:

```go
//tealgo:bare call DeleteApplication
func Destroy() {
	Assert(txn.Sender == app.Creator, "only the creator")
	itxn.Submit(itxn.Payment{Receiver: app.Creator, Amount: 0, CloseRemainderTo: app.Creator, Fee: 0})
}
```

Parameters are ordinary types, or a transaction directly before the call: `pay`, `axfer`, `appl`, `acfg`, `afrz`, `keyreg`, `txn`. Use `address` for an account and `uint64` for the ID of an asset or application. The words `account`, `asset` and `application` are types and no names, so write `who`, `id`, `token` or `appID`. A method can return several values.

A private function takes a transaction too: `func check(tokens axfer, amount uint64)`, called as `check(tokens, n)`. `txn` takes each type and `Group(i)`. No function returns one, and no variable or record holds one.

**A function with a directive has a capital letter, and every other function a small one.** Clients call it by the same name with a small first letter: `Add` is `add`, in the selector too. For any other name write it out, as in `//tealgo:method name=transfer_ownership` or `//tealgo:readonly name=total_supply`. A name that starts with two capitals, such as `IDOf`, always needs that.

## Fields

Fields are values and have no parentheses.

| Field | Meaning |
|---|---|
| `txn.Sender`, `txn.NumAppArgs`, `txn.ApplicationArgs[0]` | The call that runs |
| `global.LatestTimestamp`, `global.Round`, `global.GroupSize`, `global.MinTxnFee` | The network and the group |
| `app.Address`, `app.ID`, `app.Creator`, `app.CallerID` | This application and who called it |
| `payment.Amount`, `Group(0).Receiver` | A transaction before the call |

What takes an argument is a function: `Balance(app.Address)`, `AssetParam(id, AssetTotal)`.

## Types

| Type | Note |
|---|---|
| `uint64`, `bool`, `bytes`, `string`, `address` | `bytes` has any length up to 4,096. A text in quotes is `bytes`, and a `string` where one is expected |
| `uint8` to `uint512` | In steps of 8 bits. Up to 64 bits they are one machine word |
| `[N]T`, `[]T`, records | `N` is a constant expression, as in `[2*rows]byte`. Values: an assignment copies. `[]P{{1, 2}, {A: 3}}`, `[...]uint64{1, 2}`, `[9]uint64{8: x, 2: y}` |
| `byte` | The same type as `uint8`, they mix. Signatures keep the spelling of the source: `f(byte)` and `f(uint8)` have different selectors |
| `type Digest [32]byte` | An array type of its own, which takes a `[32]byte` as it is. `Digest(x)` converts another named one, `Decode[Digest](b)` reads bytes. Clients see the array |
| `type State uint64` | A type of its own. It does not mix with `uint64` |
| `type Role string`, `type Owner address`, `type Flag bool`, `type Q P` | The same over any type of values and over records. `"admin"` and `x > y` fit, a variable needs `Role(s)`. Built-ins want the plain type: `Balance(address(o))` |
| `type ID = uint64` | A second name for the same type, no conversion |
| `biguint` | From `Big(x)`, for wide results on the way. Back with `Narrow[uint64](b)` |

```go
type Status uint64

const (
	Closed Status = iota
	Open
)

type Offer struct {
	Seller address
	Price  uint64
	Status Status
}

// Cost is a method of a record. A method with *Offer can change a variable.
func (o Offer) Cost(units uint64) uint64 { return o.Price * units }

func (o *Offer) Stop() { o.Status = Closed }

//tealgo:method
func Example(units uint64, small uint8) (uint64, bool) {
	o := Offer{Seller: txn.Sender, Price: 5, Status: Open}
	cost := o.Cost(units) + uint64(small)
	fee := MulDiv(cost, 25, 10_000) // exact on the way, rounds down
	o.Stop()
	wide := Big(cost) * Big(cost) / Big(3)
	return Narrow[uint64](wide) - fee, o.Status == Open
}
```

- Every width calculates: `+ - * / %`, `<< >>`, `& | ^ &^`, `++`, `+=`. A result that does not fit its type or lies below zero fails, nothing wraps. `/` rounds down.
- `uint16(x)` of a larger type does not build. `Narrow[uint16](x)` fails at run time if the value does not fit.
- Both sides have one type: `uint64(small) + units`. `Big(x)` is for products that are too large on the way.
- Equal: `a == b`, also for records and arrays `[N]T`. For `[]T` compare `Encode(xs) == Encode(ys)`.
- Swap: `xs[i], xs[j] = xs[j], xs[i]`, also for fields and storage.
- A call can give all arguments of another one: `pay(quote(n))`, not `pay(x, quote(n))` and not for built-ins.
- A type parameter is a type of its own, also `T` of `[T bool]`: write `bool(x)` and `T(y)` to convert, as in Go. A constant cannot have the type T.
- `func last[T any](xs []T) T` takes `bytes` too, with T = byte. `append` on `xs` needs a `[]uint8`.
- Constants can be truths, `const large = rows > 100 && !test`, and count a constant text, `const size = len(prefix) + 8`.
- A call can stand first in an `if` or `switch`: `if settle(); debt > 0 { … }`. A receiver that is not needed has no name: `func (Position) Unit() uint64`.
- `switch` takes every value with `==`, also records and arrays `[N]T`: `switch p { case origin, Point{1, 2}: … }`. A case is a constant or any other value of that type, also a call. Without a subject it is a `bool`: write `case bool(x):` for a type of your own over bool.
- Parts of bytes: `b[2:10]`, `len(b)`. Join: `a + b`. Number to eight bytes: `Itob(n)`, back: `Btoi(b)`.
- `Encode(v)` gives the ARC-4 bytes of any value, `Decode[T](b)` reads them and fails on anything else.
- Hashes: `Hash(sha256, b)`, also `sha512_256`, `keccak256`. Signatures: `VerifyEd25519Bare(data, signature, key)`.

## Statements

```go
func largest(list []uint64) (best uint64, at uint64) {
	Assert(len(list) > 0 && len(list) <= 50, "length")
	for i, v := range list {
		if v <= best {
			continue
		}
		best, at = v, i
	}
	return
}

func reward(level uint64, late bool) uint64 {
	switch {
	case late:
		return 0
	case level > 10:
		return 5
	}
	total := 0
	for i := range level {
		total += i
	}
	return total
}

func newest(list []uint64) uint64 {
	n := len(list)
	for i := range n {
		if v := list[n-1-i]; v > 0 {
			return v
		}
	}
	panic("only zeros")
}

type Bid struct {
	Price uint64
	Units uint16
}

func ranked(a, b Bid) []Bid {
	list := []Bid{a, b, {Price: 1}}
	if list[0] == list[1] {
		list[0].Units += list[1].Units
	} else if list[0].Price < list[1].Price {
		list[0], list[1] = list[1], list[0]
	}
	return list
}

func ticker(name string) bool {
	for _, c := range bytes(name) {
		if c < 'A' || c > 'Z' {
			return false
		}
	}
	return name != "" && name != "ALGO"
}
```

- `for i, c := range b` goes over `bytes`. A string needs `range bytes(s)`.
- Loops count up. Go through a list backwards as in `newest`. `for i := a; i < b; i += 8` works, `i--` and `i <= b` do not. `for i = 0; i < n; i++` counts in a variable from before, which keeps its last value.
- **Bound every loop** with an `Assert` in front of it. The build then proves the highest cost.
- No name hides another one, so give an inner variable a new name. Two blocks side by side can use the same one.
- No recursion, closures, goroutines, `defer`, interfaces as values, `nil` or `&x`.

## Errors

A failure undoes the whole transaction group. Nothing returns an error.

```go
var (
	ErrLate   = errors.New("too late")                 // text for tests and clients, no bytes in the program
	ErrPaused = errors.Logged("Paused", "it is paused") // also logs ERR:Paused, which wallets can show
)

func check(until uint64, paused bool) {
	Assert(global.LatestTimestamp <= until, ErrLate)
	Assert(!paused, ErrPaused)
	if until == 0 {
		panic("no limit")
	}
}
```

## Context

| Expression | Meaning |
|---|---|
| `txn.Sender` | The account that calls |
| `app.Address`, `app.ID`, `app.Creator` | This application |
| `app.CallerID` | The application that calls this one, or zero |
| `global.LatestTimestamp`, `global.Round` | Time of the last block in seconds, and the current round |
| `Balance(a)`, `MinBalance(a)` | In microAlgos |
| `v, ok := Holding(a, id, AssetBalance)` | What an account holds of an asset |
| `Zero()` | The zero address |

A random number from the block or the time can be steered by whoever proposes the block or picks the time of the call. The [library](../../../docs/STDLIB.md#random-numbers) has the oracle for randomness.

## Several files

A directory with files that start with `//tealgo:package` is a [package](../../../docs/TealGo.md#shared-packages). Import it by the module path of the nearest `go.mod`. What starts with a capital letter is visible outside. The [library](../../../docs/STDLIB.md) works the same way: `import "tealgo/math"`. A package of another repository is imported by its path there, after `tealgo get PACKAGE` has [copied it](../../../docs/BUILD.md#packages-of-other-repositories) into `_tealgo`. Never edit such a copy, the build compares it with `tealgo.sum`. Values that are known only at the build are [templates](../../../docs/TealGo.md#template-variables): `const fee = Template[uint64]("FEE")` with `tealgo build -D FEE=5`. Give each its real type: `Template[uint64]` for the ID of an asset, `Template[address]` for an account, bytes only for hashes and keys.
