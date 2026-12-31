package algopy

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
)

// aliasMore has functions that decide by themselves how their arrays are held.
var aliasMore = map[string]string{"g(": `@subroutine
def g(a: ReferenceArray[UInt64], n: UInt64) -> UInt64:
    a.append(n)
    if n:
        a = new(n)
    return a.length
`, "same(": `@subroutine
def same(a: ReferenceArray[UInt64]) -> ReferenceArray[UInt64]:
    return a
`}

const aliasHead = `from algopy import *
import typing
class H(typing.NamedTuple):
    a: ReferenceArray[UInt64]
    n: UInt64
@subroutine
def new(n: UInt64) -> ReferenceArray[UInt64]:
    return ReferenceArray((n, n))
@subroutine
def f(a: ReferenceArray[UInt64], b: ReferenceArray[UInt64]) -> None:
    a.append(b[0])
class A(ARC4Contract%s):
    @arc4.abimethod
    def m(self, n: UInt64, on: bool) -> UInt64:
        a = new(n)
        c = new(n)
        %s
        return a.length + c.length
`

// TestAliases tells which programs need a place in scratch for their arrays.
// The examples aliases.py and aliasuses.py compare what such programs do.
func TestAliases(t *testing.T) {
	for body, want := range map[string]bool{
		"pass":         false,
		"b = a.copy()": false,
		"f(a, c)":      false,
		"f(new(n), c)": false,
		"b = new(n) if on else ReferenceArray[UInt64]()": false,
		"a, c = new(n), new(n)":                          false,
		"t = (new(n), n)":                                false,
		"for v in a:\n            a.append(v)":           false,
		"for v in a:\n            c = new(v)":            false,
		"b = a":                                          true,
		"b = d = new(n)":                                 true,
		"b = d = ReferenceArray[UInt64]()":               true,
		"b = (d := new(n))":                              true,
		"b = a if on else c":                             true,
		"b = new(n) if on else a":                        true,
		"b = a or c":                                     true,
		"(a if on else c).append(n)":                     true,
		"a, c = c, a":                                    true,
		"t = (a, n)":                                     true,
		"t = H(a, n)":                                    true,
		"f(a, a)":                                        true,
		"for v in a:\n            a = new(v)":            true,
		"g(a, n)":                                        true,
		"b = same(a)":                                    true,
		"for x in (a, c):\n            x.pop()":          true,
	} {
		text := strings.Replace(strings.Replace(aliasHead, "%s", "", 1), "%s", body, 1)
		for call, more := range aliasMore {
			if strings.Contains(body, call) {
				text += more
			}
		}
		c, err := build(t, text, compiler.Options{})
		if err != "" {
			t.Errorf("%s: %s", body, err)
		} else if got := strings.Contains(string(c[0].Files["approval.teal"]), "loads"); got != want {
			t.Errorf("%s: scratch %t, want %t", body, got, want)
		}
	}
}

// TestRoom checks where the arrays are: behind the variables of the program and
// between the slots that the source names.
func TestRoom(t *testing.T) {
	for _, x := range []struct {
		slots, store string
		first, last  int
	}{
		{"", "n = n", 0, 255},
		{", scratch_slots=(250,)", "n = n", 0, 249},
		{", scratch_slots=(100, urange(120, 200))", "n = n", 0, 99},
		{", scratch_slots=(50, urange(120, 200))", "n = n", 51, 119},
		{"", "op.Scratch.store(77, n)", 78, 255},
	} {
		body := "b = a\n        " + x.store
		c, err := build(t, strings.Replace(strings.Replace(aliasHead, "%s", x.slots, 1), "%s", body, 1), compiler.Options{})
		if err != "" {
			t.Errorf("%s: %s", x.slots, err)
			continue
		}
		text := string(c[0].Files["approval.teal"])
		last := regexp.MustCompile(`(?:pushint|load) ` + strconv.Itoa(x.last) + `\n`).FindString(text)
		own := 0
		for _, m := range regexp.MustCompile(`(?m)^(?:load|store) (\d+)$`).FindAllStringSubmatch(text, -1) {
			if n, _ := strconv.Atoi(m[1]); n > 60 && n != 77 {
				t.Errorf("%s: a variable in slot %d", x.slots, n)
			} else if n != 77 {
				own = max(own, n+1)
			}
		}
		if last == "" && !strings.Contains(text, " "+strconv.Itoa(x.last)+" ") {
			t.Errorf("%s: no limit %d in\n%s", x.slots, x.last, text)
		}
		if x.first == 0 && own > 60 {
			t.Errorf("%s: %d slots for variables", x.slots, own)
		}
	}
	full := make([]string, 0, 256)
	for i := range 256 {
		full = append(full, strconv.Itoa(i))
	}
	text := strings.Replace(strings.Replace(aliasHead, "%s", ", scratch_slots=("+strings.Join(slices.Clip(full), ", ")+")", 1), "%s", "b = a", 1)
	if _, err := build(t, text, compiler.Options{}); !strings.Contains(err, "E_STACK") {
		t.Errorf("no slot left: %s", err)
	}
}
