package asm

import "strings"

// token is a word of a line. The text of a macro keeps the place of its use.
type token struct {
	text       string
	start, end int // bytes of the file
}

// lex splits a line into words at spaces, tabs and semicolons, which are words
// of their own, and leaves out the comment. Slashes are digits of base64: they
// start no comment in the word after base64 or b64, nor inside the parentheses
// of base64(...). A string ends at the first quote without a backslash before
// it, so the listing "a\\" followed by more words is one string without an end.
// The reference assembler reads it in the same way.
func lex(line string, base int) []token {
	var out []token
	for i := 0; i < len(line); {
		if line[i] == ' ' || line[i] == '\t' {
			i++
			continue
		}
		digits := len(out) > 0 && (out[len(out)-1].text == "base64" || out[len(out)-1].text == "b64")
		start := i
		switch {
		case line[i] == ';':
			i++
			out = append(out, token{";", base + start, base + i})
			continue
		case line[i] == '"':
			for i++; i < len(line) && (line[i] != '"' || line[i-1] == '\\'); {
				i++
			}
			i = min(i+1, len(line))
		}
		inside := false
		for ; i < len(line) && !strings.ContainsRune(" \t;", rune(line[i])); i++ {
			switch word := line[start:i]; {
			case line[i] == '(' && (word == "base64" || word == "b64"):
				inside = true
			case line[i] == ')':
				inside = false
			}
			if !digits && !inside && strings.HasPrefix(line[i:], "//") {
				break
			}
		}
		if i > start {
			out = append(out, token{line[start:i], base + start, base + i})
		}
		if i < len(line) && line[i] == '/' { // a comment
			break
		}
	}
	return out
}
