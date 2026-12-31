# Errors and repairs

## The build

A line such as `savings.go:42:9: E_TYPE: ...` has the place, an [identifier](../../../docs/INTRINSICS.md#diagnostics) and mostly the repair. These need more words:

| Message | Repair |
|---|---|
| `E_NAME: parameter account conflicts with another name`, also for a variable | `account`, `asset`, `application`, `app`, `pay`, `txn` and the names of built-in operations are taken. Write `who`, `id`, `token` or `appID` |
| `E_NAME: a function with a directive has a capital letter` | Write the name of the message, such as `Deposit`. Clients still call `deposit` |
| `E_NAME: Helper has a capital letter, but clients cannot call it` | `helper`, or a directive in front of it |
| `E_NAME: txn has fields and no functions` | `txn.Sender`, without parentheses. The same for `global` and `app` |
| `E_NAME: a shadows an enclosing variable` | Take another name, or `=` in place of `:=` |
| `E_TYPE: want bytes, got uint64` | `Itob(x)` for eight bytes, `Encode(x)` for the ARC-4 form of any value |
| `E_TYPE: want uint64, got uint8` | `uint64(x)`. The other way round `Narrow[uint8](x)` |
| `E_TYPE: operator + on uint8 and uint64` | Both sides need one type: `uint64(small) + n`. The same for two types with a name |
| `E_TYPE: want string, got bytes` | `string(b)`. Only a text in quotes fits both |
| `E_TYPE: cannot range over string` | `for i, c := range bytes(s)` |
| `E_TYPE: result is not used` | `_ = f()`, or use it |
| `E_FLOW: x is declared and not used` | Remove it, or write `_` in its place: `_, ok := f()`, `for range n` |
| `E_TYPE: bool cannot be stored` in `Global`, `Local` or their maps | `Global[uint64]` with 0 and 1. In a box bool is fine |
| `E_INNER: ambiguous fee` | `Fee: 0` in every literal of an inner transaction |
| `E_SCHEMA: a map needs an explicit global reservation` | `//tealgo:app global=U,B` with the highest number of integer and byte entries, all plain `Global` values included |
| `E_ROUTE: no approval route` | No function has a directive. There is no blank behind `//` in `//tealgo:method`, and `gofmt` keeps such a mistake as a comment |
| `E_ROUTE: entry Fact cannot be called` | A method cannot call a method. Put the common part into a private function |
| `E_FLOW: missing return` | Also after a `switch` or `if` that covers all cases: end with `panic("...")` |
| `E_READONLY` | A readonly method, or a function that it calls, writes or sends something |
| `E_SIZE` | Over 2,048 bytes of program for each page: `extra=1` to `extra=3` in the app directive. The creator pays 100,000 microAlgos of balance for each |
| `E_OUTPUT` | The directory after `-o` exists. Remove it or name another one |

Lines with `finding:` or `hint:` come from the [static checks](safety.md), with the repair. `note: MainNet and TestNet do not accept AVM 14 yet`: build with `-avm 13` for them.

Go tools report errors such as `undefined: Assert` in a contract. They do not know TealGo: keep contracts below `testdata/`.

## The node

In a test a refused call starts with the line of the contract, then comes the text of the node:

| Text of the node | Reason and repair |
|---|---|
| The text of an `Assert` | The contract refused. That is what the test should expect |
| `assert failed` at a read such as `balances[who]` | The entry does not exist. `GetOr` or `v, ok :=` if that is allowed |
| `- would result negative`, `overflowed` | Arithmetic does not wrap. Test the limit first, with a text |
| `invalid Box reference` | The call did not name the box. `app.Do`, or `app.WithAccess` |
| `balance 20000 below min 100000` | The account needs its minimum balance. Fund the application account with 100,000 and the [cost of each box](storage.md#balance-of-boxes). If it is the [receiver](payments.md#pay-somebody-who-does-not-call), let him collect |
| `overspend` | An account has less than it sends, often the application account without any funds |
| `group fee 0.0A too small (needs 1mA more)` | One more minimum fee: raise the number behind the account in `app.Do` |
| `asset 1005 missing from ...` | The account did not opt in to the asset |
| `has not opted in to app` | Local state before the opt-in |
| `store integer count 3 exceeds schema integer count 2` | Raise the reservation. An application that exists cannot change it |
| `dynamic cost budget exceeded` | More than 700 units, perhaps only on this AVM version: [budget](calls.md#budget) |
| `program version 14 greater than protocol supported version 13` | Build with `-avm 13` |
| `the group has no pay transaction for the argument payment` | The payment must stand directly before the call. Pass it as the argument of the method |
| `no method takes this call` | Another name or type, or an action such as opt-in that no [directive](language.md#entry-points) allows |
| `transaction already in ledger` | Two equal transactions. The helpers of `tealtest` add a note, your own do not |
