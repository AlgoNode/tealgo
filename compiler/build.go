package compiler

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/backend"
	"github.com/AlgoNode/tealgo/compiler/front"
	"github.com/AlgoNode/tealgo/compiler/ir"
	"github.com/AlgoNode/tealgo/compiler/opt"
	"github.com/AlgoNode/tealgo/compiler/prove"
	"github.com/AlgoNode/tealgo/compiler/resource"
)

// pinned is the source of every accepted operation.
const pinned = "go-algorand ea4fb39a870de590de6a06064944d6fdb0a04f05"

// Options choose how a unit is built. The zero value is the default build.
type Options struct {
	Templates map[string]string // text of one literal for each template by name
	AVM       int               // program version of avm.Versions, or zero for 14
	Plain     bool              // leave out the optimizer
	Lookup    string            // one of Lookups, or empty for the first. Only the optimizer uses it
	Module    *front.Module     // the packages that the contract can import, see ModuleOf
	Vet       bool              // run the static checks, which change no file
}

// Lookups lists the ways to find a method: a cheaper one where it pays, a
// cheaper one wherever it saves units, and one match for all methods.
var Lookups = []string{"auto", "cheap", "match"}

// Artifact is one complete TealGo 0.9 build. Files maps names to contents.
type Artifact struct {
	App    *front.App
	Target *avm.Target
	Files  map[string][]byte
	Size   map[string]int // assembled bytes by program
	IR     string         // TGIR listing for debugging, not an output file
	Vet    []front.Finding
	Style  []front.Finding // the hints of tealgo vet on style, apart so that they fail no test
	// Unproved says what the proof of the optimized program found, if this is the
	// direct translation for that reason.
	Unproved string
	name     string
	plain    bool
	lookup   string // other than the default
	code     map[string][]avm.Ins
	embeds   []*embedded
	places   map[string][]int // of the values that are filled in later, by operand
}

// Build compiles one contract into its paired programs and metadata.
// It returns no partial artifact on failure.
func Build(name string, src []byte) (*Artifact, error) {
	return BuildWith(name, src, Options{})
}

// Check checks a package without a contract. Its templates are those
// of the options.
func Check(importPath string, options Options) error {
	target := avm.For(cmp.Or(options.AVM, avm.V14.Version))
	if target == nil {
		return fmt.Errorf("AVM %d is not one of %v", options.AVM, avm.Versions)
	}
	all := newBuilds(options)
	return front.Check(importPath, options.Templates, target, all.options.Module, all.embed)
}

// BuildWith is Build with options. The level never decides whether a program is
// accepted, except by its size.
func BuildWith(name string, src []byte, options Options) (*Artifact, error) {
	all := newBuilds(options)
	return all.build(name, src, all.options)
}

func (all *builds) build(name string, src []byte, options Options) (*Artifact, error) {
	name = filepath.Base(name)
	target, err := targetOf(name, options)
	if err != nil {
		return nil, err
	}
	app, err := front.Compile(name, src, options.Templates, target, options.Module, all.embed)
	if err != nil {
		return nil, err
	}
	var found []front.Finding
	if options.Vet {
		found = app.Vet()
	}
	a, err := all.finish(name, src, app, target, options)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(found, func(f front.Finding) bool { return f.Style })
	if i < 0 {
		i = len(found)
	}
	a.Vet, a.Style = found[:i:i], found[i:]
	return a, nil
}

// Vet runs the static checks on a unit without a complete build, see
// docs/VET.md. The hints on style come last. The error is that of a build, as far as it got.
func Vet(name string, src []byte, options Options) ([]front.Finding, error) {
	name, all := filepath.Base(name), newBuilds(options)
	target, err := targetOf(name, options)
	if err != nil {
		return nil, err
	}
	app, err := front.Compile(name, src, options.Templates, target, all.options.Module, all.embed)
	if err != nil {
		return nil, err
	}
	return app.Vet(), nil
}

