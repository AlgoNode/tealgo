package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/format"
	"go/scanner"
	"go/token"
	"path"
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/compiler/front"
	"github.com/AlgoNode/tealgo/internal/fix"
	"github.com/owenrumney/go-lsp/document"
	"github.com/owenrumney/go-lsp/lsp"
)

// compile is replaced in a test. The optimizer takes most of the time of a
// build. It can only make a program fit that is too large without it, so a
// text that builds without it has no errors.
var compile = func(name string, src []byte, options compiler.Options) (*compiler.Artifact, error) {
	plain := options
	plain.Plain = true
	if a, err := compiler.BuildWith(name, src, plain); err == nil {
		return a, nil
	}
	return compiler.BuildWith(name, src, options)
}

const site = "https://github.com/AlgoNode/tealgo/blob/main/docs/"

// Diagnose reports what tealgo build -o reports for the same text, or what
// tealgo vet says about it if it builds.
func (h *handler) Diagnose(_ context.Context, doc *document.Document) ([]lsp.Diagnostic, error) {
	if ordinary(pathOf(doc.URI()), doc.Text()) {
		return nil, nil
	}
	var out []lsp.Diagnostic
	w := h.around(doc)
	add := func(e front.Diagnostic, severity lsp.DiagnosticSeverity, message, page string) {
		code, _ := json.Marshal(e.ID)
		d := lsp.Diagnostic{
			Severity: &severity, Source: "tealgo", Code: code, Message: message,
			CodeDescription: &lsp.CodeDescription{Href: lsp.URI(site + page)},
		}
		if e.File != "" && e.File != w.name {
			w.elsewhere(&d, doc, e)
		} else {
			d.Range = span(doc, e.Offset, tokenEnd(doc.Text(), e.Offset))
		}
		out = append(out, d)
	}
	errs, found := h.build(w, doc)
	for _, e := range errs {
		add(e, lsp.SeverityError, e.Reason, "INTRINSICS.md#diagnostics")
	}
	for _, f := range found {
		severity, page := lsp.SeverityWarning, "VET.md#rules"
		switch {
		case f.Style:
			severity, page = lsp.SeverityHint, "VET.md#style"
		case f.Hint:
			severity = lsp.SeverityInformation
		}
		add(f.Diagnostic, severity, f.Reason+". Repair: "+f.Repair, page)
	}
	return out, nil
}

// ordinary tells a file of a Go program from a contract without its directive.
// Contracts are in testdata, where Go does not compile them, or have at least
// one directive.
func ordinary(file, text string) bool {
	in := slices.Contains(strings.Split(path.Dir(file), "/"), "testdata")
	return strings.HasSuffix(file, "_test.go") || !in && len(directives([]byte(text))) == 0
}

func (h *handler) build(w *workspace, doc *document.Document) (errs front.Errors, found []front.Finding) {
	defer func() {
		// Without this a crash would leave the previous diagnostics in place.
		if r := recover(); r != nil {
			found, errs = nil, front.Errors{{Line: 1, Col: 1, ID: "internal", Reason: fmt.Sprintf("the compiler crashed on this file, please report it: %v", r)}}
		}
	}()
	options := compiler.Options{Templates: h.values(w.file), AVM: h.avm, Module: w.module, Vet: true}
	var err error
	if w.shared != "" {
		err = compiler.Check(w.shared, options)
	} else {
		var a *compiler.Artifact
		if a, err = compile(w.name, []byte(doc.Text()), options); err == nil {
			found = slices.Concat(a.Vet, a.Style)
		}
	}
	errors.As(err, &errs)
	return errs, found
}

// values finds the template values of a file. The longest matching key wins.
func (h *handler) values(file string) map[string]string {
	best := ""
	for key := range h.templates {
		if len(key) > len(best) && strings.HasSuffix("/"+file, "/"+key) {
			best = key
		}
	}
	return h.templates[best]
}

