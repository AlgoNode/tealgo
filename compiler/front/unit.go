package front

import (
	"cmp"
	"go/ast"
	"go/token"
	"slices"
	"strconv"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// Route is one externally visible signature or bare call.
type Route struct {
	Signature string // empty for a bare route
	Selector  string
	Bindings  []Binding
	Readonly  bool
	Trailing  bool
	RawResult bool // the result is logged without a check
	RawInputs []int
	Open      []string // what it changes without a test of the caller, see openly
	Foreign   []string // the separate reference lists that it reads, see foreign
	At        int      // directive offset
}

// Reserve is the storage schema of one scope.
type Reserve struct {
	Minimum  [2]int // slots counted from descriptors
	Reserved [2]int
	Explicit bool
}

// Slot is one declared storage key, or the common prefix of a map.
type Slot struct {
	Name, Scope, Key string
	Type             ir.Type
	KeyType          ir.Type // of a map
	Foreign          bool    // used only for boxes of other applications
	Package          string  // import path, empty for the contract
	symbol           string  // unique in the build
	own              bool    // used for a box of this one
	unsure           bool    // used for an application that could be this one
	at, keyAt        token.Pos
}

// MaxExtra is the largest number of extra program pages.
const MaxExtra = 7

// App is a checked application.
type App struct {
	Approval      *ir.Func
	Clear         *ir.Func // nil for the version-only program
	Global, Local Reserve
	Extra         int
	Fits          bool // Extra follows from the size of the programs
	Miss, Action  string
	Manual        bool
	Routes        []Route
	Slots         []Slot
	Scratch       []int      // slots that the source names, in order
	Events        []Event    // sorted by name
	Language      string     // empty for TealGo
	Templates     []Template // sorted by name
	Later         []Later    // sorted by name
	Interface     object     // ARC-56 description, nil without a declared route
	Partial       []string   // what the description may not list completely
	Signature     *Signature // set for a signature program, which is Approval
	Sources       []Source   // the contract first
	Programs      []*Child   // what the source embeds, without repeats
	Failures      []Failure  // the declared errors, sorted by name

	entries    []checked // see Vet
	exceptions []*exception
	types      []*Finding // see constantTypes
	styles     []*Finding
}

type function struct {
	decl *ast.FuncDecl
	fn   *ir.Func
	bad  bool     // the signature did not resolve
	wire []string // canonical type of each parameter

	results []*ast.Ident // names of the results, if they have any

	method  bool // its receiver is the first parameter
	pointer bool // and its last result, see change

	generic *generic // of a function with type parameters, whose fn never runs
}

type unit struct {
	target *avm.Target
	files  *token.FileSet
	file   *ast.File // the contract
	errs   []Diagnostic
	marks  map[*ast.FuncDecl][]directive
	opts   options
	appAt  token.Pos
	others []string // the errors of files of another version

	implementsAt token.Pos
	claims       []string // the standards of the implements directive
	consts       map[string]ir.Const
	slots        map[string]*Slot
	order        []*Slot
	funcs        map[string]*function
	types        map[string]*ast.TypeSpec // records
	open         map[string]bool          // records being resolved
	names        map[string]bool          // see occupied
	rsa          map[*ir.Value]measured   // operands of the RSA checks, see measure
	stopped      bool                     // a step ended early, see guard
	broken       map[string]bool          // declared names whose definition failed
	direct       map[string]token.Pos
	taken        map[string]bool

	remotes  map[string]remote    // interfaces of other applications
	events   map[*ir.Instr]Event  // logged by these instructions
	steps    map[ast.Expr]figured // values of compute while stays asks for all parts of one expression
	replaced map[*ir.Instr]bool   // deletes of a box that is stored again at once
	mapped   map[*ir.Instr]bool   // state accesses through a declared map

	signs     bool                 // a signature program, not an application
	values    map[string]string    // template values by template name
	templates map[string]string    // constant names by template name
	laters    map[string]*Later    // values that are filled in after the build
	layouts   map[ir.Type]*layout  // of records and arrays
	checks    map[routine]*ir.Func // shared by all uses
	lax       bool                 // spare bits behind bools can have any value, see Codec

	module  *Module
	build   Builder
	sources []*source             // the contract first
	packs   map[string]*pack      // by import path
	decls   []ast.Decl            // of all sources, packages before their importers
	symbols map[*ast.Ident]string // of qualified names, see sym
	structs map[string]string     // records that the interface describes, by name

	embedded map[string]*Child // by the name that the source gives them
	children []*Child

	constants map[string]*constant     // by name
	untyped   map[string]*ast.BasicLit // number constants without a type, as literals
	renames   bool                     // some number type has a name, see erase
	same      map[*ir.Value]*ir.Value  // what a converted value was before

	lowering *body                // of the function in progress, see varies
	kinds    map[*ir.Local]string // of transactions, pay and so on, see passes
	still    bool                 // only a constant can stand here, see constantly

	aliases map[string]*alias // second names of types

	failed   map[string]*Failure // declared errors
	limits   map[string]ast.Expr // declared constraints
	bound    map[string]ir.Type  // type parameters of the function in progress
	stands   map[ir.Type]ir.Type // types behind those of a trial
	split    map[ir.Type]bool    // those of a trial whose constraint has types over different ones
	trial    bool                // a generic function is checked, not compiled
	circular bool                // generic functions call each other in a circle

	selectors map[*function]string // of the routed methods

	regions []region                     // source loops
	targets map[*ast.BranchStmt]ast.Stmt // of break and continue with a label
	rejects map[*ir.Block]bool           // blocks that end in Reject()

	exceptions []*exception // exceptions to the static checks
}

var typeNames = map[string]bool{"bool": true, "byte": true, "uint8": true, "uint16": true, "uint32": true, "uint64": true,
	"uint128": true, "uint256": true, "uint512": true, "bytes": true, "string": true, "address": true, "biguint": true,
	"legacyuint": true, "cell": true, "Raw": true, "txn": true, "pay": true, "keyreg": true, "acfg": true, "axfer": true,
	"afrz": true, "appl": true, "account": true, "application": true, "asset": true}

// constructors gives the scope of each descriptor. A declaration of the source
// hides those that are not reserved.
var constructors = map[string]string{"Global": "global", "Local": "local", "BoxMap": "box",
	"GlobalMap": "global", "LocalMap": "local", "Box": "box", "Program": "program"}

func reserved(name string) bool {
	return closed[name] || typeNames[name] || token.IsKeyword(name)
}

var closed = map[string]bool{"true": true, "false": true, "nil": true, "iota": true, "Assert": true, "Reject": true, "Trap": true, "Template": true,
	"global": true, "app": true, "avm": true, "itxn": true, "Global": true, "Local": true, "BoxMap": true}

func newUnit(values map[string]string, target *avm.Target, module *Module, build Builder) *unit {
	return &unit{target: target, module: module, build: build, files: token.NewFileSet(), marks: map[*ast.FuncDecl][]directive{}, consts: map[string]ir.Const{},
		slots: map[string]*Slot{}, funcs: map[string]*function{}, types: map[string]*ast.TypeSpec{}, open: map[string]bool{}, broken: map[string]bool{},
		direct: map[string]token.Pos{}, taken: map[string]bool{}, opts: options{schema: map[string]*[2]int{}},
		values: values, templates: map[string]string{}, laters: map[string]*Later{}, layouts: map[ir.Type]*layout{}, checks: map[routine]*ir.Func{}, rejects: map[*ir.Block]bool{}, targets: map[*ast.BranchStmt]ast.Stmt{},
		remotes: map[string]remote{}, events: map[*ir.Instr]Event{}, mapped: map[*ir.Instr]bool{}, replaced: map[*ir.Instr]bool{},
		packs: map[string]*pack{}, symbols: map[*ast.Ident]string{}, structs: map[string]string{}, embedded: map[string]*Child{},
		constants: map[string]*constant{}, untyped: map[string]*ast.BasicLit{}, same: map[*ir.Value]*ir.Value{}, failed: map[string]*Failure{},
		limits: map[string]ast.Expr{}, rsa: map[*ir.Value]measured{}, stands: map[ir.Type]ir.Type{}, split: map[ir.Type]bool{}, selectors: map[*function]string{}, aliases: map[string]*alias{}, kinds: map[*ir.Local]string{}}
}

// Compile checks the contract in src and lowers it for a target. The values
// belong to its templates. The module holds the packages that it imports and
// the programs that it embeds. A failure is always of type Errors.
func Compile(name string, src []byte, values map[string]string, target *avm.Target, module *Module, build Builder) (*App, error) {
	u := newUnit(values, target, module, build)
	contract := &pack{}
	main := u.parse(Source{Name: name, Text: src}, contract)
	if main == nil {
		return nil, u.failures()
	}
	u.file = main.file
	u.directives(main)
	u.enter(contract, []*source{main})
	if err := u.failures(); err != nil {
		return nil, err
	}
	u.declare()
	app := &App{Extra: u.opts.extra, Miss: u.opts.miss, Action: u.opts.action}
	var entries []*entry
	if u.signs {
		u.signer(app)
		u.erase(app)
	} else {
		entries = u.entries(app)
		u.bodies()
		u.programs(app, entries)
		u.erase(app)
		u.builders(app)
		u.schema(app)
	}
	u.cycles()
	u.unread()
	if len(u.errs) == 0 {
		u.lengths(app)
	}
	if u.signs && len(u.errs) == 0 {
		u.decisions(app)
	}
	if err := u.failures(); err != nil {
		return nil, err
	}
	app.Later = u.laterValues()
	app.Templates, app.Programs, app.Failures = u.used(), u.children, u.declaredErrors()
	for _, s := range u.sources {
		app.Sources = append(app.Sources, s.Source)
	}
	app.Partial = u.partial(app)
	code := instructions(app.Approval.Blocks)
	if app.Clear != nil {
		code = append(code, instructions(app.Clear.Blocks)...)
	}
	code = reachable(code)
	app.Events = u.emitted(code)
	u.conform(app)
	for _, in := range code {
		if in.Op == "load" || in.Op == "store" {
			slot, _ := strconv.Atoi(in.Imm[0])
			app.Scratch = append(app.Scratch, slot)
		}
	}
	slices.Sort(app.Scratch)
	app.Scratch = slices.Compact(app.Scratch)
	if app.Manual {
		for i, r := range app.Routes {
			app.Routes[i].Foreign = foreignInputs(r.Signature)
		}
	} else {
		for _, e := range entries {
			i := slices.IndexFunc(app.Routes, func(r Route) bool { return r.At == e.route.At })
			if i < 0 {
				continue
			}
			app.Routes[i].Foreign = foreign(reachable(instructions(e.blocks)))
			if !e.route.Readonly {
				app.Routes[i].Open = openly(app.Approval, e.blocks, e.route.Bindings)
			}
		}
	}
	if len(app.Routes) > 0 {
		app.Interface = u.interfaceOf(app, entries)
	}
	app.entries, app.exceptions = u.checkable(app, entries), u.exceptions
	app.types, app.styles = u.constantTypes(), u.styles()
	return app, u.failures()
}

func (u *unit) claim(id *ast.Ident) {
	if id.Name == "_" || reserved(id.Name) {
		u.fail(id.Pos(), "E_NAME", "%s cannot be declared%s", id.Name, u.clash(id))
	}
	if u.taken[u.sym(id)] {
		u.fail(id.Pos(), "E_NAME", "%s is already declared%s%s", id.Name, u.clash(id), u.apart(id))
	}
	u.taken[u.sym(id)] = true
}

// declare collects package names first, so that source order is irrelevant.
func (u *unit) declare() {
	var constants []*constant
	var storage []*ast.ValueSpec
	var records, limits, remotes []*ast.Ident
	var seconds []*ast.TypeSpec
	var methods []*ast.FuncDecl
	interfaces := map[string]*ast.InterfaceType{}
	for _, d := range u.decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			u.label(d)
			if d.Recv != nil {
				methods = append(methods, d)
				continue
			}
			u.capital(d)
			u.guard(func() {
				if d.Name.Name == "init" || d.Name.Name == "main" {
					u.fail(d.Name.Pos(), "E_NAME", "%s cannot be declared", d.Name.Name)
				}
				u.claim(d.Name)
				f := &function{decl: d, fn: &ir.Func{Name: u.sym(d.Name)}}
				if d.Type.TypeParams != nil {
					f.generic = &generic{made: map[string]*function{}}
				}
				u.funcs[u.sym(d.Name)] = f
			})
		case *ast.GenDecl:
			if d.Tok == token.CONST {
				for _, c := range constantsOf(d) {
					u.guard(func() {
						if c.name.Name != "_" {
							u.claim(c.name)
							u.broken[u.sym(c.name)], u.constants[u.sym(c.name)] = true, c
						}
						constants = append(constants, c)
					})
				}
				continue
			}
			if s, ok := d.Specs[0].(*ast.TypeSpec); ok {
				u.guard(func() {
					u.claim(s.Name)
					if s.Assign.IsValid() {
						u.aliases[u.sym(s.Name)] = &alias{TypeSpec: s}
						seconds = append(seconds, s)
						return
					}
					if t, ok := s.Type.(*ast.InterfaceType); ok && unionOf(t) != nil {
						u.limits[u.sym(s.Name)] = unionOf(t)
						limits = append(limits, s.Name)
						return
					} else if ok {
						remotes = append(remotes, s.Name)
						interfaces[u.sym(s.Name)], u.remotes[u.sym(s.Name)] = t, remote{}
						return
					}
					u.types[u.sym(s.Name)] = s
					records = append(records, s.Name)
				})
				continue
			}
			for _, spec := range d.Specs {
				if s, ok := spec.(*ast.ValueSpec); ok {
					u.guard(func() {
						u.claim(s.Names[0])
						u.broken[u.sym(s.Names[0])] = true
						storage = append(storage, s)
						if call, _ := u.laterCall(s.Values[0]); call != nil {
							u.laters[u.sym(s.Names[0])] = &Later{} // for the messages about types, which come first
						}
					})
				}
			}
		}
	}
	u.unalias()
	for _, d := range methods {
		u.guard(func() { u.attach(d) })
	}
	for _, id := range records {
		u.guard(func() { u.record(id) })
	}
	for _, id := range limits {
		u.guard(func() { u.limit(id) })
	}
	for _, s := range seconds {
		if _, ok := s.Type.(*ast.ArrayType); ok && !u.broken[u.sym(s.Name)] { // names are checked already
			u.guard(func() { u.typeOf(s.Type) })
		}
	}
	for _, id := range remotes {
		u.remote(u.sym(id), interfaces[u.sym(id)])
	}
	storage = slices.DeleteFunc(storage, func(s *ast.ValueSpec) bool {
		call, t := u.laterCall(s.Values[0])
		if call != nil {
			u.guard(func() { u.later(s, call, t) })
		}
		return call != nil
	})
	for _, c := range constants {
		u.guard(func() { u.define(c) })
	}
	u.unknown()
	keys := map[[2]string]bool{}
	for _, s := range storage {
		u.guard(func() { u.descriptor(s, keys) })
	}
	if len(u.errs) == 0 {
		// Something here names a later declaration that is no constant. That
		// one did not fail, so nothing has reported this one yet.
		for _, c := range constants {
			u.lost(c.name)
		}
		for _, s := range storage {
			u.lost(s.Names[0])
		}
	}
	for _, d := range u.decls {
		if f, ok := d.(*ast.FuncDecl); ok && u.funcs[u.sym(f.Name)] != nil && u.funcs[u.sym(f.Name)].decl == f {
			fn := u.funcs[u.sym(f.Name)]
			if fn.generic != nil {
				fn.bad = !u.guard(func() { u.parameters(fn) })
			} else {
				fn.bad = !u.guard(func() { u.signature(fn) })
			}
		}
	}
}

