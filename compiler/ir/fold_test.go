package ir

import (
	"math/big"
	"testing"
)

// Constants that wrap, divide by zero or go negative must stay for the AVM.
func TestFold(t *testing.T) {
	const top = 1<<64 - 1
	words := []uint64{0, 1, 2, 3, 7, 1 << 32, 1<<32 + 1, 1 << 63, top - 1, top}
	truth := func(on bool) *big.Int {
		if on {
			return big.NewInt(1)
		}
		return new(big.Int)
	}
	for _, x := range words {
		for _, y := range words {
			a, b := new(big.Int).SetUint64(x), new(big.Int).SetUint64(y)
			c := a.Cmp(b)
			want := map[string]*big.Int{
				"+": new(big.Int).Add(a, b), "-": new(big.Int).Sub(a, b), "*": new(big.Int).Mul(a, b),
				"&": new(big.Int).And(a, b), "|": new(big.Int).Or(a, b), "^": new(big.Int).Xor(a, b),
				"&&": truth(a.Sign() > 0 && b.Sign() > 0), "||": truth(a.Sign()+b.Sign() > 0),
				"==": truth(c == 0), "!=": truth(c != 0), "<": truth(c < 0), ">": truth(c > 0), "<=": truth(c <= 0), ">=": truth(c >= 0),
			}
			if y != 0 {
				want["/"], want["%"] = new(big.Int).Quo(a, b), new(big.Int).Rem(a, b)
			}
			for _, op := range []string{"+", "-", "*", "/", "%", "&", "|", "^", "&&", "||", "==", "!=", "<", ">", "<=", ">=", "shl"} {
				got, ok := Fold(op, []uint64{x, y})
				w := want[op]
				if ok != (w != nil && w.IsUint64()) || ok && got != w.Uint64() {
					t.Errorf("%d %s %d = %d %t, want %v", x, op, y, got, ok, w)
				}
			}
		}
		if n, ok := Fold("!", []uint64{x}); !ok || n != truth(x == 0).Uint64() {
			t.Error("!", x, n)
		}
		if n, ok := Fold("~", []uint64{x}); !ok || n != top-x {
			t.Error("~", x, n)
		}
	}
}
