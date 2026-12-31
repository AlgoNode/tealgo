package compiler

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// signed is a signature program that uses tealgo/lsig.
func signed(kind, params, body string) string {
	return sigHead + "import \"tealgo/lsig\"\n//tealgo:sign " + kind + "\nfunc Approve(" + params + ") bool {\n" + body + "\n}\n"
}

// Each function of tealgo/lsig is a decision about the account, without any other
// check of its field. If it is missing, the compiler names the field.
func TestLsigDecisions(t *testing.T) {
	for _, tc := range []struct{ kind, params, body, missing string }{
		{"any", "", "lsig.NoRekey(); lsig.MaxFee(9); lsig.NoClose(); lsig.NoAssetClose(); return true", ""},
		{"any", "", "lsig.NoRekey(); lsig.MaxFee(9); lsig.CloseOnlyTo(txn.Sender); lsig.AssetCloseOnlyTo(txn.Sender); return true", ""},
		{"any", "", "lsig.MaxFee(9); lsig.NoClose(); lsig.NoAssetClose(); return true", "txn.RekeyTo"},
		{"any", "", "lsig.NoRekey(); lsig.NoClose(); lsig.NoAssetClose(); return true", "txn.Fee"},
		{"any", "", "lsig.NoRekey(); lsig.MaxFee(9); lsig.NoAssetClose(); return true", "txn.CloseRemainderTo"},
		{"any", "", "lsig.NoRekey(); lsig.MaxFee(9); lsig.NoClose(); return true", "txn.AssetCloseTo"},
		{"any", "", "lsig.SponsoredNoRekey(); return Group(0).Fee > 5", "txn.CloseRemainderTo, txn.AssetCloseTo"},
		// The three lines of SponsoredNoRekey are enough for all three fields.
		{"appl", "", "lsig.SponsoredNoRekey(); return Group(0).Fee > 5", ""},
		{"appl", "", "lsig.NoRekey(); return Group(0).Fee > 5", "txn.Fee, txn.GroupIndex"},
		{"appl", "", "lsig.NoRekey(); lsig.MaxFee(0); return Group(0).Fee > 5", "txn.GroupIndex"},
		// Whoever sends the transaction chooses the arguments.
		{"pay", "most uint64", "lsig.NoRekey(); lsig.NoClose(); lsig.MaxFee(most); return true", "txn.Fee"},
		{"pay", "to address", "lsig.NoRekey(); lsig.MaxFee(9); lsig.CloseOnlyTo(to); return true", "txn.CloseRemainderTo"},
		{"axfer", "to address", "lsig.NoRekey(); lsig.MaxFee(9); lsig.AssetCloseOnlyTo(to); return true", "txn.AssetCloseTo"},
	} {
		for _, version := range []int{13, 14} {
			_, err := BuildWith("a.go", []byte(signed(tc.kind, tc.params, tc.body)), Options{AVM: version})
			want := "without a check of " + tc.missing + ";"
			if (err == nil) != (tc.missing == "") || err != nil && !(strings.Contains(err.Error(), "E_FLOW") && strings.Contains(err.Error(), want)) {
				t.Errorf("AVM %d, %s: %s: %v, want %q", version, tc.kind, tc.body, err, tc.missing)
			}
		}
	}
}

// A program with the package has the bytes of the same checks written out.
func TestLsigBytes(t *testing.T) {
	const to = `Address("Y76M3MSY6DKBRHBL7C3NNDXGS5IIMQVQVUAB6MP4XEMMGVF2QWNPL226CA")`
	for _, tc := range []struct{ calls, lines string }{
		{"lsig.NoRekey()", "Assert(txn.RekeyTo == Zero())"},
		{"lsig.MaxFee(9)", "Assert(txn.Fee <= 9)"},
		{"lsig.NoClose()", "Assert(txn.CloseRemainderTo == Zero())"},
		{"lsig.NoAssetClose()", "Assert(txn.AssetCloseTo == Zero())"},
		{"lsig.CloseOnlyTo(" + to + ")", "Assert(txn.CloseRemainderTo == Zero() || txn.CloseRemainderTo == " + to + ")"},
		{"lsig.AssetCloseOnlyTo(" + to + ")", "Assert(txn.AssetCloseTo == Zero() || txn.AssetCloseTo == " + to + ")"},
		{"lsig.SponsoredNoRekey()", "Assert(txn.RekeyTo == Zero(), \"rekey\")\nAssert(txn.Fee == 0, \"fee\")\nAssert(txn.GroupIndex > 0, \"first\")"},
	} {
		for _, version := range []int{13, 14} {
			var programs [2][]byte
			for i, body := range []string{tc.calls, tc.lines} {
				src := signed("any"+allowed, "", body+"\nreturn txn.Amount == 5")
				if i == 1 {
					src = strings.Replace(src, "import \"tealgo/lsig\"\n", "", 1)
				}
				a, err := BuildWith("a.go", []byte(src), Options{AVM: version})
				if err != nil {
					t.Fatal(err)
				}
				programs[i] = a.Files["program.bin"]
			}
			if !slices.Equal(programs[0], programs[1]) {
				t.Errorf("AVM %d: %s has %d bytes, the lines have %d", version, tc.calls, len(programs[0]), len(programs[1]))
			}
		}
	}
}

// Each check has a text of its own in the source map.
func TestLsigTexts(t *testing.T) {
	a := mustBuild(t, signed("any", "", "lsig.SponsoredNoRekey(); lsig.NoClose(); lsig.NoAssetClose(); return true"))
	var m struct {
		Instructions []struct{ Message string }
	}
	if err := json.Unmarshal(a.Files["program.map.json"], &m); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, in := range m.Instructions {
		if in.Message != "" && !slices.Contains(got, in.Message) {
			got = append(got, in.Message)
		}
	}
	want := []string{"rekeys the account", "fee too high", "first in the group", "closes the account", "closes the asset holding"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("the texts are %q, want %q", got, want)
	}
}