// lost reports a declaration that failed without a reason.
func (u *unit) lost(id *ast.Ident) {
	if u.broken[u.sym(id)] {
		u.report(id.Pos(), "E_TYPE", "%s needs a literal or a constant, not another name", id.Name)
	}
}

// typeOf resolves a type expression to one this build can lower.
func (u *unit) typeOf(e ast.Expr) ir.Type {
	switch x := e.(type) {
	case *ast.ArrayType:
		return u.arrayType(x, maxValue)
	case *ast.IndexExpr:
		u.fail(e.Pos(), "E_ABI", "a raw value is only a method input or its sole result")
	}
	id, ok := e.(*ast.Ident)
	if !ok {
		u.fail(e.Pos(), "E_TYPE", "expected a type")
	}
	if len(u.bound) > 0 {
		if t := u.bound[u.sym(id)]; t != "" {
			return t
		}
	}
	t := ir.Type(id.Name)
	if typeNames[id.Name] && (scalar(t) != nil || t == ir.Big || t == ir.Legacy) {
		return t
	}
	if u.types[u.sym(id)] != nil {
		return u.record(id)
	}
	if u.remotes[u.sym(id)] != nil {
		u.fail(id.Pos(), "E_TYPE", "%s is a remote interface, call one of its methods", id.Name)
	}
	if u.limits[u.sym(id)] != nil {
		u.fail(id.Pos(), "E_TYPE", "%s is a constraint for type parameters, not a type of values", id.Name)
	}
	if scalar(t) != nil && !u.taken[u.sym(id)] {
		return t
	}
	if !typeNames[id.Name] {
		if u.broken[u.sym(id)] && u.aliases[u.sym(id)] != nil {
			panic(bail{}) // a second name whose type is not known
		}
		if id.Name == "error" {
			u.fail(id.Pos(), "E_NAME", "unknown type error: a failure undoes the whole transaction group, so no error can be returned or stored")
		}
		u.fail(id.Pos(), "E_NAME", "unknown type %s%s", id.Name, u.unnamed(id.Name))
	}
	if abiTransactions[id.Name] {
		u.fail(id.Pos(), "E_ABI", "%s is only the type of a parameter: a transaction is no value that can be stored, returned or be a part of one", id.Name)
	}
	if abiReferences[id.Name] {
		u.fail(id.Pos(), "E_ABI", "%s is only a method input", id.Name)
	}
	if id.Name == "Raw" {
		u.fail(id.Pos(), "E_ABI", "Raw needs the type that it announces")
	}
	u.fail(id.Pos(), "E_ABI", "a %s is only a local value", id.Name)
	return ""
}

