package check

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler/avm"
)

func TestSnake(t *testing.T) {
	for field, want := range map[string]string{"TxID": "tx_id", "VotePK": "vote_pk", "ConfigAssetURL": "config_asset_url", "JSONUint64": "json_uint64",
		"BlkSha512_256TxnCommitment": "blk_sha512_256_txn_commitment", "AppGlobalNumByteSlice": "app_global_num_byte_slice", "Sender": "sender"} {
		if got := Snake(field); got != want {
			t.Errorf("%s: %s, want %s", field, got, want)
		}
	}
}

// inside lists the instructions that no function of algopy.op has. The first
// row are operators and the control flow of the language, the second one is how
// a compiler places values, the third one has other forms with the same effect.
var inside = strings.Fields("+ - * / % < > <= >= && || == != ! ~ & | ^ len b+ b- b* b/ b% b< b> b<= b>= b== b!= b& b| b^ b~ assert b bnz bz switch match callsub retsub proto log " +
	"pushint pushints pushbytes pushbytess intcblock intc intc_0 intc_1 intc_2 intc_3 bytecblock bytec bytec_0 bytec_1 bytec_2 bytec_3 pop popn dup dup2 dupn dig bury swap cover uncover frame_dig frame_bury load store " +
	"arg arg_0 arg_1 arg_2 arg_3 txna gtxn gtxna gtxnas gtxnsa itxna gitxna gload gloads gaid substring extract replace2 err")

// missing lists the instructions and fields of the tables that the language
// has no function for.
var missing = []string{"bmodexp", "mldsa_verify", "mldsa_verify MLDSA44", "mldsa_verify MLDSA65", "falcon_verify FalconDet512"}

// TestOperations compares the declarations of algopy.op with the instruction
// tables in both directions.
func TestOperations(t *testing.T) {
	declared := map[string]bool{}
	for name, forms := range Operations() {
		for _, f := range forms {
			if f.Code == "" {
				if name != "err" { // it has a message
					t.Errorf("%s has no operation", name)
				}
				continue
			}
			code := strings.Fields(f.Code)
			op, given := avm.V14.Ops[code[0]], len(f.Params)
			if op == nil {
				t.Errorf("%s: no instruction %s", name, code[0])
				continue
			}
			fields := []string{""}
			for i, at := range code[1:] {
				if at == "$" {
					p := f.Params[i].Type
					given--
					if p.Choice() {
						fields = slices.Collect(maps.Keys(p.Class.Members))
					} else if !p.Is("builtins.int") {
						t.Errorf("%s: the operand %d of the instruction is %s", name, i, p)
					}
				}
			}
			if last := code[len(code)-1]; len(code) > 1 && last != "$" {
				fields = []string{last}
			}
			declared[code[0]] = true
			for _, field := range fields {
				if _, known := op.Codes[field]; field != "" && !known || field == "" && len(op.Codes) > 0 {
					t.Errorf("%s: %s has no field %q", name, code[0], field)
				}
				declared[code[0]+" "+field] = true
			}
			results := len(f.Result.Args)
			if results == 0 && f.Result.Class != nil && !f.Result.Is("builtins.Never") {
				results = 1
			}
			if given != len(op.In) || results != len(op.Out) || len(code)-1 != len(op.Imm) {
				t.Errorf("%s: %d operands and %d results, %s has %d and %d", name, given, results, f.Code, len(op.In), len(op.Out))
			}
		}
	}
	check := func(what string) {
		if known := slices.Contains(inside, strings.Fields(what)[0]) || slices.Contains(missing, what); known == declared[what] {
			t.Errorf("%s: declared %t", what, declared[what])
		}
	}
	for name, op := range avm.V14.Ops {
		check(name)
		for field := range op.Codes {
			check(name + " " + field)
		}
	}
	for _, what := range missing {
		if op, field, _ := strings.Cut(what, " "); !avm.V14.Has(op, []string{field}[:min(len(field), 1)]) {
			t.Errorf("%s is in no table", what)
		}
	}
}

// TestTargets keeps the list of what only AVM 14 has.
func TestTargets(t *testing.T) {
	var newer []string
	for name, forms := range Operations() {
		for _, f := range forms {
			if code := strings.Fields(f.Code); len(code) > 0 && !slices.Contains(code, "$") && !avm.For(13).Has(code[0], code[1:]) {
				newer = append(newer, name)
			}
		}
	}
	slices.Sort(newer)
	if want := []string{"sumhash512"}; !slices.Equal(newer, want) {
		t.Errorf("only on AVM 14: %v, want %v", newer, want)
	}
}
