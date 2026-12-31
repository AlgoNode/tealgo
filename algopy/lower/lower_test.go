package lower

import (
	"testing"

	"github.com/AlgoNode/tealgo/compiler/avm"
)

// TestLimited checks that every operation gets the length checks that older
// versions of the AVM make themselves. The build relies on it for recursion.
func TestLimited(t *testing.T) {
	for name, op := range avm.V13().Ops {
		if limited[name] != (op.Limit > 0) {
			t.Errorf("%s: limit %d", name, op.Limit)
		}
	}
}