func (u *unit) literal(e ast.Expr) (ir.Const, bool) {
	switch e := e.(type) {
	case *ast.ParenExpr:
		return u.literal(e.X)
	case *ast.Ident:
		if e.Name == "true" || e.Name == "false" {
			c := ir.Const{Type: ir.Bool}
			if e.Name == "true" {
				c.Word = 1
			}
			return c, true
		}
		if lit := u.numeral(e); lit != nil {
			return u.literal(lit)
		}
	case *ast.BasicLit:
		if e = ordinal(e); e.Kind == token.FLOAT {
			u.fail(e.Pos(), "E_TYPE", "a decimal literal needs a place of a fixed-point type")
		}
		if e.Kind == token.INT {
			n, err := strconv.ParseUint(e.Value, 0, 64)
			if err != nil {
				u.fail(e.Pos(), "E_TYPE", "integer literal does not fit uint64")
			}
			return ir.Const{Type: ir.Uint, Word: n}, true
		}
		s, err := strconv.Unquote(e.Value)
		if err != nil || len(s) > 4096 {
			u.fail(e.Pos(), "E_TYPE", "byte literal exceeds 4096 bytes")
		}
		return ir.Const{Type: ir.Bytes, Data: s}, true
	}
	return ir.Const{}, false
}

func (u *unit) constant(s *ast.ValueSpec) {
	value, name := s.Values[0], u.template(s)
	t := u.typeOf(s.Type)
	if name != "" {
		value = u.given(name, t, value.Pos())
		defer func(n int) {
			for i := range u.errs[n:] {
				u.errs[n+i].Template = name
			}
		}(len(u.errs))
	}
	c, ok := u.number(value, t)
	if !ok {
		c, ok = u.known(value)
	}
	if !ok {
		u.fail(s.Values[0].Pos(), "E_SYNTAX", "constants need a literal value")
	}
	if name != "" && c.Type == base(t) {
		c.Type = t
	}
	if c.Type != t {
		u.fail(s.Values[0].Pos(), "E_TYPE", "want a %s literal, got %s", t, c.Type)
	}
	u.consts[u.sym(s.Names[0])] = c
	delete(u.broken, u.sym(s.Names[0]))
}

