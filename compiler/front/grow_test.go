package front

import (
	"go/ast"
	"go/parser"
	"testing"

	"github.com/AlgoNode/tealgo/compiler/ir"
)

// A loop over a dynamic array has as many turns as elements can fit.
func TestMostElements(t *testing.T) {
	u := &unit{layouts: map[ir.Type]*layout{}}
	for kind, n := range map[string]uint64{
		"[]uint8": 4094, "[]uint64": 511, "[]uint512": 63, "[]address": 127, "[]bool": 32752,
		"[][3]uint64": 170, "[][9]bool": 2047, // two bytes for each
		"[]string": 1023, "[][]uint64": 1023, // an offset and an empty text
		"[][2]bytes":     409, // three offsets and two empty values
		"[][4096]uint8":  1,   // none fits, but a loop has a turn
		"[][2][2]string": 186, // seven offsets and four empty texts
	} {
		e, err := parser.ParseExpr(kind)
		if err != nil {
			t.Fatal(err)
		}
		if got := u.layout(u.arrayType(e.(*ast.ArrayType), maxValue)).most(u); got != n {
			t.Errorf("%s: %d, want %d", kind, got, n)
		}
	}
}
