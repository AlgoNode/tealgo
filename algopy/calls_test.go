package algopy

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
)

const other = `from algopy import *
import typing
class S(arc4.Struct):
    a: arc4.UInt64
class N(typing.NamedTuple):
    a: UInt64
class T(arc4.ARC4Client, typing.Protocol):
    @arc4.abimethod
    def told(self, a: arc4.UInt64) -> arc4.UInt64: ...
class C(ARC4Contract):
    @arc4.abimethod(create="require")
    def new(self, a: UInt64) -> UInt64:
        return a
    @arc4.abimethod
    def get(self, a: UInt64, p: gtxn.PaymentTransaction) -> String:
        return String()
    @arc4.abimethod(allow_actions=["OptIn", "CloseOut"])
    def both(self) -> None:
        pass
    @arc4.abimethod(allow_actions=["UpdateApplication"])
    def fresh(self) -> None:
        pass
    @arc4.baremethod(allow_actions=["DeleteApplication"])
    def leave(self) -> None:
        pass
class A(ARC4Contract):
    @arc4.abimethod
    def m(self, app: Application, a: UInt64, b: Bytes, s: S) -> None:
        pay = itxn.Payment(receiver=Txn.sender)
        `

// TestCallsRefused has the errors of calls that name a method, of events and
// of contracts inside of others, all with their place.
func TestCallsRefused(t *testing.T) {
	at := strings.Count(other, "\n") + 1
	for line, want := range map[string]string{
		`arc4.abi_call(C.get, a, pay, app_id=app)[1].fee`:                            "",
		`r, x = arc4.abi_call(C.get, a, pay, app_id=app)`:                            "",
		`arc4.abi_call(C.get, a, app_id=app)`:                                        "9: E_TYPE: want 2 arguments for the method, got 1",
		`arc4.abi_call(C.get, a, a, app_id=app)`:                                     "33: E_TYPE: want ",
		`arc4.abi_call(C.get, pay, pay, app_id=app)`:                                 "30: E_TYPE: want ",
		`arc4.abi_call(C.get, b, pay, app_id=app)`:                                   "30: E_TYPE: Bytes does not fit uint64",
		`arc4.abi_call(C.get, a, itxn.AssetFreeze(), app_id=app)`:                    "33: E_TYPE: ",
		`arc4.abi_call(C.get, a, Txn, app_id=app)`:                                   "33: ",
		`arc4.abi_call(C.get, a, pay)`:                                               "9: E_INNER: a call without app_id creates an application",
		`arc4.abi_call(C.get, a, pay, app_id=0)`:                                     "9: E_INNER: a call without app_id creates an application",
		`arc4.abi_call(C.both, app_id=app)`:                                          "9: E_ROUTE: both allows several actions",
		`arc4.abi_call(C.both, app_id=app, on_completion=OnCompleteAction.NoOp)`:     "57: E_ROUTE: both does not allow this action",
		`arc4.abi_call(C.fresh, app_id=app)`:                                         "9: E_INNER: an update needs",
		`arc4.abi_call(C.leave, app_id=app)`:                                         "23: E_UNSUPPORTED: a bare method",
		`arc4.abi_call(C.none, app_id=app)`:                                          "23: E_NAME: C has no method none",
		`arc4.abi_call(C, app_id=app)`:                                               "23: E_",
		`arc4.abi_call(b"x()void", app_id=app)`:                                      "23: E_TYPE: want a method of a contract",
		`arc4.abi_call("x(uint64", a, app_id=app)`:                                   `23: E_ABI: "x(uint64" is no signature`,
		`arc4.abi_call("x(uint64,int)void", a, a, app_id=app)`:                       `23: E_ABI: "int" is no type of a parameter`,
		`arc4.abi_call("x(uint9)void", a, app_id=app)`:                               `23: E_ABI: "uint9" is no type of a parameter`,
		`arc4.abi_call("x(uint64)asset", a, app_id=app)`:                             `23: E_ABI: "asset" is no type of a result`,
		`arc4.abi_call("9x", a, app_id=app)`:                                         `23: E_ABI: "9x" cannot be the name`,
		`arc4.abi_call("x(uint8)void", 256, app_id=app)`:                             "39: E_TYPE: 256 does not fit uint8",
		`arc4.abi_call("x(string)void", b, app_id=app)`:                              "40: E_TYPE: Bytes does not fit string",
		`arc4.abi_call("x(uint32)void", s.a, app_id=app)`:                            "40: E_TYPE: ",
		`arc4.abi_call[UInt64]("x(uint64)string", a, app_id=app)`:                    "31: E_TYPE: the method returns string, not uint64",
		`arc4.abi_call[UInt64]("x(uint64)void", a, app_id=app)`:                      "31: E_TYPE: x returns nothing",
		`arc4.abi_call[UInt64](T.told, 1, app_id=app)`:                               "31: E_TYPE: the method tells the type of the result already",
		`arc4.abi_call(T.told, 1, a=1, app_id=app)`:                                  "34: E_TYPE: there is no parameter a",
		`arc4.abi_call(T.told, 1, app_id=app, app_id=app)`:                           "46: E_TYPE: app_id is given twice",
		`arc4.abi_call(T.told, *(1,), app_id=app)`:                                   "31: E_TYPE: arguments cannot come from a sequence",
		`arc4.abi_call(T.told, arc4.abi_call(T.told, 1, app_id=app)[0], app_id=app)`: "9: E_INNER: the parameters of an inner transaction send another one",
		`itxn.abi_call(T.told, 1, app_id=app).result`:                                "9: E_",
		`arc4.arc4_create(C, 1)`:                                                     "",
		`x = arc4.arc4_create(C, 1).created_app`:                                     "",
		`x = arc4.arc4_create(C.new, 1)`:                                             "13: E_",
		`arc4.arc4_create(C)`:                                                        "9: E_TYPE: want 1 arguments for the method, got 0",
		`arc4.arc4_create(C.get, 1, pay)`:                                            "26: E_ROUTE: get cannot create an application",
		`arc4.arc4_create(C, 1, app_id=app)`:                                         "32: E_TYPE: there is no parameter app_id",
		`arc4.arc4_create(T, 1)`:                                                     "26: E_TYPE: ",
		`arc4.arc4_create("new(uint64)uint64", 1)`:                                   "26: E_TYPE: want a method of a contract",
		`arc4.arc4_create(C, 1, compiled=a)`:                                         "41: E_TYPE: want a CompiledContract, got UInt64",
		`arc4.arc4_create(A)`:                                                        "9: E_CYCLE: the programs of A would contain themselves",
		`arc4.arc4_update(C, app_id=app)`:                                            "",
		`arc4.arc4_update(C)`:                                                        "9: E_TYPE: the argument app_id is missing",
		`arc4.arc4_update(A, app_id=app)`:                                            "26: E_ROUTE: A has 0 methods that update an application",
		`compile_contract(T)`:                                                        "9: E_TYPE: want the class of a contract",
		`compile_contract(C, global_uints=b)`:                                        "42: E_TYPE: want UInt64 or int, got Bytes",
		`p, q, r, last = compile_contract(C).approval_program`:                       "",
		`p, q = compile_contract(C).clear_state_program`:                             "9: E_TYPE: ",
		`log(compile_contract(C).approval_program[4])`:                               "13: E_",
		`x = compile_contract(C)._replace(approval_program=(b, b))`:                  "59: E_TYPE: ",
		`compile_contract(C, pages=1)`:                                               "29: E_TYPE: there is no parameter pages",
		`arc4.emit(s)`:                                                               "",
		`arc4.emit("X", a, s)`:                                                       "",
		`arc4.emit("X")`:                                                             "9: E_ABI: an event needs at least one value",
		`arc4.emit("X()")`:                                                           "9: E_ABI: an event needs at least one value",
		`arc4.emit("X(uint64)", a, a)`:                                               "9: E_TYPE: want 1 arguments",
		`arc4.emit("X(uint64)void", a)`:                                              "19: E_ABI: an event has no result",
		`arc4.emit("X(asset)", a)`:                                                   `19: E_ABI: "asset" is no type of a parameter`,
		`arc4.emit("X-Y", a)`:                                                        `19: E_ABI: "X-Y" cannot be the name`,
		`arc4.emit(s, a)`:                                                            "22: E_TYPE: a Struct has all values of the event",
		`arc4.emit(N(a))`:                                                            "19: E_TYPE: an event is a Struct",
		`arc4.emit("X", pay)`:                                                        "24: E_TYPE: ",
		`arc4.emit("X(uint8)", -1)`:                                                  "31: E_TYPE: -1 does not fit uint8",
		`arc4.abi_call(app_id=app)`:                                                  "9: E_TYPE: the method is missing",
		`arc4.abi_call("x(((uint64),bool[2],byte[0])void", a, app_id=app)`:           `23: E_ABI: "x(((uint64),bool[2],byte[0])void" is no signature`,
		`arc4.abi_call("x((int,bool))void", a, app_id=app)`:                          `23: E_ABI: "(int,bool)" is no type of a parameter`,
		`arc4.abi_call("x(int[])void", a, app_id=app)`:                               `23: E_ABI: "int[]" is no type of a parameter`,
		`arc4.abi_call("x(bool[70000])void", a, app_id=app)`:                         `23: E_ABI: "bool[70000]" is no type of a parameter`,
		`arc4.abi_call("x(ufixed64x200)void", a, app_id=app)`:                        `23: E_ABI: "ufixed64x200" is no type of a parameter`,
		`arc4.abi_call("x(string)void", 5, app_id=app)`:                              "40: E_TYPE: int does not fit string",
		`arc4.abi_call("x(byte[3])void", b"ab", app_id=app)`:                         "41: E_TYPE: bytes does not fit byte[3]",
		`arc4.abi_call("x(bool)void", 1, app_id=app)`:                                "38: E_TYPE: int does not fit bool",
		`arc4.abi_call("x((uint64,bool))void", (1, 2, 3), app_id=app)`:               "47: E_TYPE: tuple[int, int, int] does not fit (uint64,bool)",
		`arc4.abi_call(C.get, a, pay, app_id=app, on_completion=a)`:                  "64: E_TYPE: want an OnCompleteAction, got UInt64",
		`arc4.arc4_create(C, 1, on_completion=OnCompleteAction.UpdateApplication)`:   "46: E_ROUTE: new does not allow this action",
		`arc4.arc4_signature(C)`:                                                     "29: E_TYPE: want a method of a contract, or its signature",
		`arc4.emit()`:                                                                "9: E_TYPE: want an event and its values",
		`arc4.emit(5)`:                                                               "19: E_TYPE: an event is a Struct",
	} {
		if strings.HasPrefix(want, "9: ") || len(want) > 2 && want[2] == ':' {
			want = "a.py:" + strconv.Itoa(at) + ":" + want
		}
		if _, got := build(t, other+line+"\n", compiler.Options{}); want == "" && got != "" || !strings.Contains(got, want) {
			t.Errorf("%s\ngot  %s\nwant %s", line, got, want)
		}
	}
}

