package compiler

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// TestDeepSources has short sources that ask for much. Each ends soon with an
// error in the source, and none fills the memory or the stack.
func TestDeepSources(t *testing.T) {
	contract := func(decls, params, body string) string {
		return "//tealgo:app\npackage deep\n\n" + decls + "\n//tealgo:method\nfunc F(" + params + ") uint64 { " + body + " }\n\n//tealgo:clear\nfunc Clear() bool { return true }\n"
	}
	records := func(n int, list string) string {
		text := "type S0 struct { A uint64 }\n"
		for i := 1; i < n; i++ {
			text += fmt.Sprintf("type S%d struct { A, B %sS%d }\n", i, list, i-1)
		}
		return text
	}
	doubled := "const c0 = \"aaaaaaaaaaaaaaaa\"\n"
	for i := 1; i < 40; i++ {
		doubled += fmt.Sprintf("const c%d = c%[2]d + c%[2]d\n", i, i-1)
	}
	for name, c := range map[string]struct{ text, want string }{
		"records with lists": {contract(records(40, "[]"), "a uint64", "var x S39; _ = x; return a"), ":21:6: E_ABI: the ARC-4 type has more than"},
		"records":            {contract(records(40, ""), "a uint64", "var x S39; _ = x; return a"), "E_ABI: a value needs at least"},
		"lists":              {contract("", "a "+strings.Repeat("[]", 90000)+"uint64", "return 1"), ":6:178008: E_ABI: the type has more than 1000 levels"},
		"brackets":           {contract("", "a uint64", "return "+strings.Repeat("(", 200000)+"a"+strings.Repeat(")", 200000)), "E_PARSE: exceeded max nesting depth"},
		"sums":               {contract("", "a uint64", "return "+strings.Repeat("1+", 200000)+"a"), "E_PARSE: exceeded max nesting depth"},
		"constants":          {contract(doubled, "a uint64", "return uint64(len(c39))"), "E_TYPE: a constant holds at most 4096 bytes"},
		"below":              {contract(records(12, "[]"), "a uint64", "var x S11; _ = x; return a"), ""},
	} {
		start, got := time.Now(), ""
		if _, err := Build("deep.go", []byte(c.text)); err != nil {
			got = err.Error()
		}
		if c.want == "" && got != "" || !strings.Contains(got, c.want) || len(got) > 5000 {
			t.Errorf("%s: %.300s", name, got)
		}
		if took := time.Since(start); took > 20*time.Second {
			t.Errorf("%s took %v", name, took)
		}
	}
}
