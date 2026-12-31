// Package front checks one contract with the packages that it imports and
// lowers it to TGIR.
package front

import (
	"cmp"
	"fmt"
	"go/token"
	"slices"
	"sort"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// Diagnostic is one stable build failure.
type Diagnostic struct {
	File      string
	Line, Col int
	Offset    int
	ID        string
	Reason    string
	Template  string // whose value from outside is the cause, if any
}

func (d Diagnostic) String() string {
	return fmt.Sprintf("%s:%d:%d: %s: %s", d.File, d.Line, d.Col, d.ID, d.Reason)
}

// Errors is a sorted, nonempty list from the first failing stage.
type Errors []Diagnostic

func (e Errors) Error() string {
	var lines []string
	for _, d := range e {
		lines = append(lines, d.String())
	}
	return strings.Join(lines, "\n")
}

// stages orders the diagnostic registry in docs/INTRINSICS.md.
var stages = map[string]int{
	"E_INPUT": 1, "E_PARSE": 1, "E_SYNTAX": 1, "E_DIRECTIVE": 1,
	"E_NAME": 2, "E_CYCLE": 2,
	"E_ROUTE": 3, "E_ABI": 3, "E_SCHEMA": 3,
	"E_TYPE": 4, "E_FLOW": 4, "E_INNER": 4, "E_CLEAR": 4, "E_READONLY": 4,
	"E_TARGET": 5, "E_STACK": 5, "E_LAYOUT": 5, "E_SIZE": 5, "E_VERIFY": 5,
}

// bail unwinds to the nearest statement or declaration after an error.
type bail struct{}

// At makes a diagnostic for a byte of the source.
func At(file string, src []byte, offset int, id, reason string) Diagnostic {
	before := string(src[:min(offset, len(src))])
	line, col := strings.Count(before, "\n")+1, len(before)-strings.LastIndex(before, "\n")
	return Diagnostic{File: file, Line: line, Col: col, Offset: len(before), ID: id, Reason: reason}
}

// At makes a diagnostic for a position of the build.
func (a *App) At(position int, id, reason string) Diagnostic {
	s := a.Source(position)
	return At(s.Name, s.Text, position-s.Start, id, reason)
}

// Source returns the file that holds a position of the build.
func (a *App) Source(position int) Source {
	i := len(a.Sources) - 1
	for i > 0 && position < a.Sources[i].Start {
		i--
	}
	return a.Sources[i]
}

func (u *unit) report(pos token.Pos, id, format string, args ...any) {
	if stages[id] == 0 {
		panic("unregistered diagnostic " + id)
	}
	p := token.Position{Line: 1, Column: 1}
	if pos.IsValid() {
		p = u.files.PositionFor(pos, false)
	}
	for i, x := range args {
		if t, ok := x.(ir.Type); ok {
			args[i] = shown(t)
		}
	}
	u.errs = append(u.errs, Diagnostic{File: p.Filename, Line: p.Line, Col: p.Column, Offset: p.Offset, ID: id, Reason: fmt.Sprintf(format, args...)})
}

func (u *unit) fail(pos token.Pos, id, format string, args ...any) {
	u.report(pos, id, format, args...)
	panic(bail{})
}

// guard runs one independent step so that later steps can still report.
func (u *unit) guard(step func()) (ok bool) {
	defer func() {
		if e := recover(); e != nil {
			if _, expected := e.(bail); !expected {
				panic(e)
			}
			ok, u.stopped = false, true
		}
	}()
	step()
	return true
}

// failures keeps the first failing stage by file and offset without repeats. A
// step that stopped has left something out, so no build may go on without a
// reason for it.
func (u *unit) failures() error {
	if len(u.errs) == 0 && u.stopped {
		u.report(u.start(), "E_VERIFY", "the compiler left out a part of the source without a reason, please report this")
	}
	if len(u.errs) == 0 {
		return nil
	}
	// A text of another version breaks many rules, and one repair is for all.
	if len(u.others) == 0 && u.mixed() {
		u.versionError(u.appAt, preview)
	}
	if len(u.others) > 0 {
		u.errs = slices.DeleteFunc(u.errs, func(d Diagnostic) bool { return !slices.Contains(u.others, d.Reason) })
	}
	first := 99
	for _, d := range u.errs {
		first = min(first, stages[d.ID])
	}
	var out Errors
	for _, d := range u.errs {
		if stages[d.ID] == first {
			out = append(out, d)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return cmp.Or(cmp.Compare(out[i].File, out[j].File), out[i].Offset-out[j].Offset, cmp.Compare(out[i].ID, out[j].ID)) < 0
	})
	unique := out[:1]
	for _, d := range out[1:] {
		if d != unique[len(unique)-1] {
			unique = append(unique, d)
		}
	}
	return unique
}

// pos turns the start of a span back into a source position.
func (u *unit) pos(offset int) token.Pos { return token.Pos(offset + 1) }

// start is the place of a diagnostic about the whole contract.
func (u *unit) start() token.Pos { return u.pos(0) }

func (u *unit) span(from, to token.Pos) avm.Span {
	return avm.Span{Start: max(int(from)-1, 0), End: max(int(to)-1, 0)}
}