// TestClientsRefused has the errors of classes that only describe a contract.
func TestClientsRefused(t *testing.T) {
	for body, want := range map[string]string{
		"    @arc4.abimethod\n    def f(self, a: UInt64) -> UInt64: ...":      "",
		"    @arc4.abimethod\n    def f(self, a: UInt64) -> UInt64: return a": "a.py:5:5: E_TYPE: a client has only methods without a body",
		"    @subroutine\n    def f(self, a: UInt64) -> UInt64: ...":          "a.py:5:5: E_TYPE: a client has only methods without a body",
		"    def f(self, a: UInt64) -> UInt64: ...":                           "a.py:4:5: E_TYPE: a client has only methods without a body",
		"    @arc4.baremethod\n    def f(self) -> None: ...":                  "a.py:5:5: E_TYPE: a client has only methods without a body",
	} {
		text := "from algopy import *\nimport typing\nclass T(arc4.ARC4Client, typing.Protocol):\n" + body + "\nclass A(ARC4Contract):\n    pass\n"
		if _, got := build(t, text, compiler.Options{}); want == "" && got != "" || !strings.Contains(got, want) {
			t.Errorf("%s\ngot  %s\nwant %s", body, got, want)
		}
	}
}

// TestTransactionsRefused has the errors of transactions of the group and of
// inner transactions.
func TestTransactionsRefused(t *testing.T) {
	at := strings.Count(other, "\n") + 1
	for line, want := range map[string]string{
		`gtxn.PaymentTransaction(16)`:                                    "33: E_TYPE: a group has 16 places",
		`gtxn.PaymentTransaction(b)`:                                     "33: E_TYPE: ",
		`log(gtxn.PaymentTransaction(0).none)`:                           "13: E_",
		`log(gtxn.PaymentTransaction(0).app_args(0))`:                    "13: E_",
		`gtxn.PaymentTransaction(0).fee = a`:                             "9: E_",
		`log(gtxn.Transaction(a).app_args(1), gtxn.Transaction(a).note)`: "",
		`itxn.Payment()`:                                                 "9: E_TYPE: the argument receiver is missing",
		`itxn.Payment(receiver=Txn.sender, sum=1)`:                       "43: E_TYPE: ",
		`itxn.Payment(receiver=a)`:                                       "31: E_TYPE: ",
		`itxn.Payment(Txn.sender)`:                                       "22: E_TYPE: too many arguments",
		`x = pay`:                                                        "13: E_TYPE: the parameters of an inner transaction need .copy()",
		`x = y = pay.copy()`:                                             "17: E_UNSUPPORTED: an inner transaction cannot have several names",
		`self.x = pay.copy()`:                                            "9: E_TYPE: an inner transaction can only be the value of a variable",
		`x = (pay, a)`:                                                   "14: E_TYPE: the parameters of an inner transaction need .copy()",
		`x = pay.copy() if a else pay.copy()`:                            "13: E_TYPE: a choice between",
		`x = (pay.submit(), a) + (a, a)`:                                 "13: E_TYPE: an inner transaction is no operand",
		"x, y = itxn.submit_txns(pay, pay)\n        x, y = y, x":         "16: E_UNSUPPORTED: inner transactions cannot change places",
		"x = pay.copy()\n        x, pay = pay.copy(), x.copy()":          "18: E_UNSUPPORTED: inner transactions cannot change places",
		`log(pay)`:                 "13: E_TYPE: ",
		`pay.none()`:               "9: E_",
		`pay.submit().set(fee=1)`:  "9: E_",
		`pay.copy().set(fee=1)`:    "9: E_TYPE: only a variable can keep new parameters",
		`itxn.submit_txns()`:       "9: E_INNER: a group has 1 to 16 transactions",
		`itxn.submit_txns(pay, a)`: "31: E_TYPE: want the parameters of an inner transaction, got UInt64",
		`itxn.submit_txns(` + strings.Repeat("pay, ", 16) + `pay)`:                                                       "9: E_INNER: a group has 1 to 16 transactions",
		`x, y = itxn.submit_txns(pay)`:                                                                                   "9: E_TYPE: ",
		`x = itxn.submit_txns(pay, pay)[2]`:                                                                              "13: E_TYPE: the index is out of range",
		`itxn.Payment(receiver=Txn.sender, amount=pay.submit().amount).submit()`:                                         "9: E_INNER: the parameters of an inner transaction send another one",
		"x = itxn.ApplicationCall(app_id=app).submit()\n        pay.submit()\n        log(x.logs(0))":                    "13: E_",
		"x = itxn.ApplicationCall(app_id=app).submit()\n        pay.submit()\n        log(x.last_log)":                   "",
		"x = pay.submit()\n        if a:\n            x = itxn.submit_txns(pay, pay)[1]\n        log(x.amount)":          "",
		`itxn.ApplicationCall(app_id=app, app_args=(pay,))`:                                                              "51: E_TYPE: itxn.Payment cannot be an argument of a call",
		`itxn.ApplicationCall(app_id=app, app_args=(` + strings.Repeat("a, ", 17) + `))`:                                 "51: E_INNER: app_args takes at most 16 values",
		"c = itxn.abi_call(\"x(pay)void\", pay, app_id=app)\n        itxn.submit_txns(c, pay)":                           "26: E_UNSUPPORTED: a call with transactions as arguments can only be submitted alone",
		"c = itxn.abi_call(\"x(pay)void\", pay, app_id=app)\n        d = c.copy()":                                       "13: E_UNSUPPORTED: a call with transactions as arguments can only be submitted alone",
		"c = itxn.abi_call(\"x(pay)void\", pay, app_id=app)\n        c.stage()":                                          "9: E_UNSUPPORTED: a call with transactions as arguments can only be submitted alone",
		"c = itxn.abi_call(\"x(pay)void\", pay.copy(), app_id=app)":                                                      "41: E_UNSUPPORTED: give these parameters to a variable first",
		"c = itxn.abi_call(\"x(pay)void\", pay, app_id=app)\n        c = itxn.abi_call(\"x(pay)void\", pay, app_id=app)": "13: E_UNSUPPORTED: a call with transactions as arguments needs a variable of its own",
		"c = itxn.abi_call(\"x(pay)void\", pay, app_id=app)\n        log(c.submit().fee)":                                "",
		`itxn.ApplicationCall(app_id=app, app_args=b).submit()`:                                                          "51: E_TYPE: want tuple[object, ...], got Bytes",
		`log(pay.submit().logs(0))`:                                                                                      "13: E_UNSUPPORTED: itxn.PaymentInnerTransaction.logs is not supported yet",
		`pay = itxn.AssetFreeze(freeze_asset=a, freeze_account=Txn.sender, frozen=True)`:                                 "15: E_TYPE: want itxn.Payment, got itxn.AssetFreeze",
		`return pay.submit()`: "9: E_TYPE: want a result of type None, got itxn.PaymentInnerTransaction",
	} {
		if place, _, ok := strings.Cut(want, ":"); ok && place != "" {
			want = "a.py:" + strconv.Itoa(at+strings.Count(line, "\n")) + ":" + want
		}
		if _, got := build(t, other+line+"\n", compiler.Options{}); want == "" && got != "" || !strings.Contains(got, want) {
			t.Errorf("%s\ngot  %s\nwant %s", line, got, want)
		}
	}
}