// missing stops at a name that is not declared or whose declaration failed, so
// that only the cause is reported. It returns for all others.
func (u *unit) missing(id *ast.Ident) {
	u.unfilled(id)
	if u.broken[u.sym(id)] {
		panic(bail{})
	}
	if !u.taken[u.sym(id)] {
		u.varies(id)
	}
	if !u.taken[u.sym(id)] && !reserved(id.Name) && !builtinIndex[id.Name] {
		u.fail(id.Pos(), "E_NAME", "%s is not declared%s", id.Name, u.unnamed(id.Name))
	}
}

func (u *unit) descriptor(s *ast.ValueSpec, keys map[[2]string]bool) {
	call := s.Values[0].(*ast.CallExpr)
	if u.namesError(call) {
		u.failure(s.Names[0], call)
		return
	}
	if u.embeds(call) {
		u.embed(s.Names[0], call)
		return
	}
	base, param := call.Fun, ast.Expr(nil)
	switch f := call.Fun.(type) {
	case *ast.IndexExpr:
		base, param = f.X, f.Index
	case *ast.IndexListExpr:
		base = f.X
	}
	id, ok := base.(*ast.Ident)
	if !ok || constructors[id.Name] == "" || !reserved(id.Name) && u.taken[u.sym(id)] {
		u.fail(call.Pos(), "E_SYNTAX", "expected a storage descriptor such as Global, Local or BoxMap")
	}
	if u.signs {
		u.fail(call.Pos(), "E_TARGET", "a signature program has no storage")
	}
	d := &Slot{Name: s.Names[0].Name, Scope: constructors[id.Name], at: call.Pos()}
	d.Package, d.symbol = u.home(d.at).Package, u.sym(s.Names[0])
	pair, _ := call.Fun.(*ast.IndexListExpr)
	mapped := strings.HasSuffix(id.Name, "Map")
	switch {
	case mapped && (pair == nil || len(pair.Indices) != 2 || len(call.Args) != 1):
		u.fail(call.Pos(), "E_TYPE", "%s needs a key type, a value type and a prefix", id.Name)
	case mapped:
		d.KeyType, param = u.wireType(pair.Indices[0]), pair.Indices[1]
	case param == nil || len(call.Args) != 1:
		u.fail(call.Pos(), "E_TYPE", "%s needs one type and one key", id.Name)
	}
	switch {
	case d.Scope == "box":
		d.Type = u.boxType(param)
	case mapped:
		d.Type = u.wireType(param)
	default:
		if d.Type = u.typeOf(param); !primitive(d.Type) {
			u.fail(param.Pos(), "E_TYPE", "%s cannot be stored%s", d.Type, unstored(d.Type))
		}
	}
	d.keyAt = call.Args[0].Pos()
	key := u.keyText(call.Args[0])
	if len(key) > 64 {
		u.fail(call.Args[0].Pos(), "E_SCHEMA", "key exceeds 64 bytes")
	}
	// Boxes of other applications can have the same names, see overlaps.
	if d.Scope != "box" && keys[[2]string{d.Scope, key}] {
		u.fail(call.Args[0].Pos(), "E_SCHEMA", "another %s descriptor already has this key", d.Scope)
	}
	keys[[2]string{d.Scope, key}] = true
	d.Key = key
	u.fits(call.Args[0].Pos(), d)
	u.slots[d.symbol] = d
	u.order = append(u.order, d)
	delete(u.broken, d.symbol)
}

