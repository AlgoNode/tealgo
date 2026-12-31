package compiler

import (
	"bytes"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/front"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// Debug holds what the AVM debugger of the Algorand Foundation needs to show a
// build in its sources. Its format is a source map of version 3 with one group
// for each program counter, and pc_events beside it for calls and texts.
type Debug struct {
	Files map[string][]byte // the maps and copies of standard packages, by path
	Maps  map[string]string // the file of a map by the hash that a trace has for the program

	views map[string]*view // by the same hash
}

// view is a map before it is written.
type view struct {
	Sources []string         `json:"sources"`
	Events  map[string]event `json:"pc_events"`
	places  map[int]spot
	size    int
}

// spot is a position as the debugger counts, all from zero.
type spot struct{ source, line, column int }

// DebugFiles describes the programs of a build and of all that it embeds. The
// maps name the sources by their way from dir, where the caller puts the files.
// The contract is in file, and module has the packages that it imports.
func (a *Artifact) DebugFiles(dir, file string, module *front.Module) (*Debug, error) {
	d := &Debug{Files: map[string][]byte{}, Maps: map[string]string{}, views: map[string]*view{}}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	// Children first, so that a name of the contract itself wins.
	for _, e := range append(slices.Clone(a.embeds), &embedded{Artifact: a}) {
		main, prefix := file, ""
		if e.Child != nil {
			main, prefix = filepath.Join(module.Dir, filepath.FromSlash(e.File)), e.name()
		}
		sources := []string{}
		for i, s := range e.Artifact.App.Sources {
			at := main
			if strings.HasPrefix(s.Package, "tealgo/") {
				d.Files[s.Name] = s.Text // is only inside the compiler
				sources = append(sources, s.Name)
				continue
			} else if i > 0 {
				at = filepath.Join(module.Dir, filepath.FromSlash(s.Name))
			}
			if at, err = filepath.Abs(at); err != nil {
				return nil, err
			}
			if near, err := filepath.Rel(dir, at); err == nil { // not from one drive to another
				at = near
			}
			sources = append(sources, filepath.ToSlash(at))
		}
		for part := range e.Size {
			v, err := e.view(part, sources)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", part, err)
			}
			sum := sha512.Sum512_256(e.Files[part+".bin"])
			hash, name := base64.StdEncoding.EncodeToString(sum[:]), prefix+part+".tealgo.map"
			d.views[hash], d.Maps[hash] = v, name
			if d.Files[name], err = v.text(); err != nil {
				return nil, err
			}
		}
	}
	return d, nil
}

// name tells apart the maps of embedded programs, also of one file with several
// template values.
func (e *embedded) name() string {
	base := strings.TrimSuffix(path.Base(e.File), ".go")
	return fmt.Sprintf("%s.%.8s.", base, digest(e.Files["manifest.json"]))
}

// Refused gives the map of a program for one trace that ends in code without a
// place, such as the block of an error that several assertions share. There it
// has the place that led to this end. Counters are all that the trace has for
// the program, in their order. It returns nil if the map in Files does.
func (d *Debug) Refused(hash string, counters []int) ([]byte, error) {
	v := d.views[hash]
	from := len(counters) - 1
	for from >= 0 && v != nil && !v.has(counters[from]) {
		from--
	}
	if from < 0 || from == len(counters)-1 {
		return nil, nil
	}
	own := *v
	own.places = maps.Clone(v.places)
	for _, pc := range counters[from+1:] {
		if !slices.Contains(counters[:from], pc) { // it had another reason to be there before
			own.places[pc] = v.places[counters[from]]
		}
	}
	return own.text()
}

// registry is a sources.avm.json, in which the debugger finds the map of a
// program.
type registry struct {
	Sources []registered `json:"txn-group-sources"`
}

type registered struct {
	Map  *string `json:"sourcemap-location"` // null: the developer wants none
	Hash string  `json:"hash"`
}