// BuildApp builds an application that another front end checked and lowered.
// It must follow the rules of package front for its programs, and gets the
// same proofs. Only the options for the target and the optimizer count. The
// builds that app holds are among the others.
func BuildApp(name string, src []byte, app *front.App, options Options, others ...*Embedded) (*Artifact, error) {
	name = filepath.Base(name)
	target, err := targetOf(name, options)
	if err != nil {
		return nil, err
	}
	all := newBuilds(options)
	for i, e := range others {
		all.done[strconv.Itoa(i)] = e
	}
	return all.finish(name, src, app, target, options)
}

// failure is an error that belongs to no line.
func failure(name, id string, err error) error {
	return front.Errors{{File: name, Line: 1, Col: 1, ID: id, Reason: err.Error()}}
}

func targetOf(name string, options Options) (*avm.Target, error) {
	target := avm.For(cmp.Or(options.AVM, avm.V14.Version))
	if target == nil {
		return nil, failure(name, "E_TARGET", fmt.Errorf("AVM %d is not one of %v", options.AVM, avm.Versions))
	}
	return target, nil
}

// finish writes the direct translation if the optimized program fails its proof.
// The direct one has to pass the same proof and all other checks. So a mistake
// of the optimizer costs bytes and not a build. A crash stays a crash.
func (all *builds) finish(name string, src []byte, app *front.App, target *avm.Target, options Options) (*Artifact, error) {
	a, err := all.write(name, src, app, target, options, "")
	first, _ := err.(front.Errors)
	if options.Plain || len(first) == 0 || first[0].ID != "E_VERIFY" {
		return a, err
	}
	why := first[0].Reason
	if os.Getenv(Fallback) == "refuse" {
		first[0].Reason += ". No direct translation, because " + Fallback + "=refuse"
		return nil, first
	}
	options.Plain = true
	a, err = all.write(name, src, app, target, options, why)
	if second, _ := err.(front.Errors); len(second) > 0 {
		second[0].Reason += ". This is about the program without the optimizer. The optimized one failed its proof, please report this: " + why
	}
	return a, err
}

// Fallback names the variable of the environment that refuses a build instead
// of writing the direct translation, if its value is "refuse". The tests and
// scripts of this repository set it.
const Fallback = "TEALGO_FALLBACK"

// NoFallback is the error of a strict build with notes.
const NoFallback = "nothing is written, because --strict takes no program that is built without the optimizer after a failed proof, see docs/BUILD.md"

// Notes has a line for each program of the build that is the direct translation
// because the optimized one failed its proof.
func (a *Artifact) Notes() (notes []string) {
	add := func(name, why string) {
		if why != "" {
			notes = append(notes, fmt.Sprintf("note: %s is built without the optimizer, because the optimized program failed its proof. "+
				"This one passed it, does what the source says and takes more bytes and units. Please report this with the source: %s", name, why))
		}
	}
	for _, e := range a.embeds {
		add(e.File, e.Unproved)
	}
	add(a.name, a.Unproved)
	return notes
}

var optimize = opt.Program // tests plant mistakes here

