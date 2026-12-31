package main

import (
	"go/scanner"
	"go/token"
	"strings"
)

// Scan the editor buffer with Go's lexer, including incomplete edits. Send
// plain text to the UI so a pasted comment can never turn into HTML.
type fragment struct {
	Kind string
	Text string
}

func highlight(source string) []fragment {
	// Keep rendering responsive on unusually large pasted files. The native
	// text area remains available even when coloring is skipped.
	if len(source) > 128<<10 {
		return nil
	}
	var s scanner.Scanner
	file := token.NewFileSet().AddFile("editor.go", -1, len(source))
	s.Init(file, []byte(source), func(token.Position, string) {}, scanner.ScanComments)
	var parts []fragment
	last := 0
	for {
		pos, t, lit := s.Scan()
		if t == token.EOF {
			break
		}
		var kind string
		switch {
		case t == token.COMMENT:
			kind = "comment"
			if strings.HasPrefix(lit, "//tealgo:") {
				kind = "directive"
			}
		case t.IsKeyword():
			kind = "keyword"
		case t == token.IDENT:
			if token.IsExported(lit) {
				kind = "symbol"
			} else {
				switch lit {
				case "uint8", "uint16", "uint32", "uint64", "uint128", "uint256", "uint512", "bool", "bytes", "address", "string":
					kind = "type"
				}
			}
		case t.IsLiteral():
			kind = "literal"
		}
		if kind == "" {
			continue
		}
		start := file.Offset(pos)
		if start > last {
			parts = append(parts, fragment{Text: source[last:start]})
		}
		last = start + len(lit)
		parts = append(parts, fragment{Kind: kind, Text: source[start:last]})
	}
	if last < len(source) {
		parts = append(parts, fragment{Text: source[last:]})
	}
	return parts
}
