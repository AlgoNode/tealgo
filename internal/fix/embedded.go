package fix

import (
	"bytes"
	"encoding/csv"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// This file finds sources inside of other files.

var fence = regexp.MustCompile("(?ms)^([ \t]*)```go[^\n]*\n(.*?)^[ \t]*```[ \t]*$")

// ordinary recognizes Go that is no TealGo, such as a test of a contract.
var ordinary = regexp.MustCompile(`\btesting\.|\btealtest\.|\bapp(, \w+)? :?= |\berr\b|(?m)^import \(|\bfmt\.|\bcontext\.|\bos\.`)

var code = regexp.MustCompile("`[^`\n]+`")

// markdown rewrites the blocks of Go code and the fields in code within the
// text.
func markdown(text []byte, options Options) ([]byte, error) {
	blocks := fence.FindAllSubmatchIndex(text, -1)
	var list []edit
	at := 0
	// Beside tests in Go, app is often the client of a contract.
	tests := slices.ContainsFunc(blocks, func(m []int) bool { return ordinary.Match(text[m[4]:m[5]]) })
	for _, m := range append(blocks, []int{len(text), len(text)}) {
		for _, c := range code.FindAllIndex(text[at:m[0]], -1) {
			for _, e := range prose(string(text[at+c[0] : at+c[1]])) {
				if tests && strings.HasPrefix(e.text, "app.") {
					continue
				}
				list = append(list, edit{at + c[0] + e.from, at + c[0] + e.to, e.text})
			}
		}
		at = m[1]
	}
	for _, m := range blocks {
		block := text[m[4]:m[5]]
		own := versionOf(block)
		if own == "" && ordinary.Match(block) {
			continue
		}
		if own != "" {
			fixed, err := Source(block, nil)
			if err != nil {
				return nil, err
			}
			list = append(list, edit{m[4], m[5], string(fixed)})
			continue
		}
		changes, _ := edits(block, "", false, nil)
		list = append(list, edit{m[4], m[5], string(tidy(block, apply(block, changes)))})
	}
	return apply(text, list), nil
}

// table rewrites the cells of comma-separated values. Such tables name places
// of a contract by their text. Comments and records without a change stay as
// they are.
func table(text []byte) ([]byte, error) {
	r := csv.NewReader(bytes.NewReader(text))
	r.Comment, r.FieldsPerRecord = '#', -1
	var out bytes.Buffer
	for at := 0; ; {
		cells, err := r.Read()
		if err == io.EOF {
			out.Write(text[at:])
			return out.Bytes(), nil
		}
		if err != nil {
			return nil, err
		}
		record := text[at:r.InputOffset()]
		at = int(r.InputOffset())
		changed := false
		for i, cell := range cells {
			list, _ := edits([]byte(cell), "", false, nil)
			fixed := string(tidy([]byte(cell), apply([]byte(cell), list)))
			changed, cells[i] = changed || fixed != cell, fixed
		}
		if !changed {
			out.Write(record)
			continue
		}
		out.Write(skipped.Find(record))
		w := csv.NewWriter(&out)
		if err := w.Write(cells); err != nil {
			return nil, err
		}
		w.Flush()
	}
}

// skipped are the comments and empty lines before a record.
var skipped = regexp.MustCompile(`^(#[^\n]*\n|\r?\n)*`)

// unknown stands in a text for an expression that is no string.
const unknown = " _ "

// goStrings rewrites the strings of an ordinary Go file. Strings that a plus
// joins are one text.
func goStrings(text []byte, options Options) ([]byte, error) {
	files := token.NewFileSet()
	file, err := parser.ParseFile(files, "", text, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	at := func(p token.Pos) int { return files.PositionFor(p, false).Offset }
	var list []edit
	var problem error
	var parts []ast.Expr
	var flat func(e ast.Expr)
	flat = func(e ast.Expr) {
		if b, ok := e.(*ast.BinaryExpr); ok && b.Op == token.ADD {
			flat(b.X)
			flat(b.Y)
			return
		}
		parts = append(parts, e)
	}
	take := func() {
		var joined []byte
		var from, to []int // of each byte in the file
		add := func(s string, start, end int) {
			for range len(s) {
				from, to = append(from, start), append(to, end)
			}
			joined = append(joined, s...)
		}
		raw := map[int]bool{} // starts of raw strings by the bytes of the file
		for _, p := range parts {
			lit, ok := p.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				add(unknown, -1, -1)
				continue
			}
			start, body := at(lit.Pos())+1, lit.Value[1:len(lit.Value)-1]
			if lit.Value[0] == '`' {
				for i := range len(body) {
					raw[start+i] = true
					add(body[i:i+1], start+i, start+i+1)
				}
				continue
			}
			for body != "" {
				r, multibyte, rest, err := strconv.UnquoteChar(body, '"')
				if err != nil {
					return
				}
				used := len(body) - len(rest)
				s := string([]byte{byte(r)})
				if multibyte {
					s = string(utf8.AppendRune(nil, r))
				}
				add(s, start, start+used)
				start, body = start+used, rest
			}
		}
		version := versionOf(joined)
		kind, preview := strings.CutSuffix(version, " version=2")
		if problem == nil {
			problem = refused(version)
		}
		if !preview && !options.Strings {
			return
		}
		if !preview {
			kind = ""
		}
		changes, _ := edits(joined, kind, preview, nil)
		for _, e := range changes {
			start, end := 0, 0
			switch {
			case e.from < len(from):
				start = from[e.from]
			default:
				start = to[len(to)-1]
			}
			if end = start; e.to > e.from {
				end = to[e.to-1]
			}
			if start < 0 || end < start {
				continue
			}
			if !raw[start] {
				e.text = strings.Trim(strconv.Quote(e.text), `"`)
				if strings.HasSuffix(e.text, `\`) {
					e.text += `"`
				}
			}
			// An edit across two strings would take what stands between them.
			if crosses(from[e.from:min(e.to, len(from))], to[e.from:min(e.to, len(to))]) {
				continue
			}
			list = append(list, edit{start, end, e.text})
		}
	}
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.ImportSpec:
			return false
		case *ast.BinaryExpr:
			if n.Op != token.ADD {
				return true
			}
			parts = nil
			flat(n)
			take()
			var others []ast.Expr
			for _, p := range parts {
				if _, ok := p.(*ast.BasicLit); !ok {
					others = append(others, p)
				}
			}
			for _, p := range others {
				ast.Inspect(p, func(n ast.Node) bool {
					if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
						parts = []ast.Expr{lit}
						take()
					}
					return true
				})
			}
			return false
		case *ast.BasicLit:
			if n.Kind == token.STRING {
				parts = []ast.Expr{n}
				take()
			}
		}
		return true
	})
	return tidy(text, apply(text, list)), problem
}

// crosses tells whether bytes of a text are not next to each other in the file.
func crosses(from, to []int) bool {
	for i := 1; i < len(from); i++ {
		if from[i] != to[i-1] && from[i] != from[i-1] {
			return true
		}
	}
	return false
}