func (all *builds) write(name string, src []byte, app *front.App, target *avm.Target, options Options, unproved string) (*Artifact, error) {
	var err error
	late := func(id string, err error) error { return failure(name, id, err) }
	how := cmp.Or(options.Lookup, Lookups[0])
	if !slices.Contains(Lookups, how) {
		return nil, late("E_TARGET", fmt.Errorf("lookup %q is not one of %q", how, Lookups))
	}
	var lookup opt.Lookup
	generate := func(entry *ir.Func) ([]avm.Ins, *ir.Func, ir.Fixed, error) { return optimize(entry, lookup) }
	if options.Plain {
		generate = func(entry *ir.Func) ([]avm.Ins, *ir.Func, ir.Fixed, error) {
			code, err := backend.Program(entry)
			return code, entry, nil, err
		}
	}
	out := &Artifact{App: app, Target: target, plain: options.Plain, Unproved: unproved, name: name, Files: map[string][]byte{}, Size: map[string]int{}, code: map[string][]avm.Ins{},
		embeds: all.within(app)}
	if how != Lookups[0] && !options.Plain {
		out.lookup = how
	}
	refused := map[*ir.Func]error{}
	if target.Limited {
		var entries []*ir.Func
		for _, entry := range []*ir.Func{app.Approval, app.Clear} {
			if entry != nil {
				refused[entry] = within(target, app, entry)
				entries = append(entries, entry)
			}
		}
		defer native(entries...)() // changes functions that both can share
	}
	if app.Signature == nil && !options.Plain && how != "match" {
		one, _ := target.Ops["match"].Cost(nil, nil)
		two, _ := target.Ops["match"].Cost([]string{"a"}, nil)
		lookup = opt.Lookup{Label: two - one, Force: how == "cheap", Clear: 1}
		if app.Clear != nil {
			// Its errors come up again after those of the approval program.
			if code, _, _, err := optimize(app.Clear, opt.Lookup{}); err == nil {
				program, _, _ := target.Encode(code)
				lookup.Clear = len(program)
			}
		}
	}
	programs := []struct {
		name  string
		entry *ir.Func
	}{{"approval", app.Approval}, {"clear", app.Clear}}
	if app.Signature != nil {
		programs = programs[:1]
		programs[0].name = "program"
	}
	for _, p := range programs {
		var code []avm.Ins
		if p.entry != nil {
			if p.name == "clear" {
				lookup = opt.Lookup{}
			}
			var of *ir.Func
			var fixed ir.Fixed
			if code, of, fixed, err = generate(p.entry); err != nil {
				if errors.Is(err, backend.ErrScratch) || errors.Is(err, avm.ErrStack) {
					return nil, late("E_STACK", err)
				}
				if errors.Is(err, avm.ErrFar) {
					return nil, late("E_LAYOUT", err)
				}
				return nil, late("E_VERIFY", err)
			}
			if err = refused[p.entry]; err != nil {
				return nil, err
			}
			if err = errors.Join(prove.Check(of, code, fixed), prove.Routes(p.entry, of)); err != nil {
				return nil, late("E_VERIFY", err)
			}
			out.IR += p.entry.String()
		}
		if app.Signature != nil {
			if err = readsAll(code, len(app.Signature.Args)); err != nil {
				return nil, late("E_VERIFY", err)
			}
			if len(app.Later) > 0 {
				code = places(app.Later, code)
			} else if code, err = salted(target, code); err != nil {
				return nil, late("E_LAYOUT", err)
			}
		}
		program, at, err := target.Encode(code)
		if err != nil {
			return nil, late("E_LAYOUT", err)
		}
		if err = target.Verify(program, code, at); err != nil {
			return nil, late("E_VERIFY", err)
		}
		file := p.name + ".bin"
		if len(app.Later) > 0 {
			if out.places, err = target.Holes(code); err != nil {
				return nil, late("E_VERIFY", err)
			}
			if app.Unfilled() {
				file, program[0] = unfilledFile, invalid
			} else if err = tested(app.Later, out.places, program, app.Signature != nil); err != nil {
				return nil, late("E_VERIFY", err)
			}
		}
		out.code[p.name], out.Size[p.name] = code, len(program)
		out.Files[file] = program
		out.Files[p.name+".teal"] = []byte(target.Text(code))
		if out.Files[p.name+".map.json"], err = sourceMap(app.Sources, code, at, p.entry); err != nil {
			return nil, late("E_VERIFY", err)
		}
	}
	if app.Signature != nil {
		if out.Size["program"] > maxSignature {
			return nil, late("E_SIZE", fmt.Errorf("the program has %d bytes, more than %d%s", out.Size["program"], maxSignature, out.shares()))
		}
		if out.Files["manifest.json"], err = signatureManifest(name, src, out); err != nil {
			return nil, late("E_VERIFY", err)
		}
		return out, nil
	}
	total := out.Size["approval"] + out.Size["clear"]
	pages := (total + avm.PageBytes - 1) / avm.PageBytes
	if app.Fits {
		app.Extra = min(max(pages, 1), front.MaxExtra+1) - 1
	}
	if pages > app.Extra+1 {
		return nil, late("E_SIZE", fmt.Errorf("approval %d and clear %d bytes need extra=%d, declared %d%s",
			out.Size["approval"], out.Size["clear"], pages-1, app.Extra, out.shares()))
	}
	if app.Interface != nil {
		if out.Files["contract.arc56.json"], err = encode(app.Interface); err != nil {
			return nil, late("E_VERIFY", err)
		}
	}
	if out.Files["manifest.json"], err = manifest(name, src, out); err != nil {
		return nil, late("E_VERIFY", err)
	}
	return out, nil
}