// CodeAction offers tealgo fix for a file that has the form of the preview.
func (h *handler) CodeAction(_ context.Context, p *lsp.CodeActionParams) ([]lsp.CodeAction, error) {
	doc, ok := h.open.Get(p.TextDocument.URI)
	about := slices.DeleteFunc(slices.Clone(p.Context.Diagnostics), func(d lsp.Diagnostic) bool { return !strings.Contains(d.Message, "tealgo fix") })
	if !ok || len(about) == 0 {
		return nil, nil
	}
	old := doc.Text()
	fixed, err := fix.File(pathOf(doc.URI()), []byte(old), fix.Options{})
	if err != nil || string(fixed) == old {
		return nil, nil
	}
	kind := lsp.CodeActionQuickFix
	return []lsp.CodeAction{{Title: "Rewrite this file as tealgo fix does", Kind: &kind, Diagnostics: about, Edit: &lsp.WorkspaceEdit{
		Changes: map[lsp.DocumentURI][]lsp.TextEdit{doc.URI(): {{Range: span(doc, 0, len(old)), NewText: string(fixed)}}}}}}, nil
}

// Formatting is gofmt. It returns no edits for a text that does not parse.
func (h *handler) Formatting(_ context.Context, p *lsp.DocumentFormattingParams) ([]lsp.TextEdit, error) {
	doc, ok := h.open.Get(p.TextDocument.URI)
	if !ok {
		return nil, nil
	}
	old := doc.Text()
	formatted, err := format.Source([]byte(old))
	// gofmt turns a mistyped directive such as "//tealgo: method" into an
	// ordinary comment, and its error would disappear with it.
	if err != nil || !slices.Equal(directives([]byte(old)), directives(formatted)) {
		return nil, nil
	}
	was, now := strings.SplitAfter(old, "\n"), strings.SplitAfter(string(formatted), "\n")
	start, end := 0, len(old)
	for len(was) > 0 && len(now) > 0 && was[0] == now[0] {
		start += len(was[0])
		was, now = was[1:], now[1:]
	}
	for len(was) > 0 && len(now) > 0 && was[len(was)-1] == now[len(now)-1] {
		end -= len(was[len(was)-1])
		was, now = was[:len(was)-1], now[:len(now)-1]
	}
	if len(was) == 0 && len(now) == 0 {
		return nil, nil
	}
	return []lsp.TextEdit{{Range: span(doc, start, end), NewText: strings.Join(now, "")}}, nil
}

func directives(src []byte) (list []string) {
	for line := range bytes.Lines(src) {
		if line = bytes.TrimSpace(line); bytes.HasPrefix(line, []byte("//tealgo:")) {
			list = append(list, string(line))
		}
	}
	return list
}

// span converts byte offsets to the UTF-16 columns of the protocol.
func span(doc *document.Document, from, to int) lsp.Range {
	start, _ := doc.PositionAt(from)
	end, _ := doc.PositionAt(to)
	return lsp.Range{Start: start, End: end}
}

// tokenEnd finds the end of the token at an offset, within its line. The
// compiler reports only where a problem starts.
func tokenEnd(src string, from int) int {
	line, _, _ := strings.Cut(src[from:], "\n")
	for _, t := range tokens([]byte(line)) {
		return from + t.end
	}
	return from
}

type lexeme struct {
	tok       token.Token
	from, end int
	text      string
}

// tokens scans src without the semicolons that the scanner inserts.
func tokens(src []byte) (list []lexeme) {
	files := token.NewFileSet()
	file := files.AddFile("", -1, len(src))
	var s scanner.Scanner
	s.Init(file, src, func(token.Position, string) {}, scanner.ScanComments)
	for {
		pos, tok, text := s.Scan()
		if tok == token.EOF {
			return list
		}
		if tok == token.SEMICOLON && text != ";" {
			continue
		}
		if text == "" {
			text = tok.String()
		}
		from := file.Offset(pos)
		end := from
		for i := 0; i < len(text) && end < len(src); end++ {
			if src[end] == text[i] { // the scanner leaves out carriage returns
				i++
			}
		}
		list = append(list, lexeme{tok, from, end, text})
	}
}
