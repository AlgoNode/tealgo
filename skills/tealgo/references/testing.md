# Tests

To test a contract, write an ordinary Go test. The `tealtest` package compiles the contract, starts a private node and calls methods through the Go SDK. Test a successful call and at least one [refusal](#refusals) for each permission check.

The first test gets the node by itself, about 200 MB. [Setup](../../../docs/CLIENTS.md#setup) has other ways. The [starter project](../../../starter/savings_test.go) is a complete example.

If a test stops with "too old for AVM 14", the node has older prices. Do not change the contract. Run the command that the message names.

## Calls

```go
	node := tealtest.StartAVM(t, 13) // consensus v43 on the pinned node
	contract := tealtest.BuildWith(t, "testdata/savings.go", compiler.Options{AVM: 13, Vet: true})
	for _, f := range contract.Vet { // what tealgo vet says, also the hints
		t.Error(f)
	}
	owner, ann := node.Account(t, 10_000_000), node.Account(t, 10_000_000)
	app, err := node.Create(contract, owner, "create")
	if err != nil {
		t.Fatal(err)
	}
```

- `node.Create(contract, from, "create", args...)` calls the create function of that name.
- **`app.Do(from, fees, method, args...)`** calls a method and returns its result. It finds the boxes, assets, accounts and applications by itself. `fees` is the number of minimum fees: 1, and 1 more for each inner transaction.
- Results have the types of the SDK: `uint64`, `bool`, `string`, `[]byte`, `[]any` for a record or several results. An `address` is a `[]byte`. Compare with `held != uint64(5)`, not with `5`.
- Test the version you plan to deploy. The example uses AVM 13. `tealtest.Start(t)` and `tealtest.Build(t, path, nil)` are short for AVM 14, with the values of templates in place of nil.
- `app.Global(t, "owner")` and `app.Local(t, account, key)` read state.

## Payments and assets as arguments

A parameter of type `pay` or `axfer` takes a signed transaction:

```go
	gold, silver := node.Asset(t, admin, 1_000_000), node.Asset(t, admin, 1_000_000)
	node.Pay(t, app.Address(), 318_900) // itself, two assets, the box of the first provider
	if _, err := app.Do(admin, 3, "open", gold, silver); err != nil {
		t.Fatal(err)
	}
	node.Execute(t, node.Transfer(t, ann, ann.Address, gold, 0))        // ann opts in
	node.Execute(t, node.Transfer(t, admin, ann.Address, gold, 50_000)) // and gets some
	node.Execute(t, node.Transfer(t, ann, ann.Address, silver, 0))
	if _, err := app.Do(admin, 1, "join", node.Transfer(t, admin, app.Address(), gold, 100_000),
		node.Transfer(t, admin, app.Address(), silver, 100_000), 0); err != nil {
		t.Fatal(err)
	}
	out, err := app.Do(ann, 2, "swap", node.Transfer(t, ann, app.Address(), gold, 10_000), 1)
	if err != nil || node.Units(t, ann.Address, silver) != out {
		t.Fatal(out, err)
	}
```

For a payment use `node.Payment(t, from, to, amount)`. `node.Balance` and `node.Units` show what an account holds. The fee of a call lowers the balance of its sender too.

## Refusals

Test each `Assert`. A refused call returns a `*tealtest.Failure` with the message and the line of the contract:

```go
	refused := func(want string, err error) {
		t.Helper()
		var f *tealtest.Failure
		if !errors.As(err, &f) || f.Message != want {
			t.Errorf("want %q, got %v", want, err)
		}
	}
	_, err = app.Do(ann, 2, "withdraw", 600_001)
	refused("amount", err)
```

A failure without an `Assert`, such as a subtraction below zero, has the line and the text of the node. Try at least: another caller, zero, the highest value and one more, the same call twice, a payment to somebody else, a wrong asset.

## A state to start from

`node.Prepare` takes the place of `node.Create` and of all calls that would lead to a state:

```go
	app, err := node.Prepare(contract, owner, tealtest.State{Values: tealtest.Values{
		"owner":  owner.Address,
		"paused": 0,
		"balances": tealtest.Entries{
			{ann.Address, uint64(math.MaxUint64 - 5)},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
```

The names are the variables of the contract. No code of the contract has run, so set every value that `Create` would have written. `Local`, `Assets` and `Balance` are the other fields, see [the reference](../../../docs/CLIENTS.md#a-state-to-start-from). Use it for limits and rare states. Also test the way through real calls, because a prepared state can be one that the contract never reaches.

## Private functions

`BuildPrivate` gives private functions a method for the test. `Try` calls it and drops all changes:

```go
	contract := tealtest.BuildPrivate(t, "testdata/shares.go", compiler.Options{}, "share", "Row.take")
	app, err := node.Prepare(contract, ann, tealtest.State{})
	if err != nil {
		t.Fatal(err)
	}
	if part, err := app.Try(ann, 1, "private_share", 1_000, 25); err != nil || part != uint64(25) {
		t.Error(part, err)
	}
	row := []any{5, true, "a note"}
	if left, err := app.Try(ann, 1, "private_Row_take", row, 6); err == nil {
		t.Error("more than the row has:", left)
	}
```

Use `app.Do` in place of `Try` if the test needs what the function writes. Measure costs with the methods of the contract, never with such a build.

## Time

```go
	node.Until(t, open)
```

`node.Now(t)` is what the next call reads as `global.LatestTimestamp`. `node.Until` moves the time forward to a value, never back. `node.Round(t)` is the last round, and each group makes one block.

## Other actions

For opt-in, delete and so on take the parameters, change the action and send them. The empty name is a bare call:

```go
	p, err := app.Params(ann, "")
	if err != nil {
		t.Fatal(err)
	}
	p.OnComplete = types.OptInOC
	if _, err := app.Send(p); err != nil {
		t.Fatal(err)
	}
```

`app.WithAccess(p)` adds the boxes and other references. Two calls of your contract in one group are `tealtest.Add(&group, p)` for each and then `group.Execute` of the SDK, see [the reference](../../../docs/CLIENTS.md#reference).

## Costs

```go
	units, err := app.Cost(ann, 2, "withdraw", 100_000)
	if err != nil || units > 700 {
		t.Error(units, err)
	}
```

This is what the call would use now on the AVM version of the node, with all calls that it makes. The highest cost for any arguments is in the manifest: `jq '.routes[] | .signature, .resources' out/manifest.json`. It is a proven bound, or it says why there is none.
