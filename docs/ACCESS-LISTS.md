# Access lists

A call must name the accounts, applications, assets and boxes that the contract uses. There are two ways. The transaction has either the separate lists `Accounts`, `ForeignApps`, `ForeignAssets` and `Boxes`, or one access list, the field `Access`. It cannot have both. This choice belongs to the caller. A TealGo contract works with either, except for [three parameter types](#methods-that-need-the-separate-lists).

| Resource | Separate lists | Access list |
|---|---|---|
| References in one call | 8 together | 16 |
| Holding of an account | Comes with the account and the asset | One reference more |
| Local state of an account | Comes with the account and the application | One reference more, except that of the sender in the called application |
| Account of another application | Comes with the application | One reference more |
| Box, or an empty reference | 2,048 bytes to read and to write | The same |
| Always there | Sender, called application, its account | The same |

So an access list helps a call that uses many accounts or boxes. A call that uses every asset in every account can need more references than before. All calls of a group share what they name, in both ways. The numbers are those of consensus v41 to v43 and of AVM 14.

## Methods that need the separate lists

An argument of type `account`, `asset` or `application` is a position in one of the separate lists. With an access list these are empty, so the call fails with `invalid Accounts index 1` or a similar error. Only position 0 of an account or application works, which is the sender or the called application. The Go SDK refuses such a call before it is sent.

```go
//tealgo:method
func Pay_out(to account, amount uint64) { ... }   // separate lists only

//tealgo:method
func Pay_out(to address, amount uint64) { ... }   // both ways
```

Use `address` and `uint64` in a new contract. The type is part of the selector, so a change breaks callers that exist, and a [standard](TealGo.md#standards) can prescribe a type.

The build tells which methods need the separate lists. `foreignArrays` in the [manifest](BUILD.md#interface) names what they read. It is a hint and never fails a build.

```sh
jq -r '.routes[] | select(.foreignArrays) | "\(.signature // "bare"): \(.foreignArrays | join(", "))"' out/manifest.json
```

It also finds methods that read these lists themselves, such as `Group(txn.GroupIndex).Accounts[1]` or `NumAssets`. With a manual router it knows only the declared parameters.

A contract that calls another one has no such limit. An inner transaction always has the separate lists, so a [typed call](TealGo.md#typed-calls) to a method with an `account` works from a call with an access list.

A contract cannot read the access list.

## Tests

`WithAccess` in [tealtest](CLIENTS.md#contract-tests-in-go) finds the list. It simulates the call on the node and adds what the contract used.

```go
p, err := app.Params(user, "total", accounts)
if err != nil {
	t.Fatal(err)
}
if p, err = app.WithAccess(p); err != nil {
	t.Fatal(err)
}
result, err := app.Send(p)
```

- It works for methods, bare calls, creations and calls with a payment before them. References that you added stay.
- The state must be the one that the call will find. Make the list again if a call before it changes what the contract uses.
- If the contract refuses the call, the error is a `*tealtest.Failure` with the line. If the call needs more than 16 references, the error gives the number.
- For a group with several calls, make the list of each. It does not use that calls share their references.

## Clients

| Client | Access lists |
|---|---|
| Go SDK 2.14.0 | `UseAccess` in `AddMethodCallParams`, with `Holdings` and `Locals` |
| AlgoKit utils 9.2.3 for TypeScript | `accessReferences`. The automatic search for resources skips such a call, so list everything yourself |
| AlgoKit utils 4.2.3 for Python | None |

A simulation with `allow-unnamed-resources` finds the references in any language. Two traps:

- Give the simulated call an access list with at least one empty reference. Otherwise the node applies the rules of the separate lists and does not tell about the account of another application, holdings and local states.
- `extra-box-refs` is too high if the call writes boxes, because the node counts only the separate list of boxes there. Treat it as the most that you need, and simulate again without unnamed resources.

## Checked

[TestWithAccess](../tealtest/accesslist_test.go) runs the statements about contracts and tests on a private node under consensus v43 and with AVM 14.
