package asm

import (
	"testing"

	"github.com/AlgoNode/tealgo/compiler/avm"
)

// The checks know every type that the instruction tables name.
func TestTypes(t *testing.T) {
	count := 0
	for _, version := range avm.Versions {
		for _, op := range avm.For(version).Ops {
			names := append(append([]string{}, op.Operands...), op.Results...)
			for field := range op.Codes {
				names = append(names, op.Type([]string{field}), op.Type([]string{"0", field}))
			}
			for _, name := range names {
				if k := documented(name); k.lo > k.hi {
					t.Errorf("%s: %s is %v", op.Name, name, k)
				}
				count++
			}
		}
	}
	if count < 500 {
		t.Errorf("only %d types", count)
	}
}

func TestKinds(t *testing.T) {
	word := func(lo, hi uint64) kind { return kind{avm.Word, lo, hi} }
	for _, c := range []struct {
		want, got kind
		fits      bool
	}{
		{unknown, number, true}, {number, unknown, true}, {number, anyBytes, false}, {truth, word(1, 9), true}, {truth, word(2, 9), false},
		{kind{avm.Bytes, 32, 32}, anyBytes, true}, {kind{avm.Bytes, 32, 32}, kind{avm.Bytes, 33, 64}, false},
	} {
		if c.want.fits(c.got) != c.fits {
			t.Errorf("%v for %v", c.got, c.want)
		}
	}
	if k := word(1, 2).or(word(5, 6)); k != word(1, 6) || number.or(anyBytes) != unknown {
		t.Error(k)
	}
}