func (u *unit) signature(owner *function) {
	d, f := owner.decl, owner.fn
	_, f.Library = standard(u.home(d.Pos()).Package)
	ok := true
	seen := map[string]bool{}
	for _, p := range d.Type.Params.List {
		ok = u.guard(func() {
			t, wire := u.parameter(d, p.Type)
			for _, id := range p.Names {
				if blank := id.Name == "_"; blank && len(u.marks[d]) > 0 {
					u.fail(id.Pos(), "E_NAME", "clients see the names of these parameters, so each needs one")
				} else if !blank && (reserved(id.Name) || seen[id.Name] || u.taken[u.sym(id)]) {
					u.fail(id.Pos(), "E_NAME", "parameter %s conflicts with another name%s", id.Name, u.clash(id))
				}
				seen[id.Name] = true
				l := &ir.Local{Name: id.Name, Type: t, Slot: len(f.Params)}
				if t == ir.Group {
					u.kinds[l] = wire
				}
				f.Params = append(f.Params, l)
				owner.wire = append(owner.wire, wire)
			}
		}) && ok
	}
	if d.Type.Results != nil {
		for _, r := range d.Type.Results.List {
			ok = u.guard(func() {
				for _, id := range r.Names {
					if id.Name == "_" || reserved(id.Name) || seen[id.Name] || u.taken[u.sym(id)] {
						u.fail(id.Pos(), "E_NAME", "result %s conflicts with another name%s", id.Name, u.clash(id))
					}
					seen[id.Name] = true
					owner.results = append(owner.results, id)
				}
				x, raw := r.Type.(*ast.IndexExpr)
				if marks := u.marks[d]; raw && len(d.Type.Results.List) == 1 && len(marks) > 0 && marks[0].kind == "method" {
					if r.Names != nil {
						u.fail(r.Pos(), "E_ABI", "a raw result has no name, return RawResult directly")
					}
					f.Results = append(f.Results, u.rawType(x, false))
					return
				}
				t := u.typeOf(r.Type)
				for range max(1, len(r.Names)) {
					f.Results = append(f.Results, t)
				}
			}) && ok
		}
	}
	if !ok {
		panic(bail{})
	}
	if owner.pointer {
		f.Results = append(f.Results, f.Params[0].Type)
	}
	f.Slots = len(f.Params)
}