// Registry is the text of the sources.avm.json beside the files.
func (d *Debug) Registry() ([]byte, error) {
	r := registry{}
	for _, hash := range slices.Sorted(maps.Keys(d.Maps)) {
		name := d.Maps[hash]
		r.Sources = append(r.Sources, registered{&name, hash})
	}
	return json.MarshalIndent(r, "", "  ")
}

// JoinRegistry puts the maps of one sources.avm.json into another, whose text
// can be empty. Prefix is the way between their directories, with a slash at the
// end. A program that both have gets the map of the added one.
func JoinRegistry(text, added []byte, prefix string) ([]byte, error) {
	var into, from registry
	if len(bytes.TrimSpace(text)) > 0 {
		if err := json.Unmarshal(text, &into); err != nil {
			return nil, err
		}
	}
	if err := json.Unmarshal(added, &from); err != nil {
		return nil, err
	}
	for _, e := range from.Sources {
		if e.Map != nil {
			at := prefix + *e.Map
			e.Map = &at
		}
		if i := slices.IndexFunc(into.Sources, func(x registered) bool { return x.Hash == e.Hash }); i >= 0 {
			into.Sources[i] = e
		} else {
			into.Sources = append(into.Sources, e)
		}
	}
	return json.MarshalIndent(into, "", "  ")
}

// event is what the debugger knows of one instruction beside its place. Every
// instruction needs one, even an empty one.
type event struct {
	Op   string `json:"op"`
	Call string `json:"callsub,omitempty"` // opens a frame with this name
	Ret  bool   `json:"retsub,omitempty"`  // closes it
}

// view turns the source map of a program into that of the debugger, which steps
// steps from one place to the next.
//
// A place is a line, at its first letter. Our own map is finer, but then a line
// takes many steps, and a breakpoint only stops at the first of its parts. The
// text of the operation has what the line does not tell. Behind a call the
// place is the end of the line, or a breakpoint would stop there twice.
//
// Code without a known place gets none, and the debugger passes over it: shared
// routines, whose rows have the place of their first use, and the block of a
// logged error with several places.
func (a *Artifact) view(part string, sources []string) (*view, error) {
	var m struct {
		Instructions []struct {
			PC         []int
			Start, End int
			Synthetic  string
			Argument   []int // a parameter of the method, before its body runs
			Places     [][2]int
		}
	}
	if err := json.Unmarshal(a.Files[part+".map.json"], &m); err != nil {
		return nil, err
	}
	entry := a.App.Approval
	if part == "clear" {
		entry = a.App.Clear
	}
	shared, notes := routines(entry), map[string]string{}
	code, label := []avm.Ins{}, ""
	for _, in := range a.code[part] {
		if in.Label != "" {
			label = in.Label
			continue
		}
		if label != "" {
			notes[label], label = in.Note, ""
		}
		code = append(code, in)
	}
	v := &view{sources, map[string]event{}, map[int]spot{}, len(a.Files[part+".bin"])}
	called := -1 // position of the line that has just made a call
	for i, in := range code {
		row := m.Instructions[i]
		if len(row.PC) != 2 {
			return nil, fmt.Errorf("instruction %d has no program counter", i)
		}
		e := event{Op: a.operation(in), Ret: in.Op == "retsub"}
		if in.Op == "callsub" {
			e.Call = strings.TrimPrefix(in.Imm[0], "f_")
			if note := notes[in.Imm[0]]; note != "" && note != "parameters" {
				e.Call = note
			}
		}
		for _, p := range row.Places {
			if in.Message == "" {
				break // the prefix, which all errors share
			}
			s, line := a.line(p[0])
			e.Op += fmt.Sprintf(", from %s:%d", path.Base(s.Name), 1+bytes.Count(s.Text[:line], []byte("\n")))
		}
		v.Events[strconv.Itoa(row.PC[0])] = e
		at := row.Start
		if len(row.Argument) == 2 {
			at = row.Argument[0]
		}
		if row.Start == row.End || row.Places != nil || shared[role{in.Span, in.Note}] {
			continue
		}
		s, start := a.line(at)
		text, _, _ := bytes.Cut(s.Text[start:], []byte("\n"))
		column := len(text) - len(bytes.TrimLeft(text, " \t"))
		if called == s.Start+start {
			column = len(utf16.Encode([]rune(string(text))))
		} else {
			called = -1
		}
		if in.Op == "callsub" {
			called = s.Start + start
		}
		file := slices.IndexFunc(a.App.Sources, func(x front.Source) bool { return x.Start == s.Start })
		v.places[row.PC[0]] = spot{file, bytes.Count(s.Text[:start], []byte("\n")), column}
	}
	return v, nil
}

