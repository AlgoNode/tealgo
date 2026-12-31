package syntax

import (
	"fmt"
	"reflect"
	"strings"
	"unicode"

	"github.com/tamnd/gopapy/lex"
	"github.com/tamnd/gopapy/parser"
)

// Depth is how deep the parts of a source can stand inside of each other:
// brackets, operands, statements. PuyaPy ends with a RecursionError at about 300.
// The parser, the checker and the lowering call themselves for each level, and
// the stack of a Go program cannot be caught when it is full.
const Depth = 1000

// Size is the most bytes of one source. Every operator is a level for the parser
// before there is a tree to measure, so the size bounds these.
const Size = 1 << 20

func deep(what string) string {
	return fmt.Sprintf("the source is too complex: more than %d %s inside of each other", Depth, what)
}

// brackets looks through the text and its tokens before the parser does. It reports
// brackets that are too deep, and a bytes literal with a character that is not
// ASCII, which the tree does not show.
func (f *File) brackets() *Error {
	text := string(f.Text)
	if len(text) > Size {
		return &Error{0, fmt.Sprintf("the source is too long: more than %d bytes", Size)}
	}
	if zero := strings.IndexByte(text, 0); zero >= 0 {
		return &Error{zero, "the source has a zero byte, write it as \\x00"} // Python reads no such file
	}
	open, done := 0, 0
	count := func(s string) bool {
		for _, c := range s {
			switch c {
			case '(', '[', '{':
				if open++; open > Depth {
					return false
				}
			case ')', ']', '}':
				open = max(open-1, 0)
			}
		}
		return true
	}
	for tokens := lex.NewIndent(lex.NewScanner(f.Text, "")); ; {
		t, err := tokens.Next()
		if err != nil { // the parser finds it too, or has another opinion
			if !count(text[done:]) {
				return &Error{done, deep("brackets")}
			}
			return nil
		}
		if t.Kind == lex.EOF || t.Kind == lex.ENDMARKER {
			return nil
		}
		at := t.Pos.Offset
		done = max(done, min(at+len(t.Value), len(text)))
		switch t.Kind {
		case lex.LPAREN, lex.LBRACK, lex.LBRACE, lex.RPAREN, lex.RBRACK, lex.RBRACE:
			if !count(t.Value) {
				return &Error{at, deep("brackets")}
			}
		case lex.STRING:
			prefix := strings.ToLower(t.Value[:strings.IndexAny(t.Value, `'"`)])
			if strings.ContainsAny(prefix, "ft") {
				before := open
				if !count(t.Value) {
					return &Error{at, deep("brackets")}
				}
				open = before
			}
			if strings.Contains(prefix, "b") && strings.ContainsFunc(t.Value, wide) {
				return &Error{at, "bytes can only contain ASCII characters, write the others as \\x and two digits"}
			}
		}
	}
}

func wide(r rune) bool { return r > unicode.MaxASCII }

// levels reports the first node of a tree that stands too deep.
func (f *File) levels(body any, words *soft) *Error {
	var bad *Error
	var walk func(v reflect.Value, at parser.Pos, left int)
	walk = func(v reflect.Value, at parser.Pos, left int) {
		switch v.Kind() {
		case reflect.Interface:
			if !v.IsNil() {
				walk(v.Elem(), at, left)
			}
		case reflect.Slice:
			for i := 0; i < v.Len() && bad == nil; i++ {
				walk(v.Index(i), at, left)
			}
		case reflect.Pointer:
			if v.IsNil() || v.Elem().Kind() != reflect.Struct || v.Type().Elem().PkgPath() == "math/big" {
				return
			}
			s := v.Elem()
			if p := s.FieldByName("P"); p.IsValid() {
				at = p.Interface().(parser.Pos)
			}
			if left == 0 {
				bad = &Error{f.offset(words.place(at)), deep("expressions or statements")}
				return
			}
			for i := 0; i < s.NumField() && bad == nil; i++ {
				if s.Field(i).Kind() != reflect.Struct {
					walk(s.Field(i), at, left-1)
				}
			}
		}
	}
	walk(reflect.ValueOf(body), parser.Pos{Line: 1}, Depth)
	return bad
}
