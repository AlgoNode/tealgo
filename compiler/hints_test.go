package compiler

import (
	"strings"
	"testing"
)

const hinted = `//tealgo:app global=2,0 local=1,0 extra=3
package p
type Point struct { X, Y uint64; On bool }
type Row struct { Who address; N uint64; Small uint16; P Point }
var total = Global[uint64]("t")
var small = BoxMap[uint64, uint16]("s")
var credit = Local[uint64]("c")
var funds = BoxMap[address, uint64]("f")
var table = BoxMap[uint64, Row]("r")
const limit = 5
func next(n uint64) uint64 { Log(Itob(n)); return n / 2 }
//tealgo:method
func Run(x, y uint64, on bool, who address, data bytes, text string, row Row, p Point, xs []uint64, u8 uint8, u16 uint16, u32 uint32, w uint256, f ufixed64x2) {
%s
}
//tealgo:clear
func Clear() bool { return true }
`

// Mistakes of a Go programmer. The message says why and names the form to use,
// and where there is one, that form compiles.
func TestHints(t *testing.T) {
	list := []struct{ at, body, reason, right string }{
		{"account", "account := x", "E_NAME: account conflicts with another name: account is the built-in type of a method input, choose a longer name", "payer := x; _ = payer"},
		{"asset", "asset := x", "E_NAME: asset conflicts with another name: asset is the built-in type of a method input, choose a longer name", ""},
		{"app", "app := x", "E_NAME: app conflicts with another name: app is built in, as in app.Address", ""},
		{"bytes", "bytes := data", "E_NAME: bytes conflicts with another name: bytes is a built-in type, choose a longer name", ""},
		{"limit", "limit := x", "E_NAME: limit conflicts with another name: it is a constant, declared on line 10", ""},
		{"next", "next := x", "E_NAME: next conflicts with another name: it is a function, declared on line 11", ""},
		{"Point", "Point := x", "E_NAME: Point conflicts with another name: it is a type, declared on line 3", ""},
		{"total", "total := x", "E_NAME: total conflicts with another name: it is in storage, assign to it with =", "total = x"},
		{"x := 1", "if on { x := 1; y = x }", "E_NAME: x shadows an enclosing variable: take another name, or assign to that one with =", "if on { x = 1; y = x }"},
		{"xs", "xs := x", "E_NAME: no new variable on the left of :=, assign with =", ""},
		{"true", "true := x", "E_NAME: true conflicts with another name: true is a word of Go", ""},
		{"Accounts", "who = txn.Accounts(1)", "E_NAME: txn has fields and no functions: write txn.Accounts[1]", "who = txn.Accounts[1]"},
		{"Assets", "x = txn.Assets", "E_TYPE: Assets needs an index", "x = txn.Assets[0]"},
		{"Note", "data = txn.Note()", "E_NAME: txn has fields and no functions: write txn.Note", "data = txn.Note"},
		{"RekeyTo", "who = txn.RekeyTo()", "E_NAME: txn has fields and no functions: write txn.RekeyTo", "who = txn.RekeyTo"},
		{"Arg", "data = txn.Arg(x + 1)", "E_NAME: txn has fields and no functions: write txn.ApplicationArgs[x + 1]", "data = txn.ApplicationArgs[x + 1]"},
		{"Arg", "data = Arg(1)", "E_NAME: Arg is no function: write txn.ApplicationArgs[1]", "data = txn.ApplicationArgs[1]"},
		{"Nope", "x = txn.Nope()", "E_NAME: txn has no field Nope", ""},
		{"sha256", "data = sha256(data)", "E_NAME: sha256 is not declared: write Hash(sha256, b)", "data = Hash(sha256, data)"},
		{"Keccak256", "data = Keccak256(data)", "E_NAME: Keccak256 is not declared: write Hash(keccak256, b)", "data = Hash(keccak256, data)"},
		{"sha256.", "data = sha256.Sum256(data)", "E_NAME: sha256 is not declared: write Hash(sha256, b)", "data = Hash(sha256, data)"},
		{"ZeroAddress", "who = global.ZeroAddress", "E_NAME: global has no field ZeroAddress: write Zero()", "who = Zero()"},
		{"Global", "x = Global(MinTxnFee)", "E_NAME: Global is no function: write global.MinTxnFee", "x = global.MinTxnFee"},
		{"Id", "x = app.Id", "E_NAME: app has no field Id: write ID", "x = app.ID"},
		{"Balance", "x = app.Balance()", "E_NAME: app has no field Balance: write Balance(app.Address)", "x = Balance(app.Address)"},
		{"Pay(", "itxn.Pay(who, 5)", "E_NAME: unknown operation itxn.Pay: itxn.Submit(itxn.Payment{...}) sends a transaction", "itxn.Submit(itxn.Payment{Receiver: who, Amount: 5, Fee: 0})"},
		{"Fee", "x = itxn.Fee()", "E_NAME: unknown operation itxn.Fee: write InnerField(Fee) for a field of the last inner transaction", ""},
		{"Arg", "data = Group(0).Arg(1)", "E_TYPE: a transaction has fields and no methods: write Group(i).ApplicationArgs[n]", "data = Group(0).ApplicationArgs[1]"},
		{"Sender", "who = Group(0).Sender()", "E_TYPE: a transaction has fields and no methods: write Group(i).Sender without ()", "who = Group(0).Sender"},
		{"Arg", "g := Group(0); data = g.Arg(1)", "E_TYPE: a transaction has fields and no methods: write g.ApplicationArgs[n]", "g := Group(0); data = g.ApplicationArgs[1]"},
		{"Nope", "who = Group(0).Nope()", "E_TYPE: a transaction has no field Nope", ""},
		{"receiver", "who = Group(0).receiver", "E_TYPE: receiver is not a field of this operation: write Receiver", "who = Group(0).Receiver"},
		{"0", "x = x / 0", "E_TYPE: division by zero", "x = x / 2"},
		{"256", "w = w << 256", "E_TYPE: uint256 has 256 bits, so nothing is left after this shift", "w = w << 7"},
		{"+", "f = f + f", "E_TYPE: operator + is not defined on ufixed64x2: calculate with Scaled(x), and FromScaled[ufixed64x2](n) takes the result back", "f = FromScaled[ufixed64x2](Scaled(f) + Scaled(f))"},
		{"x)", "u8 = uint8(x)", "E_TYPE: uint8(x) does not change the width of a uint64, write Narrow[uint8](x), which fails if the value does not fit", "u8 = Narrow[uint8](x)"},
		{"x)", "w = uint256(x)", "E_TYPE: uint256(x) does not change the width of a uint64, write Narrow[uint256](x), which adds the zeros in front", "w = Narrow[uint256](x)"},
		{"+ u8", "x = x + u8", "E_TYPE: operator + on uint64 and uint8, convert the uint8 with uint64(...)", "x = x + uint64(u8)"},
		{"u8 =", "u8 = x", "E_TYPE: u8 is uint8, not uint64, convert it with Narrow[uint8](...), which fails if the value does not fit", "u8 = Narrow[uint8](x)"},
		{"x =", "x = u8", "E_TYPE: x is uint64, not uint8, convert it with uint64(...)", "x = uint64(u8)"},
		{"+ x", "data = data + x", "E_TYPE: operator + on bytes and uint64, convert the uint64 with Itob(...)", "data = data + Itob(x)"},
		{"data =", "data = text", "E_TYPE: data is bytes, not string, convert it with bytes(...)", "data = bytes(text)"},
		{"text =", "text = data", "E_TYPE: text is string, not bytes, convert it with string(...)", "text = string(data)"},
		{"who =", "who = data", "E_TYPE: who is address, not bytes, convert it with AsAddress(...), or write Zero() for no address", "who = AsAddress(data)"},
		{`== ""`, `on = who == ""`, "E_TYPE: operator == on address and bytes, convert the bytes with AsAddress(...), or write Zero() for no address", "on = who == Zero()"},
		{"x {", "if x { y = 1 }", "E_TYPE: want bool, got uint64, compare it as in x != 0", "if x != 0 { y = 1 }"},
		{"== xs", "on = xs == xs", "E_TYPE: operator == is not defined on []uint64, as in Go: compare the bytes, as in Encode(x) == Encode(y)", "on = Encode(xs) == Encode(xs)"},
		{"total)", "delete(total)", "E_TYPE: delete takes a map and a key: write total.Delete()", "total.Delete()"},
		{"credit)", "delete(credit)", "E_TYPE: delete takes a map and a key: write delete(credit, who)", "delete(credit, who)"},
		{"funds[", "delete(funds[who])", "E_TYPE: delete takes a map and a key: write delete(funds, k)", "delete(funds, who)"},
		{"int ", "var n int = 5", "E_NAME: unknown type int: numbers have no sign, use uint64", "var n uint64 = 5; _ = n"},
		{"-1", "x = -1", "E_SYNTAX: unary - is not supported: numbers have no sign, write y - x", ""},
		{"nil", "on = data == nil", `E_TYPE: nil is not a value: there are no pointers and no errors to compare. Empty values are "", Zero() and arrays with len(xs) == 0`, `on = data == ""`},
		{"fmt", "fmt.Println(x)", "E_NAME: fmt is not declared: the only output is Log(b) with bytes, or Emit(e) with a record", "Log(Itob(x))"},
		{"msg", "who = msg.sender", "E_NAME: msg is not declared: write txn.Sender for the caller, and take a payment as a parameter of type pay", "who = txn.Sender"},
		{"require", `require(on, "no")`, `E_NAME: require is not declared: write Assert(ok, "message")`, `Assert(on, "no")`},
		{"time", "x = time.Now()", "E_NAME: time is not declared: write global.LatestTimestamp for the time of the last block in seconds", "x = global.LatestTimestamp"},
		{"Transfer", "Transfer(who, 5)", "E_NAME: Transfer is not declared: itxn.Submit(itxn.Payment{...}) or itxn.Submit(itxn.AssetTransfer{...}) sends", ""},
		{"cap", "x = cap(xs)", "E_NAME: cap is not declared: an array has no capacity, write len(xs) for its length", "x = len(xs)"},
		{"Concat", "data = Concat(data, data)", "E_NAME: Concat is not declared: write x + y", "data = data + data"},
		{"strings", `on = strings.HasPrefix(data, "a")`, "E_NAME: strings is not declared: write Contains(b, part), HasPrefix(b, part), HasSuffix(b, part) or Join(parts, by)", `on = HasPrefix(data, "a")`},
		{"Max", "x = Max(x, y)", "E_NAME: Max is not declared: write max", "x = max(x, y)"},
		{"LatestTimestamp", "x = LatestTimestamp()", "E_NAME: LatestTimestamp is not declared: write global.LatestTimestamp", "x = global.LatestTimestamp"},
		{"wrong", "wrong(x)", "E_NAME: wrong is not declared", ""},
		{"Now", "x = Now()", "E_NAME: Now is no function: write global.LatestTimestamp", "x = global.LatestTimestamp"},
		{"next", "_ = next", "E_TYPE: next is not a value, call it as in next(...)", "_ = next(1)"},
		{"map[", "m := map[uint64]uint64{}", `E_SYNTAX: unsupported type: maps are in storage only, as in var funds = BoxMap[address, uint64]("f")`, ""},
		{"[]uint64,", "xs = make([]uint64, 5)", "E_SYNTAX: unsupported expression: this is a type and no value, []T{} is an empty array", "xs = []uint64{}"},
		{"func(", "f := func(a uint64) uint64 { return a }", "E_SYNTAX: unsupported expression: there are no function values, declare the function outside of this one", ""},
		{"go", "go next(1)", "E_SYNTAX: unsupported statement: a program has one thread, there are no goroutines and channels", ""},
		{"defer", "defer next(1)", "E_SYNTAX: unsupported statement: there is no defer, call the function before each return. A failure undoes everything by itself", ""},
		{"1 + 1", "1 + 1", "E_SYNTAX: expression is not a statement", ""},
		{"itxn", "itxn.Payment{Receiver: who, Amount: 5}", "E_SYNTAX: expression is not a statement: itxn.Submit(...) sends it", ""},
		{"append", "append(xs, 1)", "E_TYPE: result is not used; assign it to _, or keep the longer array with xs = append(xs, v)", "xs = append(xs, 1)"},
		{"Len", "x = xs.Len()", "E_TYPE: []uint64 has no method Len: write len(x)", "x = len(xs)"},
		{"push", "xs.push(1)", "E_TYPE: []uint64 has no method push: write xs = append(xs, v)", "xs = append(xs, 1)"},
		{"n = 5", "row.n = 5", "E_TYPE: Row has no field n: write N", "row.N = 5"},
		{"Nope", "x = p.Nope", "E_TYPE: Point has no field Nope: it has X, Y, On", "x = p.X"},
		{"Z:", "p = Point{X: x, Z: y}", "E_TYPE: Point has no such field: it has X, Y, On", "p = Point{X: x, Y: y}"},
		{"get", "x, on = funds.get(who)", "E_TYPE: funds has no method get: write Get", "x, on = funds.Get(who)"},
		{"Has", "on = funds.Has(who)", "E_TYPE: funds has no method Has: write Exists", "on = funds.Exists(who)"},
		{"Add", "total.Add(1)", "E_TYPE: total has no method Add: write the new value with Set, or x += y", "total += 1"},
		{"Len", "x = funds.Len()", "E_TYPE: funds has no method Len: a program cannot count the entries of a map", ""},
		{"x =", "x = funds.Get(who)", "E_TYPE: 1 names for 2 values, write _ for each one that is not needed", "x, _ = funds.Get(who)"},
		{"table[x]", "table[x].N, y = 1, 2", "E_TYPE: table[k] gives a copy of what is stored: read it into a variable, change that and write it back, or name the part with Part", "table.Part(x).N, y = 1, 2"},
		{"MinBalance", "x = MinBalance", "E_TYPE: MinBalance is not a value: it is a function, as in MinBalance(who), and a field, as in global.MinBalance", ""},
		{"text {", "for _, v := range text { y += uint64(v) }", "E_TYPE: cannot range over string: its characters are not its bytes, write range bytes(x) for the bytes", "for _, v := range bytes(text) { y += uint64(v) }"},
		{"{1, 2", "row = Row{P: {1, 2, on}}", "E_SYNTAX: only the elements of an array literal can leave out their type, as in []T{{...}}, write it here", "row = Row{P: Point{1, 2, on}}; ps := []Point{{1, 2, on}}; _ = ps"},
		{"table", "table.Must(x).N = 1", "E_TYPE: table is in storage and this is a copy: compute the new value and write it with Set, or name the part with Part", "table.Part(x).N = 1"},
	}
	wrong := make([]struct{ at, body, reason string }, len(list))
	for i, tc := range list {
		wrong[i] = struct{ at, body, reason string }{tc.at, tc.body, tc.reason}
		if tc.right != "" {
			if _, err := Build("p.go", []byte(strings.Replace(hinted, "%s", tc.right, 1))); err != nil {
				t.Errorf("%s\n%v", tc.right, err)
			}
		}
	}
	refusals(t, wrong, func(body string) string { return strings.Replace(hinted, "%s", body, 1) })
}

