package syntax

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/tamnd/gopapy/lex"
	"github.com/tamnd/gopapy/parser"
)

// soft holds what the text for the parser has different from the source.
//
// match and case are keywords only in some places. The parser decides that from
// the next token, and is wrong for "match (a + b) % 4:", "match - 1",
// "type case = int" and "case {**match}:". The end of the line decides: only a
// match statement ends with a colon. Such a statement gets a star before a
// subject that starts with a bracket, because the parser always reads "match *"
// as a statement. In the other places the word is replaced by one of the same
// length that the source does not have.
type soft struct {
	stars map[int]int       // the column of the star by line
	words map[string]string // the word of the source by the one instead
}

// other returns a name as long as the word that the text does not have.
func (s *soft) other(text, word string) string {
	for i := range 1000 {
		if name := fmt.Sprintf("z%0*d", len(word)-1, i); !strings.Contains(text, name) {
			s.words[name] = word
			return name
		}
	}
	return word
}

// read returns the text for the parser.
func (s *soft) read(text string) string {
	if !strings.Contains(text, "match") && !strings.Contains(text, "case") {
		return text
	}
	s.stars, s.words = map[int]int{}, map[string]string{}
	other := map[string]string{"match": s.other(text, "match"), "case": s.other(text, "case")}
	var out strings.Builder
	done := 0
	write := func(t lex.Token, word string, instead int) {
		out.WriteString(text[done:t.Pos.Offset] + word)
		done = t.Pos.Offset + instead
	}
	var line []lex.Token
	for tokens := lex.NewIndent(lex.NewScanner([]byte(text), "")); ; {
		t, err := tokens.Next()
		if err != nil || t.Kind == lex.ENDMARKER {
			break // the parser reports the error
		}
		if t.Kind == lex.INDENT || t.Kind == lex.DEDENT {
			continue
		}
		if t.Kind != lex.NEWLINE {
			line = append(line, t)
			continue
		}
		statement := line[len(line)-1].Kind == lex.COLON
		for i, t := range line {
			name := other[t.Value]
			switch {
			case i == 0 && t.Value == "match" && !statement,
				i > 0 && name != "" && line[i-1].Value == "type",
				i > 0 && name != "" && line[i-1].Kind == lex.DOUBLESTAR && line[0].Value == "case":
				write(t, name, len(name))
			case i == 1 && line[0].Value == "match" && statement && (t.Kind == lex.LPAREN || t.Kind == lex.LBRACK):
				s.stars[t.Pos.Line] = t.Pos.Col
				write(t, "*", 0)
			}
		}
		line = line[:0]
	}
	return out.String() + text[done:]
}

// place turns a place in the text for the parser into one in the source.
func (s *soft) place(p parser.Pos) parser.Pos {
	if star, ok := s.stars[p.Line]; ok && p.Col > star {
		p.Col--
	}
	return p
}

// restore gives a tree the names and places of the source.
func (s *soft) restore(body []parser.Stmt) {
	if s.stars == nil {
		return
	}
	move(reflect.ValueOf(body), s.place)
	name := func(at *string) {
		if word, ok := s.words[*at]; ok {
			*at = word
		}
	}
	Walk(body, func(node any) {
		switch n := node.(type) {
		case *parser.Name:
			name(&n.Id)
		case *parser.MatchMapping:
			name(&n.Rest)
		case *parser.Match:
			first := &n.Subject
			if t, ok := n.Subject.(*parser.Tuple); ok && len(t.Elts) > 0 {
				first = &t.Elts[0]
			}
			if e, ok := (*first).(*parser.Starred); ok && s.stars[e.P.Line] == e.P.Col {
				*first = e.Value
			}
		}
	})
}
