package prove

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/opt"
)

// Every change of the cheaper lookup must be noticed: another position or
// divisor sends some method elsewhere, another label sends a method or a miss
// elsewhere, and without the test of its length a short argument would fail
// instead of taking the way of a miss.
func TestLookupCatchesChanges(t *testing.T) {
	total := 0
	for _, tc := range []struct {
		name  string
		tests bool // a miss does more than fail
		equal int  // changes without a consequence
	}{{"../../examples/testdata/stations", false, 0}, {"signatures", false, 0}, {"signatures miss=reject action=reject", true, 0},
		{"context", false, 0}, {"context miss=reject action=reject", true, 0}, {"conformance", true, 0}} {
		entry := approval(t, tc.name)
		one, _, _, err := opt.Program(entry, opt.Lookup{})
		if err != nil {
			t.Fatal(tc.name, err)
		}
		code, form, _, err := opt.Program(entry, opt.Lookup{Label: 2, Force: true})
		if err == nil {
			err = Check(form, code, nil)
		}
		if err != nil {
			t.Fatal(tc.name, err)
		}
		uses := func(code []avm.Ins, op string) bool {
			return slices.ContainsFunc(code, func(in avm.Ins) bool { return in.Op == op })
		}
		if uses(code, "%") == uses(one, "%") {
			t.Fatal(tc.name, "has not the expected lookup")
		}
		// The code of the lookup ends with its last match or comparison.
		first := slices.IndexFunc(code, func(in avm.Ins) bool { return strings.HasPrefix(in.Op, "getb") })
		var missed []string
		for i, in := range code {
			if in.Label != "" || in.Span != code[first].Span && in.Note != "dispatch" && i != first && i != first+1 {
				continue
			}
			for _, bad := range append(broken(in), elsewhere(in, tc.tests)...) {
				if bad.Op == in.Op && slices.Equal(bad.Imm, in.Imm) && bad.Span == in.Span && bad.Message == in.Message {
					continue // two equal labels changed places
				}
				changed := slices.Clone(code)
				if changed[i] = bad; bad.Op == "" {
					changed = slices.Delete(changed, i, i+1)
				}
				total++
				if Check(form, changed, nil) == nil {
					missed = append(missed, fmt.Sprintf("%d: %s %v instead of %s %v", i, bad.Op, bad.Imm, in.Op, in.Imm))
				}
			}
		}
		if len(missed) > tc.equal {
			t.Errorf("%s: %d changes got through:\n%s", tc.name, len(missed), strings.Join(missed, "\n"))
		}
	}
	t.Log(total, "changes")
	if total < 5000 {
		t.Fatal("too few changes:", total)
	}
}

// elsewhere lists changes that broken does not have: every label of a table to
// every other place that the table knows, another case, number or operation. A
// total read never fails.
func elsewhere(in avm.Ins, total bool) (out []avm.Ins) {
	with := func(op string, imm ...string) {
		x := in
		x.Op, x.Imm = op, imm
		out = append(out, x)
	}
	switch in.Op {
	case "switch", "match":
		for i := range in.Imm {
			for _, to := range slices.Compact(slices.Sorted(slices.Values(in.Imm))) {
				if to != in.Imm[i] {
					imm := slices.Clone(in.Imm)
					imm[i] = to
					with(in.Op, imm...)
				}
			}
		}
		with(in.Op, in.Imm[1:]...)
		if in.Op == "match" {
			with("switch", in.Imm...)
		}
	case "pushbytess":
		for i := range in.Imm {
			imm := slices.Clone(in.Imm)
			imm[i] = imm[i][:len(imm[i])-2] + "ff"
			if imm[i] != in.Imm[i] {
				with(in.Op, imm...)
			}
		}
	case "pushint":
		with(in.Op, in.Imm[0]+"0")
	case "getbit":
		with("getbyte")
	case "%":
		with("+")
		with("&")
	case "len":
		with("btoi")
		with("bitlen")
	case "getbyte":
		with("extract_uint16")
		if total { // it never fails, so nobody sees where
			break
		}
		out = append(out, in)
		out[len(out)-1].Span.Start++
		out = append(out, in)
		out[len(out)-1].Message = "?"
	}
	return out
}