// The same in a declaration of the contract.
func TestHintsInDeclarations(t *testing.T) {
	refusals(t, []struct{ at, body, reason string }{
		{"asset", "func other(asset uint64) {}", "E_NAME: parameter asset conflicts with another name: asset is the built-in type of a method input, choose a longer name"},
		{"total", "func other(total uint64) {}", "E_NAME: parameter total conflicts with another name: it is a value in storage, declared on line 5"},
		{"app", "func other() (app uint64) { return 1 }", "E_NAME: result app conflicts with another name: app is built in, as in app.Address"},
		{"next", "func other[next any](x next) {}", "E_NAME: type parameter next conflicts with another name: it is a function, declared on line 11"},
		{"asset", "const asset = 5", "E_NAME: asset cannot be declared: asset is the built-in type of a method input, choose a longer name"},
		{"funds", "func funds() {}", "E_NAME: funds is already declared: it is a value in storage, declared on line 8"},
		{"int", "func other(a int) {}", "E_NAME: unknown type int: numbers have no sign, use uint64"},
		{"point", "func other(a point) {}", "E_NAME: unknown type point: write Point"},
		{"counter", "var counter uint64", "E_SYNTAX: package variables can only declare storage descriptors, as in var total = Global[uint64](\"total\") or var funds = BoxMap[address, uint64](\"f\")"},
		{"5", "var counter = 5", "E_SYNTAX: package variables can only declare storage descriptors, as in var total = Global[uint64](\"total\") or var funds = BoxMap[address, uint64](\"f\")"},
		{"uint16", "var flags = Global[uint16](\"a\")", "E_TYPE: uint16 cannot be stored: a value in state is a uint64 or bytes, use uint64"},
		{"Point", "var flags = Global[Point](\"a\")", "E_TYPE: Point cannot be stored: a value in state is a uint64 or bytes, use a box or keep Encode(x) as bytes"},
		{"a\n", "const a uint64 = 5\nconst b uint8 = a\n", "E_TYPE: want uint8, got uint64, convert it with uint8(...)"},
	}, func(top string) string {
		return strings.Replace(strings.Replace(hinted, "%s", "", 1), "//tealgo:method", top+"\n//tealgo:method", 1)
	})
}
