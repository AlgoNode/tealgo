package command

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// TestQuestionsInOnePlace finds a question that is not asked by question.go, and
// so would wait for a terminal that is gone.
func TestQuestionsInOnePlace(t *testing.T) {
	files, err := filepath.Glob("../*/*.go")
	if err != nil || len(files) < 50 {
		t.Fatal(files, err)
	}
	asked := 0
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range runs(parsed) {
			if filepath.Base(file) == "question.go" {
				asked++
			} else {
				t.Errorf("%s calls %s. Ask with question, questions or shown", file, name)
			}
		}
	}
	if asked != 1 { // the form of questions is a parameter, which runs does not see
		t.Errorf("question.go has %d programs, so this test sees nothing", asked)
	}
	bad, err := parser.ParseFile(token.NewFileSet(), "bad.go", "package p\nfunc f() { huh.NewConfirm().Title(`x`).Run(); tea.NewProgram(m) }", 0)
	if got := runs(bad); err != nil || len(got) != 2 {
		t.Error(got, err)
	}
}

// runs returns the calls that start a form or a program on the terminal.
func runs(file *ast.File) (names []string) {
	ast.Inspect(file, func(n ast.Node) bool {
		s, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		from := s.X
		for {
			if call, ok := from.(*ast.CallExpr); ok {
				from = call.Fun
			} else if inner, ok := from.(*ast.SelectorExpr); ok {
				from = inner.X
			} else {
				break
			}
		}
		id, ok := from.(*ast.Ident)
		if ok && (id.Name == "huh" && strings.HasPrefix(s.Sel.Name, "Run") || id.Name == "tea" && s.Sel.Name == "NewProgram") {
			names = append(names, id.Name+"."+s.Sel.Name)
		}
		return true
	})
	return names
}