// within refuses operands that can be longer than the target takes. Newer
// versions would go on where this one traps, and a source has one meaning. The
// direct translation decides, so that the level does not matter.
func within(target *avm.Target, app *front.App, entry *ir.Func) error {
	if entry.Loose {
		return nil // Algorand Python checks each operand
	}
	code, err := backend.Program(entry)
	if err != nil {
		return err
	}
	var errs front.Errors
	for _, at := range resource.Oversized(target, code) {
		errs = append(errs, app.At(at.At.Start, "E_TARGET", at.Reason))
	}
	if len(errs) == 0 {
		return nil
	}
	return errs
}

func (a *Artifact) profile() string { return pinned + " " + a.Target.Profile }

// common adds what an application and a signature program can both have: a
// level other than the default, imports, declared errors and embedded programs.
func (a *Artifact) common(manifest object) {
	if imports := imports(a.App.Sources); len(imports) > 0 {
		manifest["imports"] = imports
	}
	if a.plain {
		manifest["optimize"] = 0
	}
	if a.Unproved != "" {
		manifest["fallback"] = a.Unproved
	}
	if a.lookup != "" {
		manifest["lookup"] = a.lookup
	}
	if len(a.App.Failures) > 0 {
		rows := []object{}
		for _, f := range a.App.Failures {
			rows = append(rows, object{"name": f.Name, "message": f.Message})
			if f.Package != "" {
				rows[len(rows)-1]["package"] = f.Package
			}
			if f.Log != "" {
				rows[len(rows)-1]["log"] = f.Log
			}
		}
		manifest["errors"] = rows
	}
	if len(a.embeds) > 0 {
		manifest["embeds"] = rows(a.embeds)
	}
}

// Version identifies this compiler in manifests.
const Version = front.Version

// Language is the version of TealGo that this compiler builds.
var Language = front.Language

// language is the one of a manifest.
func language(app *front.App) any {
	if app.Language != "" {
		return app.Language
	}
	return Language
}

type object map[string]any

// encode writes sorted keys, no insignificant whitespace and one final newline.
func encode(v any) ([]byte, error) {
	var out bytes.Buffer
	e := json.NewEncoder(&out)
	e.SetEscapeHTML(false)
	err := e.Encode(v)
	return out.Bytes(), err
}

