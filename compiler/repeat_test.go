package compiler

import (
	"slices"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler/front"
)

// A signature program that anybody can use again and again, at a fee of its
// account, gets a hint. One that costs nothing or ends gets none.
func TestOpenRepeat(t *testing.T) {
	const checks = "Assert(txn.RekeyTo == Zero() && txn.CloseRemainderTo == Zero(), \"account\")\n"
	const lib = "lsig.NoRekey()\nlsig.NoClose()\nlsig.MaxFee(10_000)\n"
	const pays = "return txn.Receiver == to && txn.Amount <= 500_000"
	for _, c := range []struct {
		sign, body string
		hint       bool
	}{
		{"pay", checks + "Assert(txn.Fee <= 10_000)\n" + pays, true},
		{"pay", lib + pays, true},
		{"pay", lib + "return txn.Receiver == to && Hash(sha256, a) == lock", true},
		{"pay", "lsig.NoRekey()\nlsig.CloseOnlyTo(to)\nlsig.MaxFee(1000)\n" + pays, true},
		{"pay", checks + "if txn.Fee == 0 {\n\treturn true\n}\nreturn txn.Fee < 2000", true},
		{"pay", checks + "if n == 1 {\n\tAssert(txn.LastValid < 9000)\n}\nreturn txn.Fee < 2000", true},
		{"pay", lib + "return n < 5 || txn.LastValid < 9000", true},
		{"pay", lib + "return VerifyEd25519(Itob(txn.Amount), a, lock)", true}, // the signature fits again
		{"appl", "lsig.NoRekey()\nlsig.MaxFee(2000)\nreturn txn.ApplicationID == 5", true},

		{"pay", lib + "return txn.LastValid <= 60_000_000", false},
		{"pay", lib + "Assert(global.GenesisHash == lock)\n" + pays, false},
		{"pay", lib + "Assert(txn.FirstValid % 1000 == 0 && txn.LastValid == txn.FirstValid + 1000)\nreturn txn.Lease == lock", false},
		{"pay", lib + "window()\n" + pays, false},
		{"pay", lib + "return VerifyEd25519(txn.TxID, a, lock)", false},
		// No fee, or a close.
		{"pay", checks + "Assert(txn.Fee == 0)\n" + pays, false},
		{"pay", checks + "Assert(txn.Fee < 1)\n" + pays, false},
		{"pay", "lsig.NoRekey()\nlsig.NoClose()\nlsig.MaxFee(0)\n" + pays, false},
		{"any", "lsig.SponsoredNoRekey()\nlsig.CloseOnlyTo(to)\nlsig.AssetCloseOnlyTo(to)\nreturn true", false},
		{"pay", "lsig.NoRekey()\nlsig.MaxFee(1000)\nreturn txn.Amount == 0 && txn.CloseRemainderTo == to", false},
		{"pay", "lsig.NoRekey()\nlsig.MaxFee(1000)\nreturn txn.CloseRemainderTo != Zero()", false},
		// Somebody else signs or pays each time.
		{"pay", lib + "Assert(txn.GroupIndex == 1)\nreturn Group(0).Sender == to", false},
		{"pay", lib + "Assert(txn.GroupIndex == 1)\nreturn Group(0).Receiver == to && Group(0).Amount == 5", false},
		// The author knows it.
		{"pay allow=fee", checks + pays, false},
	} {
		src := "//tealgo:lsig\npackage p\n"
		if strings.Contains(c.body, "lsig.") {
			src += "import \"tealgo/lsig\"\n"
		}
		src += "const to = Address(\"Y76M3MSY6DKBRHBL7C3NNDXGS5IIMQVQVUAB6MP4XEMMGVF2QWNPL226CA\")\nconst lock = FromHex(\"" + strings.Repeat("5c", 32) + "\")\n" +
			"func window() { Assert(txn.LastValid <= 9000) }\n//tealgo:sign " + c.sign + "\nfunc Approve(a bytes, n uint64) bool {\n" + c.body + "\n}\n"
		found, err := Vet("p.go", []byte(src), Options{})
		if err != nil {
			t.Fatalf("%s\n%v", c.body, err)
		}
		hints := 0
		for _, f := range found {
			if f.ID == "open-repeat" && f.Hint {
				hints++
			} else if !f.Style {
				t.Errorf("%s\n%s", c.body, f)
			}
		}
		if want := map[bool]int{true: 1}[c.hint]; hints != want {
			t.Errorf("sign %s\n%s\ngot %d hints, want %d", c.sign, c.body, hints, want)
		}
	}
	// An exception above the function.
	src := "//tealgo:lsig\npackage p\n\n//tealgo:sign pay\n//tealgo:allow open-repeat \"the account is refilled by hand\"\nfunc Approve() bool {\n" + checks + "return txn.Fee < 2000\n}\n"
	if found, err := Vet("p.go", []byte(src), Options{}); err != nil || slices.ContainsFunc(found, func(f front.Finding) bool { return !f.Style }) {
		t.Error(found, err)
	}
}
