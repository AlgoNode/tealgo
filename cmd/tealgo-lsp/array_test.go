package main

import (
	"strings"
	"testing"

	"github.com/owenrumney/go-lsp/lsp"
)

// The editor follows an element of an array type with a name, and takes short
// literals, swaps and loops over bytes.
func TestNamedArrayNames(t *testing.T) {
	src := "//tealgo:app\npackage p\n\ntype Leg struct{ N uint64 }\n\ntype Legs [2]Leg\n\n// Twice is double.\nfunc (l Leg) Twice() uint64 { return l.N * 2 }\n\n" +
		"// Sum of both.\nfunc (l Legs) Sum() uint64 { return l[0].Twice() + l[1].N }\n\n" +
		"//tealgo:method\nfunc Run(b bytes) uint64 {\n\tlegs := Legs{{N: 1}, {2}}\n\tlegs[0], legs[1] = legs[1], legs[0]\n\tfor _, c := range b {\n\t\tlegs[0].N += uint64(c)\n\t}\n\treturn legs.Sum()\n}\n\n//tealgo:clear\nfunc Clear() bool { return true }\n"
	h := opened(t, src)
	if found := diagnose(t, h); len(found) != 0 {
		t.Fatal(lines(t, "p.go", src, found))
	}
	for mark, want := range map[string]string{"l[0].Twice": "Twice is double.", "legs.Sum": "Sum of both."} {
		p := lsp.TextDocumentPositionParams{TextDocument: lsp.TextDocumentIdentifier{URI: uri}, Position: at(t, src, mark, len(mark)-2)}
		hover, err := h.Hover(t.Context(), &lsp.HoverParams{TextDocumentPositionParams: p})
		if err != nil || hover == nil || !strings.Contains(hover.Contents.Markup.Value, want) {
			t.Error(mark, hover, err)
		}
	}
	if got := lines(t, "p.go", src, diagnose(t, opened(t, strings.Replace(src, "legs := ", "spare, legs := 1, ", 1)))); !strings.Contains(got, "spare is declared and not used") {
		t.Error(got)
	}
}
