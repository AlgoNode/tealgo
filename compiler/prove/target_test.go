package prove

import (
	"slices"
	"testing"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/opt"
)

// A jump or call with no target or two is refused and does not end the compiler.
func TestTargets(t *testing.T) {
	entry := approval(t, "loops")
	code, entry, fixed, err := opt.Program(entry, opt.Lookup{})
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range []string{"b", "bz", "bnz", "callsub"} {
		for _, imm := range [][]string{nil, {"x", "y"}} {
			for at := range code {
				if code[at].Label != "" {
					continue
				}
				broken := slices.Clone(code)
				broken[at] = avm.Ins{Op: op, Imm: imm, Span: code[at].Span}
				if Check(entry, broken, fixed) == nil {
					t.Errorf("%s with %d targets at instruction %d passes", op, len(imm), at)
				}
			}
		}
	}
}
