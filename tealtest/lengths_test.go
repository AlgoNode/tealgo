package tealtest_test

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/types"
)

// The compiler refuses a constant key, proof, point and so on whose length is not
// in the table of avm.Op.Lengths. So the node has to fail for the lengths next to
// those of the table. And it must take the ones in it, or a correct program would
// not build.
func TestOperandLengths(t *testing.T) {
	// Keys that zero bytes are none of.
	keys := map[string]string{
		"Secp256k1": "0279be667ef9dcbbac55a06295ce870b07029bfcdb2dce28d959f2815b16f81798",
		"Secp256r1": "036b17d1f2e12c4247f8bce6e563a440f277037d812deb33a0f4a13945d898c296",
	}
	for _, target := range []*avm.Target{avm.V13(), avm.V14} {
		s := newSigns(t, target.Version, nil)
		payer, other := s.account(100_000_000), s.account(100_000_000)
		// try runs an instruction on zero bytes of these lengths.
		try := func(name, field string, lengths []uint64) error {
			src := fmt.Sprintf("#pragma version %d\n#pragma typetrack false\n", target.Version)
			for i, kind := range target.Ops[name].In {
				switch {
				case kind == avm.Word:
					src += "pushint 0\n"
				case name == "ecdsa_pk_decompress" && lengths[i] == 33:
					src += "pushbytes 0x" + keys[field] + "\n"
				default:
					src += fmt.Sprintf("pushint %d\nbzero\n", lengths[i])
				}
			}
			src += name + " " + field + "\n" + strings.Repeat("pop\n", len(target.Ops[name].Out)) + "pushint 1\n"
			program, _, err := compiler.Assemble("a.teal", []byte(src))
			if err != nil {
				t.Fatal(err)
			}
			s.signed[payer] = must[crypto.LogicSigAccount](t)(crypto.MakeLogicSigAccountDelegated(program, nil, s.keys[payer].PrivateKey))
			group := []types.Transaction{s.pay(payer, payer, 0)}
			for range 3 { // for their budget
				group = append(group, s.pay(other, other, 0))
			}
			if err = s.send(false, group...); err != nil && strings.Contains(err.Error(), "budget") {
				t.Fatal(err)
			}
			return err
		}
		tried := map[string]bool{}
		for _, name := range slices.Sorted(maps.Keys(target.Ops)) {
			op := target.Ops[name]
			fields := slices.Sorted(maps.Keys(op.Codes))
			if len(fields) == 0 {
				fields = []string{""}
			}
			for _, field := range fields {
				usual := make([]uint64, len(op.In))
				var some []int
				for i := range op.In {
					if l, ok := op.Lengths([]string{field}, i); ok {
						usual[i], some = l.Least, append(some, i)
					}
				}
				if len(some) == 0 || name == "ecdsa_pk_recover" && field == "Secp256r1" { // the node always fails for it
					continue
				}
				tried[name] = true
				if name == "ecdsa_pk_recover" {
					usual[2], usual[3] = 31, 33
				}
				if err := try(name, field, usual); err != nil && !strings.Contains(err.Error(), "recovery failed") {
					t.Errorf("AVM %d: %s %s fails for the lengths %d: %v", target.Version, name, field, usual, err)
				}
				for _, i := range some {
					l, _ := op.Lengths([]string{field}, i)
					for _, n := range []uint64{0, l.Least - 1, l.Least + 1, l.Most, l.Most + 1} {
						if n > avm.MaxValue || n == avm.MaxValue && l.Most == n {
							continue
						}
						lengths := slices.Clone(usual)
						lengths[i] = n
						err := try(name, field, lengths)
						if !l.Has(n) && err == nil {
							t.Errorf("AVM %d: %s %s takes %d bytes as operand %d, but the compiler refuses them", target.Version, name, field, n, i)
						} else if l.Has(n) && err != nil && name != "ecdsa_pk_recover" {
							t.Errorf("AVM %d: %s %s fails for %d bytes as operand %d: %v", target.Version, name, field, n, i, err)
						}
					}
				}
			}
		}
		want := 15
		if target.Version == 14 {
			want++ // mldsa_verify
		}
		if len(tried) != want {
			t.Errorf("AVM %d: tried %d instructions: %v", target.Version, len(tried), slices.Sorted(maps.Keys(tried)))
		}
	}
}