// TestDescribed compares docstrings and actions of methods with what PuyaPy
// writes into ARC-56.
func TestDescribed(t *testing.T) {
	const head = "from algopy import *\nclass C(ARC4Contract):\n    @arc4.abimethod(%s)\n    def a(self) -> None:\n        \"\"\"%s\"\"\"\n"
	for doc, want := range map[string]string{
		"One": "One",
		"\n        One\n        two\n        three\n          four\n\n        five\n        six\n\n\n        seven\n        ": "One\ntwo three   four\nfive six\nseven",
		"One\n           two\n        three\n        :returns: x\n        ":                                                   "One\ntwo three",
		"One\n\n        two\n        three": "One\ntwo three",
		"One\n        two\n\n        Returns\n        -------\n        X\n            all\n        ": "One\ntwo",
	} {
		all, failure := build(t, fmt.Sprintf(head, `create="allow", allow_actions=["CloseOut", "OptIn", "UpdateApplication", "NoOp"]`, doc), compiler.Options{})
		if failure != "" {
			t.Fatal(failure)
		}
		var got struct {
			Methods []struct {
				Desc    string
				Actions struct{ Create, Call []string }
			}
		}
		if err := json.Unmarshal(all[0].Files["contract.arc56.json"], &got); err != nil {
			t.Fatal(err)
		}
		if m := got.Methods[0]; m.Desc != want || strings.Join(m.Actions.Create, " ") != "NoOp OptIn" && strings.Join(m.Actions.Create, " ") != "OptIn NoOp" || len(m.Actions.Call) != 4 {
			t.Errorf("%q: %q, want %q, actions %v", doc, m.Desc, want, m.Actions)
		}
	}
	if _, got := build(t, fmt.Sprintf(head, `create="require", allow_actions=["CloseOut"]`, "x"), compiler.Options{}); !strings.Contains(got, "a.py:3:6: E_ROUTE: a call that creates") {
		t.Error(got)
	}
}

