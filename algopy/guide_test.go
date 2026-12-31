package algopy

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
)

// TestGuide builds what docs/PYTHON.md says about refused forms: the left one
// must be refused with its message, the right one must build.
func TestGuide(t *testing.T) {
	guide, err := os.ReadFile("../docs/PYTHON.md")
	if err != nil {
		t.Fatal(err)
	}
	_, table, _ := strings.Cut(string(guide), "\n| Refused | Write |")
	table, _, _ = strings.Cut(table, "\n\n")
	// What each form needs around it: the lines before it in a method, and
	// what the contract has besides. The key is the refused form.
	around := map[string]struct{ message, before, after string }{
		"rows = self.rows.value.copy()":     {"4096", "", "return i"},
		"self.flags.value.append(True)":     {"an array of bool in a box cannot change its length", "", "return UInt64(0)"},
		"a[i] = i = v":                      {"order of the targets", "a: FixedArray[UInt64, typing.Literal[3]] = FixedArray((UInt64(0), UInt64(0), UInt64(0)))", "return a[v]"},
		"assert a in (b, (a := v))":         {"gets another value here", "a, b = i, i", "return a"},
		"log(a, sep=take())":                {"separator", "a = Bytes(b'a')", "return self.n.value"},
		`arc4.emit("Paid(account)", who)`:   {"account", "who = Txn.sender", "return UInt64(0)"},
		"first, second = second, first":     {"use another variable", "first = itxn.Payment(receiver=Txn.sender, amount=1).submit()\n        second = itxn.Payment(receiver=Txn.sender, amount=2).submit()", "return first.amount"},
		"assert self.keep(pair.items) == v": {"needs .copy()", "pair = Pair(Array[UInt64](), v)", "return pair.items.length"},
	}
	rows := regexp.MustCompile("(?m)^\\| `([^`]+)` \\| `([^`]+)` \\|").FindAllStringSubmatch(table, -1)
	if len(rows) != len(around) {
		t.Errorf("the table has %d forms, want %d", len(rows), len(around))
	}
	for _, row := range rows {
		c, ok := around[row[1]]
		if !ok {
			t.Errorf("nothing is known about %q", row[1])
			continue
		}
		build := func(form string) error {
			lines := strings.Join(strings.Split(form, "; "), "\n        ")
			source := `from algopy import (
    ARC4Contract, Array, Box, Bytes, FixedArray, GlobalState, Struct, Txn, UInt64, arc4, itxn, log, op, subroutine, urange,
)
import typing


class Row(Struct):
    a: UInt64
    b: UInt64


class Pair(Struct):
    items: Array[UInt64]
    n: UInt64


class Guide(ARC4Contract):
    def __init__(self) -> None:
        self.rows = Box(FixedArray[Row, typing.Literal[300]])
        self.flags = Box(Array[bool])
        self.n = GlobalState(UInt64(0))

    @subroutine
    def keep(self, items: Array[UInt64]) -> UInt64:
        items.append(UInt64(1))
        return items.length

    @subroutine
    def take(self) -> Bytes:
        self.n.value += 1
        return op.itob(self.n.value)

    @arc4.abimethod
    def run(self, i: UInt64, v: UInt64) -> UInt64:
        ` + strings.ReplaceAll(c.before+"\n        "+lines+"\n        "+c.after, "take()", "self.take()") + "\n"
			_, err := Compile("guide.py", []byte(source), compiler.Options{AVM: 13})
			return err
		}
		if err := build(row[1]); err == nil || !strings.Contains(err.Error(), c.message) || !strings.HasPrefix(err.Error(), "guide.py:") {
			t.Errorf("%s: %v", row[1], err)
		} else {
			t.Log(err)
		}
		if err := build(row[2]); err != nil {
			t.Errorf("%s: %v", row[2], err)
		}
	}
}