func (v *view) has(pc int) bool {
	_, ok := v.places[pc]
	return ok
}

func (v *view) text() ([]byte, error) {
	groups, last := make([]string, v.size), spot{}
	for pc := range groups {
		if at, ok := v.places[pc]; ok {
			groups[pc] = "A" + vlq(at.source-last.source) + vlq(at.line-last.line) + vlq(at.column-last.column)
			last = at
		}
	}
	return encode(struct {
		Version  int      `json:"version"`
		Names    []string `json:"names"`
		Mappings string   `json:"mappings"`
		Offset   int      `json:"op_pc_offset"`
		*view
	}{3, []string{}, strings.Join(groups, ";"), 0, v})
}

// line finds the source of a position and the start of its line there.
func (a *Artifact) line(position int) (front.Source, int) {
	s := a.App.Source(position)
	return s, 1 + bytes.LastIndexByte(s.Text[:position-s.Start], '\n')
}

// operation is the text of an instruction with the variable that it moves or
// the message of an assertion.
func (a *Artifact) operation(in avm.Ins) string {
	text := strings.SplitN(a.Target.Text([]avm.Ins{in}), "\n", avm.Header+2)[avm.Header]
	if len(text) > 200 {
		text = text[:200] + "..."
	}
	from, ok := in.Origin.(*ir.Instr)
	switch {
	case in.Message != "":
		text += " // " + in.Message
	case ok && from.Local != nil && (in.Op == "load" || in.Op == "store") && !strings.HasPrefix(from.Local.Name, "."):
		text += " // " + from.Local.Name
	}
	return text
}

// role is the place and the note that all code of one routine has.
type role struct {
	span avm.Span
	note string
}

// routines finds the code that the compiler makes once for several places.
func routines(entry *ir.Func) map[role]bool {
	calls, order := map[*ir.Func]int{}, []*ir.Func{}
	var visit func(*ir.Func)
	visit = func(f *ir.Func) {
		for _, b := range f.Blocks {
			for _, in := range b.Code {
				if in.Op == ir.OpCall {
					if calls[in.Callee]++; calls[in.Callee] == 1 {
						order = append(order, in.Callee)
						visit(in.Callee)
					}
				}
			}
		}
	}
	if entry != nil {
		visit(entry)
	}
	shared := map[role]bool{}
	for again := true; again; {
		again = false
		for _, f := range order {
			if f.Blocks[0].Code == nil || f.Blocks[0].Code[0].Note == "" || calls[f] < 2 {
				continue
			}
			for _, b := range f.Blocks {
				for _, in := range b.Code {
					shared[role{in.Span, in.Note}] = true
					// What only a shared routine calls is shared as well.
					if in.Op == ir.OpCall && calls[in.Callee] < 2 {
						calls[in.Callee], again = 2, true
					}
				}
			}
		}
	}
	return shared
}

// vlq writes a number of a source map: five bits a letter, low ones first, and
// the sign in the lowest. No maintained Go package writes these maps.
func vlq(n int) (out string) {
	const letters = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	u := n << 1
	if n < 0 {
		u = -n<<1 | 1
	}
	for ; u > 31; u >>= 5 {
		out += string(letters[32|u&31])
	}
	return out + string(letters[u])
}