// entry is one approval route family or the clear program.
type entry struct {
	blocks []*ir.Block // its code, once lowered
	*function
	route  Route
	bare   bool
	router bool
	tail   *layout // arguments 15 and up, when there are 16 or more
	events []Event
}

func (u *unit) entries(app *App) []*entry {
	var list []*entry
	var clear, router *entry
	names, bare := map[string]string{}, map[Binding]bool{}
	var firstRoute token.Pos
	declared := false // some approval entry exists, valid or not
	for _, d := range u.decls {
		f, ok := d.(*ast.FuncDecl)
		if !ok || len(u.marks[f]) == 0 || u.funcs[u.sym(f.Name)] == nil || u.funcs[u.sym(f.Name)].decl != f {
			continue
		}
		mark := u.marks[f][0]
		declared = declared || mark.kind != "clear"
		e := &entry{function: u.funcs[u.sym(f.Name)]}
		none := f.Type.Params.NumFields() == 0 && f.Type.Results.NumFields() == 0
		answers := f.Type.Params.NumFields() == 0 && len(e.fn.Results) == 1 && e.fn.Results[0] == ir.Bool
		if e.bad {
			continue
		}
		u.guard(func() {
			switch mark.kind {
			case "clear":
				if clear != nil {
					u.fail(mark.at.Pos(), "E_ROUTE", "only one clear program is allowed")
				}
				clear = e
				if mark.empty {
					if !none || f.Name.Name != "Clear" || len(f.Body.List) != 0 {
						u.fail(f.Pos(), "E_ROUTE", "version-only requires exactly func Clear() {}")
					}
				} else if !answers {
					u.fail(f.Pos(), "E_ROUTE", "clear takes no arguments and returns bool")
				}
			case "router":
				if router != nil {
					u.fail(mark.at.Pos(), "E_ROUTE", "only one router is allowed")
				}
				router, e.router = e, true
				if !answers {
					u.fail(f.Pos(), "E_ROUTE", "router takes no arguments and returns bool")
				}
				app.Manual = true
				for _, w := range u.marks[f][1:] {
					u.guard(func() { u.wire(app, w, names, bare) })
				}
				list = append(list, e)
			case "bare":
				firstRoute = mark.at.Pos()
				if !none {
					u.fail(f.Pos(), "E_ROUTE", "bare routes have no parameters or results")
				}
				e.bare = true
				u.bind(&e.route, u.marks[f], bare)
				list = append(list, e)
				app.Routes = append(app.Routes, e.route)
			case "method":
				firstRoute = mark.at.Pos()
				u.method(e, mark, names)
				u.selectors[e.function] = e.route.Selector
				u.bind(&e.route, u.marks[f], map[Binding]bool{})
				list = append(list, e)
				app.Routes = append(app.Routes, e.route)
			}
		})
	}
	if clear == nil {
		u.report(u.start(), "E_ROUTE", "exactly one //tealgo:clear function is required")
	} else if !u.marks[clear.decl][0].empty {
		app.Clear = &ir.Func{Name: "clear", Entry: true}
	}
	if !declared {
		u.report(u.start(), "E_ROUTE", "no approval route")
	}
	if router != nil {
		if firstRoute.IsValid() {
			u.report(firstRoute, "E_ROUTE", "a router excludes method and bare directives")
		}
		if u.opts.miss != "" || u.opts.action != "" {
			u.report(u.appAt, "E_ROUTE", "a router excludes the miss and action options")
		}
	}
	if clear != nil && app.Clear != nil {
		list = append(list, clear)
	}
	return list
}

