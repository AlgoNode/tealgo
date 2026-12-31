package front

import (
	"maps"
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// lists are the fields of the separate reference lists. In a transaction with an
// access list they are empty.
var lists = map[string]string{"Accounts": "Accounts", "NumAccounts": "Accounts", "Assets": "Assets", "NumAssets": "Assets",
	"Applications": "Applications", "NumApplications": "Applications"}

// foreign names the separate reference lists that code reads, also those of other
// transactions in the group. A method with a parameter of type account, asset or
// application reads one to decode it. The first account is the sender and the
// first application the called one, in every transaction.
func foreign(code []*ir.Instr) []string {
	found, zero := map[string]bool{}, map[*ir.Value]bool{}
	for _, in := range code {
		if in.Op == ir.OpConst && in.Const.Type.Kind() == avm.Word && in.Const.Word == 0 {
			zero[in.Res[0]] = true
		}
		if !strings.HasPrefix(in.Op, "txn") && !strings.HasPrefix(in.Op, "gtxn") {
			continue
		}
		for i, field := range in.Imm {
			list := lists[field]
			if list == "" {
				continue
			}
			first := i+1 < len(in.Imm) && in.Imm[i+1] == "0" || strings.HasSuffix(in.Op, "as") && zero[in.Args[len(in.Args)-1]]
			if first && (field == "Accounts" || field == "Applications") {
				continue
			}
			found[list] = true
		}
	}
	return slices.Sorted(maps.Keys(found))
}

// foreignInputs is foreign for a method of a manual router, whose own code is
// not known. It names the lists that the parameters need.
func foreignInputs(signature string) []string {
	found := map[string]bool{}
	_, inputs, _ := strings.Cut(signature, "(")
	inputs = strings.NewReplacer("(", ",", ")", ",").Replace(inputs) // the result has none of these types
	for t, list := range references {
		if slices.Contains(strings.Split(inputs, ","), string(t)) {
			found[list] = true
		}
	}
	return slices.Sorted(maps.Keys(found))
}
