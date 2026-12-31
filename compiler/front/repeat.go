package front

import (
	"slices"

	"github.com/AlgoNode/tealgo/compiler/ir"
)

// openRepeat is the rule for a signature program that anybody can use again and
// again, while the account pays the fees.
const openRepeat = "open-repeat"

// repeats is one more risk, for this rule only. These tests settle it: one of
// the network or of the rounds, one of another member of the group, no fee, or a
// close, after which the account is empty.
var repeats = everything + 1

// limits returns repeats for a field that ties a transaction to a use of it.
func limits(op string, in *ir.Instr) uint {
	others := []string{"Sender", "TxID", "Amount", "AssetAmount"} // somebody else signs or pays each time
	fields := map[string][]string{
		"txn": {"LastValid", "FirstValid", "Lease"}, "global": {"GenesisHash", "GroupID"}, "gtxns": others, "gtxn": others,
	}[op]
	if len(in.Imm) > 0 && slices.Contains(fields, in.Imm[len(in.Imm)-1]) {
		return repeats
	}
	return 0
}

// ends returns the ways of a comparison, if it fails and if it holds, behind
// which the account pays no fee or is closed. The other way has to reject.
func ends(t *term) (ways [2]uint) {
	fee, closes := risky("Fee"), risky("CloseRemainderTo")
	for i, a := range t.args {
		if a.op != "txn" || a.risks == 0 {
			continue
		}
		other := t.args[1-i]
		switch {
		case a.risks == fee && (t.op == "==" && other.is(0) || t.op == "<" && i == 0 && other.is(1)):
			ways[0] = repeats
		case a.risks == fee && t.op == "<" && i == 1 && other.is(0):
			ways[1] = repeats
		case a.risks == closes && t.op == "==" && (other.op == "global" || other.word != nil && other.word.Data == zeroAddress.Data):
			ways[1] = repeats
		case a.risks == closes && t.op == "==" && !other.open:
			ways[0] = repeats
		}
	}
	return ways
}

// openRepeats finds the approvals without such a test. An author who allows the
// risk of the fee knows it.
func (a *App) openRepeats() []concern {
	if a.Signature == nil || slices.Contains(a.Signature.Allow, "fee") {
		return nil
	}
	x := exploreFor(a.Approval, true)
	if open := x.loose(repeats); len(open) > 0 && x.nodes <= x.most {
		return []concern{{rule: openRepeat, span: open[0].Span}}
	}
	return nil
}