func (u *unit) bind(r *Route, marks []directive, seen map[Binding]bool) {
	r.At = u.files.PositionFor(marks[0].at.Pos(), false).Offset
	for _, m := range marks {
		for _, b := range m.bind {
			if seen[b] {
				u.fail(m.at.Pos(), "E_ROUTE", "phase and action are already routed")
			}
			seen[b] = true
			r.Bindings = append(r.Bindings, b)
		}
	}
	r.Trailing, r.Readonly = marks[0].trailing, marks[0].readonly
}

func (u *unit) wire(app *App, w directive, names map[string]string, bare map[Binding]bool) {
	r := Route{}
	if w.sig != "bare" {
		name, err := checkSignature(w.sig)
		if err != nil {
			u.fail(w.at.Pos(), "E_ABI", "%s", err)
		}
		r.Signature, r.Selector = w.sig, selector(w.sig)
		if i := slices.IndexFunc(app.Routes, func(o Route) bool { return o.Signature == w.sig }); i >= 0 {
			for _, b := range w.bind {
				if slices.Contains(app.Routes[i].Bindings, b) {
					u.fail(w.at.Pos(), "E_ROUTE", "phase and action are already routed")
				}
			}
			app.Routes[i].Bindings = append(app.Routes[i].Bindings, w.bind...)
			return
		}
		u.unique(w.at.Pos(), name, r.Selector, names)
		bare = map[Binding]bool{}
	}
	u.bind(&r, []directive{w}, bare)
	app.Routes = append(app.Routes, r)
}

// unique rejects overloaded wire names and selectors with two meanings.
func (u *unit) unique(pos token.Pos, name, sel string, names map[string]string) {
	if _, dup := names[name]; dup {
		u.fail(pos, "E_ROUTE", "wire name %s is already routed", name)
	}
	for other, s := range names {
		if s == sel {
			u.fail(pos, "E_ROUTE", "selector %x collides with %s", sel, other)
		}
	}
	names[name] = sel
}

