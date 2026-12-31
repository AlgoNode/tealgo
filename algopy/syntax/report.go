package syntax

import (
	"fmt"
	"slices"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/front"
)

// Unsupported is the diagnostic for a part of the language that this compiler
// does not know yet. The others are those of docs/INTRINSICS.md.
const Unsupported = "E_UNSUPPORTED"

// Reporter collects the errors of one program.
type Reporter struct {
	File *File
	errs []failure
}

// failure is an error with its place in the whole program.
type failure struct {
	at int
	front.Diagnostic
}

// bail unwinds to the nearest guard after an error.
type bail struct{}

// Report records an error at a node or a span.
func (r *Reporter) Report(node any, id, format string, args ...any) {
	at, ok := node.(avm.Span)
	if !ok {
		at.Start = r.File.Start(node)
	}
	p := r.File.Part(at.Start)
	r.errs = append(r.errs, failure{at.Start, front.At(p.Name, p.Text, at.Start-p.Start, id, fmt.Sprintf(format, args...))})
}

// NoTemplate records that a value from outside has no template. The error names
// it, so that a project can keep one set of values for many sources.
func (r *Reporter) NoTemplate(name string) {
	r.Report(avm.Span{}, "E_NAME", "no template is named %q", name)
	r.errs[len(r.errs)-1].Template = name
}

// Fail records an error and leaves the step that Guard runs.
func (r *Reporter) Fail(node any, id, format string, args ...any) {
	r.Report(node, id, format, args...)
	panic(bail{})
}

// Guard runs one independent step so that later steps can still report. It
// tells whether the step came to its end.
func (r *Reporter) Guard(step func()) (ok bool) {
	defer func() {
		if e := recover(); e != nil {
			if _, expected := e.(bail); !expected {
				panic(e)
			}
			ok = false
		}
	}()
	step()
	return true
}

// Failures returns all errors in the order of the source, or nil.
func (r *Reporter) Failures() error {
	if len(r.errs) == 0 {
		return nil
	}
	slices.SortStableFunc(r.errs, func(a, b failure) int { return a.at - b.at })
	var all front.Errors
	for _, e := range slices.Compact(r.errs) {
		all = append(all, e.Diagnostic)
	}
	return all
}