// TestPackedIndex passes resources by their place behind the 14th argument.
// PuyaPy gives such a place a length in front there, and its own method
// refuses that, so the ledger tests cannot compare it.
func TestPackedIndex(t *testing.T) {
	all, failure := build(t, `from algopy import *
class A(ARC4Contract):
    @arc4.abimethod
    def m(self, x: Application, c: Asset, n: UInt64) -> None:
        arc4.abi_call(Many.many, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, Txn.sender, n, c, app_id=x)
class Many(ARC4Contract):
    @arc4.abimethod(resource_encoding="index")
    def many(self, a: UInt64, b: UInt64, c: UInt64, d: UInt64, e: UInt64, f: UInt64, g: UInt64, h: UInt64, i: UInt64, j: UInt64, k: UInt64, l: UInt64, m: UInt64, n: UInt64, who: Account, o: UInt64, coin: Asset) -> None:
        assert who.balance > coin.total
`, compiler.Options{})
	if failure != "" {
		t.Fatal(failure)
	}
	const want = "\npushbytes 0x01\nswap\nitob\nconcat\npushbytes 0x00\nconcat\nitxn_begin\n"
	if text := string(all[0].Files["approval.teal"]); !strings.Contains(text, want) {
		t.Errorf("no %q in\n%s", want, text)
	}
}