// sourceMap describes each instruction by its half-open range of program
// counters and its line in the listing. Instructions with the same origin
// number carry out one operation. An assertion or a panic that needs no code has a row
// without program counters and line at the end. The start of a source tells
// which positions belong to it.
//
// Places with the same logged error share its instructions. Their rows have the
// first place as start and end, and all of them under places if there are
// several. The row of each jump to them has its own place and the text under
// log, so a trace of the run tells which one it was.
func sourceMap(sources []front.Source, code []avm.Ins, at []int, entry *ir.Func) ([]byte, error) {
	rows := []object{}
	type assertion struct {
		span    avm.Span
		message string
	}
	kept := map[assertion]bool{}
	origins := map[any]int{}
	line := avm.Header
	for i, in := range code {
		line++
		if in.Label != "" {
			continue
		}
		if _, ok := origins[in.Origin]; !ok {
			origins[in.Origin] = len(origins)
		}
		row := object{"pc": at[i : i+2], "line": line, "start": in.Span.Start, "end": in.Span.End, "origin": origins[in.Origin]}
		if in.Note != "" {
			row["synthetic"] = in.Note
		}
		if from, ok := in.Origin.(*ir.Instr); ok && from.Arg != (avm.Span{}) {
			row["argument"] = [2]int{from.Arg.Start, from.Arg.End}
		}
		if in.Places != nil {
			places := [][2]int{}
			for _, s := range in.Places {
				places = append(places, [2]int{s.Start, s.End})
			}
			row["places"] = places
		}
		if in.Fail != nil {
			row["log"] = in.Fail.Log
			kept[assertion{in.Fail.Span, in.Fail.Message}] = true
		}
		if in.Message != "" {
			row["message"] = in.Message
			kept[assertion{in.Span, in.Message}] = true
		}
		rows = append(rows, row)
	}
	seen := map[*ir.Func]bool{}
	var visit func(*ir.Func)
	visit = func(f *ir.Func) {
		seen[f] = true
		row := func(a assertion) {
			if a.message != "" && !kept[a] {
				kept[a] = true
				rows = append(rows, object{"start": a.span.Start, "end": a.span.End, "message": a.message})
			}
		}
		for _, b := range f.Blocks {
			for _, in := range b.Code {
				if in.Op == ir.OpCall && !seen[in.Callee] {
					visit(in.Callee)
				}
				row(assertion{in.Span, in.Message})
			}
			row(assertion{b.Span, b.Text})
		}
	}
	if entry != nil {
		visit(entry)
	}
	m := object{"format": 1, "source": sources[0].Name, "instructions": rows}
	if imports := imports(sources); len(imports) > 0 {
		m["imports"] = imports
	}
	return encode(m)
}

// imports lists the files of all packages that the contract needs.
func imports(sources []front.Source) []object {
	rows := []object{}
	for _, s := range sources[1:] {
		row := object{"name": s.Name, "package": s.Package, "sha256": digest(s.Text), "start": s.Start}
		if c := s.Copy; c != nil {
			row["module"], row["version"], row["digest"] = c.Module, c.Version, c.Digest
		}
		rows = append(rows, row)
	}
	return rows
}

func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

func digests(a *Artifact) object {
	hashes := object{}
	for file, data := range a.Files {
		hashes[file] = digest(data)
	}
	return hashes
}

func templates(app *front.App) []object {
	rows := []object{}
	for _, t := range app.Templates {
		rows = append(rows, object{"name": t.Name, "type": t.Type, "value": t.Value})
	}
	return rows
}

// access lists the instructions of both programs that use boxes of other
// applications, and the settings that they change for their own boxes.
func (a *Artifact) access() object {
	found := map[string]map[string]bool{"reads": {}, "writes": {}, "settings": {}}
	for _, in := range append(slices.Clone(a.code["approval"]), a.code["clear"]...) {
		switch {
		case in.Op == "app_params_set":
			found["settings"][in.Imm[0]] = true
		case !strings.HasPrefix(in.Op, "app_box_"):
		case slices.Contains(front.BoxWrites, in.Op):
			found["writes"][in.Op] = true
		default:
			found["reads"][in.Op] = true
		}
	}
	rows := object{}
	for kind, names := range found {
		if len(names) > 0 {
			rows[kind] = slices.Sorted(maps.Keys(names))
		}
	}
	return rows
}