func (u *unit) method(e *entry, mark directive, names map[string]string) {
	name := u.wireName(e.decl.Name.Name, mark)
	if !methodName(name) {
		u.fail(e.decl.Name.Pos(), "E_ABI", "%s is not a valid wire name", name)
	}
	missing := func(field *ast.FieldList, found func(i int) bool) {
		i := 0
		for _, f := range field.List {
			if !found(i) {
				u.fail(f.Type.Pos(), "E_ABI", "%s has no wire encoding", u.typeOf(f.Type))
			}
			i += max(1, len(f.Names))
		}
	}
	missing(e.decl.Type.Params, func(i int) bool { return e.wire[i] != "" })
	if n := e.transactions(); n > 15 {
		u.fail(e.decl.Type.Params.Pos(), "E_ABI", "%d transaction arguments, at most 15 can precede a call", n)
	}
	var in []ir.Type
	for _, p := range e.fn.Params {
		if references[p.Type] != "" {
			in = append(in, "uint8")
		} else if p.Type != ir.Group {
			in = append(in, p.Type)
		}
	}
	if tail := in[min(14, len(in)):]; len(tail) > 1 {
		for _, t := range tail {
			if isRaw(t) {
				u.fail(e.decl.Type.Params.Pos(), "E_ABI", "a raw argument cannot be packed with others in the last slot")
			}
		}
		var err error
		if e.tail, err = u.tupleLayout(tail); err != nil {
			u.fail(e.decl.Type.Params.Pos(), "E_ABI", "%s", err)
		}
		u.layouts[ir.Type(e.tail.wire)] = e.tail
	}
	var out []string
	if len(e.fn.Results) > 0 {
		missing(e.decl.Type.Results, func(i int) bool { return u.layout(e.fn.Results[i]) != nil })
		if _, err := u.tupleLayout(e.fn.Results); err != nil {
			u.fail(e.decl.Type.Results.Pos(), "E_ABI", "%s", err)
		}
		e.route.RawResult = isRaw(e.fn.Results[0])
	}
	for _, t := range e.fn.Results {
		out = append(out, u.layout(t).wire)
	}
	result := "void"
	if len(out) == 1 {
		result = out[0]
	} else if len(out) > 1 {
		result = "(" + strings.Join(out, ",") + ")"
	}
	e.route.Signature = name + "(" + strings.Join(e.wire, ",") + ")" + result
	e.route.Selector = selector(e.route.Signature)
	u.unique(mark.at.Pos(), name, e.route.Selector, names)
}

func (u *unit) schema(app *App) {
	for _, scope := range []struct {
		name  string
		r     *Reserve
		limit int
	}{{"global", &app.Global, 64}, {"local", &app.Local, 16}} {
		imported := ""
		for _, d := range u.order {
			if d.Scope != scope.name {
				continue
			}
			imported = cmp.Or(imported, d.Package)
			if d.KeyType != "" && d.Package == "" && u.opts.schema[scope.name] == nil {
				u.report(d.at, "E_SCHEMA", "a map needs an explicit %s reservation", scope.name)
			}
			if base(d.Type) == ir.Uint {
				scope.r.Minimum[0]++
			} else {
				scope.r.Minimum[1]++
			}
		}
		scope.r.Reserved = scope.r.Minimum
		pos := u.appAt
		if want := u.opts.schema[scope.name]; want != nil {
			scope.r.Reserved, scope.r.Explicit = *want, true
			if want[0] < scope.r.Minimum[0] || want[1] < scope.r.Minimum[1] {
				u.report(pos, "E_SCHEMA", "%s reservation %d,%d is below the declared %d,%d", scope.name, want[0], want[1], scope.r.Minimum[0], scope.r.Minimum[1])
			}
		} else if imported != "" {
			u.report(pos, "E_SCHEMA", "package %s declares %s state, so the contract needs an explicit reservation of at least %s=%d,%d", imported, scope.name, scope.name, scope.r.Minimum[0], scope.r.Minimum[1])
		} else if at, direct := u.direct[scope.name]; direct {
			u.report(at, "E_SCHEMA", "a direct write needs an explicit %s reservation", scope.name)
		}
		if scope.r.Reserved[0]+scope.r.Reserved[1] > scope.limit {
			u.report(pos, "E_SCHEMA", "%s schema exceeds %d entries", scope.name, scope.limit)
		}
	}
	if app.Extra > MaxExtra {
		u.report(u.appAt, "E_SCHEMA", "at most seven extra pages are allowed")
	}
	for _, d := range u.order {
		d.Foreign = d.Foreign && !d.own
		app.Slots = append(app.Slots, *d)
		s := &app.Slots[len(app.Slots)-1]
		s.Type, s.KeyType = u.plainType(d.Type), u.plainType(d.KeyType)
	}
	u.overlaps()
}

// cycles rejects recursion, including between functions that no entry calls.
func (u *unit) cycles() {
	state := map[*ir.Func]int{}
	byFunc := map[*ir.Func]*function{}
	for _, f := range u.funcs {
		byFunc[f.fn] = f
	}
	var visit func(f *ir.Func)
	visit = func(f *ir.Func) {
		state[f] = 1
		for _, b := range f.Blocks {
			for _, in := range b.Code {
				if in.Op != ir.OpCall {
					continue
				}
				switch state[in.Callee] {
				case 0:
					visit(in.Callee)
				case 1:
					u.report(byFunc[in.Callee].decl.Name.Pos(), "E_CYCLE", "%s calls itself", in.Callee.Name)
				}
			}
		}
		state[f] = 2
	}
	for _, d := range u.decls {
		if f, ok := d.(*ast.FuncDecl); ok && u.funcs[u.sym(f.Name)] != nil {
			if fn := u.funcs[u.sym(f.Name)].fn; state[fn] == 0 {
				visit(fn)
			}
		}
	}
}