func manifest(name string, src []byte, a *Artifact) ([]byte, error) {
	app := a.App
	actions := []string{"NoOp", "OptIn", "CloseOut", "ClearState", "UpdateApplication", "DeleteApplication"}
	routes := []object{}
	for _, r := range app.Routes {
		row := object{"create": []string{}, "call": []string{}, "readonly": r.Readonly, "trailing": r.Trailing}
		for _, b := range r.Bindings {
			phase := "call"
			if b.Create {
				phase = "create"
			}
			row[phase] = append(row[phase].([]string), actions[b.Action])
		}
		if r.RawResult {
			row["uncheckedResult"] = true
		}
		if r.RawInputs != nil {
			row["uncheckedInputs"] = r.RawInputs
		}
		if len(r.Foreign) > 0 {
			row["foreignArrays"] = r.Foreign
		}
		if len(r.Open) > 0 {
			row["uncheckedCaller"] = r.Open
		}
		if app.Manual {
			row["unverified"] = true // until replay
		}
		calls := []resource.Call{}
		for _, b := range r.Bindings {
			calls = append(calls, resource.Call{Routed: true, Selector: r.Selector, Phased: true, Create: b.Create, Action: uint64(b.Action)})
		}
		row["resources"] = resource.Analyze(a.Target, a.code["approval"], calls, avm.AppMode, text)
		if r.Signature != "" {
			row["signature"], row["selector"] = r.Signature, fmt.Sprintf("%x", r.Selector)
		}
		routes = append(routes, row)
	}
	scope := func(r front.Reserve) object {
		pair := func(n [2]int) object { return object{"uint": n[0], "bytes": n[1]} }
		return object{"minimum": pair(r.Minimum), "reserved": pair(r.Reserved), "explicit": r.Explicit}
	}
	slots := []object{}
	for _, s := range app.Slots {
		slots = append(slots, object{"name": s.Name, "scope": s.Scope, "keyHex": fmt.Sprintf("%x", s.Key), "type": s.Type})
		if s.KeyType != "" {
			slots[len(slots)-1]["keyType"] = s.KeyType
		}
		if s.Foreign {
			slots[len(slots)-1]["other"] = true
		}
		if s.Package != "" {
			slots[len(slots)-1]["package"] = s.Package
		}
	}
	policy := func(s string) string {
		if s == "" {
			return "trap"
		}
		return s
	}
	m := object{
		"format": 1, "language": language(app), "compiler": Version, "target": a.profile(), "avm": a.Target.Version, "table": a.Target.Table,
		"input": object{"name": name, "sha256": digest(src)},
		"salt":  "none", "extraPages": app.Extra, "bytes": a.Size, "pages": (a.Size["approval"] + a.Size["clear"] + avm.PageBytes - 1) / avm.PageBytes,
		"schema": object{"global": scope(app.Global), "local": scope(app.Local)},
		"slots":  slots, "routes": routes, "files": digests(a),
		"clearVersionOnly": app.Clear == nil,
		"arc56":            object{"partial": app.Partial},
		"resources": object{
			"approval": resource.Analyze(a.Target, a.code["approval"], nil, avm.AppMode, text),
			"clear":    resource.Analyze(a.Target, a.code["clear"], nil, avm.AppMode, text),
		},
	}
	a.common(m)
	if access := a.access(); len(access) > 0 {
		m["access"] = access
	}
	if len(app.Scratch) > 0 {
		m["exportedScratch"] = app.Scratch
	}
	if len(app.Events) > 0 {
		rows := []object{}
		for _, e := range app.Events {
			rows = append(rows, object{"signature": e.Signature, "selector": fmt.Sprintf("%x", e.Selector)})
		}
		m["events"] = rows
	}
	m["templates"] = templates(app)
	if app.Manual {
		m["interface"] = "manual"
	} else {
		m["interface"] = "generated"
		m["dispatch"] = object{"miss": policy(app.Miss), "action": policy(app.Action)}
	}
	return encode(m)
}
