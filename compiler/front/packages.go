package front

import (
	"cmp"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"io/fs"
	"path"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/stdlib"
)

// Module holds the packages that a contract can import.
type Module struct {
	Path  string // import path of the root directory
	Files fs.FS  // the root directory. It must not lead out of it
	Dir   string // where Files is on this machine, if anywhere. It only helps editors and tests
	File  string // path of the contract below the root, if known. No program that it embeds can need it

	sum func() ([]Copy, error) // the lines of SumFile, if they are read once, see Once
}

// Source is one file of a build. Positions in programs, maps and manifests
// count through the contract and then the other files in order, with one byte
// between two of them.
type Source struct {
	Name    string // file name of the contract, path below the root for others
	Package string // import path, empty for the contract
	Text    []byte
	Start   int   // position of the first byte
	Copy    *Copy // its line in SumFile, if it was found there
}

var errNoModule = errors.New("no directory above has a go.mod with a module path")

const irregular = "%s is not a regular file"

// unreadable keeps the cause alone, because the whole error can name a path of
// this machine.
func unreadable(name string, err error) error {
	var at *fs.PathError
	if errors.As(err, &at) {
		err = at.Err
	}
	return fmt.Errorf("cannot read %s: %w", name, err)
}

// inside refuses a directory that belongs to another module, whose own build
// would find other files under the same paths.
func (m *Module) inside(dir string) error {
	for ; dir != "."; dir = path.Dir(dir) {
		if _, err := fs.ReadFile(m.Files, path.Join(dir, "go.mod")); err == nil {
			return fmt.Errorf("%s has a go.mod and is another module", dir)
		}
	}
	return nil
}

// Program reads the file of one contract or signature program.
func (m *Module) Program(name string) ([]byte, error) {
	if m == nil {
		return nil, errNoModule
	}
	if !fs.ValidPath(name) || path.Ext(name) != ".go" {
		return nil, errors.New("the path starts at the directory of go.mod, as in contracts/vault.go")
	}
	if err := m.inside(path.Dir(name)); err != nil {
		return nil, err
	}
	entries, err := fs.ReadDir(m.Files, path.Dir(name))
	if err != nil {
		return nil, unreadable(name, err)
	}
	at := slices.IndexFunc(entries, func(e fs.DirEntry) bool { return e.Name() == path.Base(name) })
	if at < 0 {
		return nil, unreadable(name, fs.ErrNotExist)
	}
	if !entries[at].Type().IsRegular() {
		return nil, fmt.Errorf(irregular, name)
	}
	text, err := fs.ReadFile(m.Files, name)
	if err != nil {
		return nil, unreadable(name, err)
	}
	return text, nil
}

// standard returns the name of a package that comes with the compiler.
func standard(importPath string) (string, bool) {
	name, ok := strings.CutPrefix(importPath, "tealgo/")
	return name, ok && !strings.Contains(name, "/")
}

// moved names the packages that left the standard library before the first release.
var moved = strings.Fields("chaintree commitment field31 hashchain hashsig hybrid ivrf kdf lottery merkle polynomial pqauth reedsolomon sampler sortedset transparency")

// experiments names the packages that left CryptoLab for x/exp. A copy of one
// in the module of a contract still builds, whatever its path is.
var experiments = strings.Fields("contingent fairshare matching netting quota reserves rewards")

// renamed explains why a package is missing under its old path.
func renamed(importPath string, err error) error {
	dir, name := path.Split(importPath)
	if path.Base(dir) != "cryptolab" || !slices.Contains(experiments, name) {
		return err
	}
	return fmt.Errorf("%s has moved: cryptolab/%s is now x/exp/%s in the repository of TealGo. Import it from there, see x/exp/README.md", importPath, name, name)
}

// Package reads the files of one package, sorted by name.
func (m *Module) Package(importPath string) ([]Source, error) {
	if name, ok := standard(importPath); ok {
		if !fs.ValidPath(name) || name == "." {
			return nil, fmt.Errorf("invalid standard package %q", importPath)
		}
		text, err := stdlib.Read(name)
		if err != nil && slices.Contains(moved, name) {
			return nil, fmt.Errorf("%s is experimental and not in the standard library. Run tealgo get github.com/AlgoNode/tealgo-cryptolab/%s in the module of the contract and import it by that path", name, name)
		}
		if err != nil {
			return nil, fmt.Errorf("unknown standard package %q", importPath)
		}
		return []Source{{Name: "stdlib/_src/" + name + ".go", Package: importPath, Text: text}}, nil
	}
	if m == nil {
		return nil, errNoModule
	}
	dir, ok := strings.CutPrefix(importPath, m.Path+"/")
	if !ok || !fs.ValidPath(dir) || dir == "." {
		if list, err := m.copied(importPath); list != nil || err != nil {
			return list, err
		}
		return nil, renamed(importPath, fmt.Errorf("only packages below %s/ can be imported, and those that tealgo get has copied", m.Path))
	}
	if err := m.inside(dir); err != nil {
		return nil, err
	}
	entries, err := fs.ReadDir(m.Files, dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, renamed(importPath, unreadable(dir, err))
	}
	if err != nil {
		return nil, unreadable(dir, err)
	}
	var list []Source
	for _, e := range entries {
		name := path.Join(dir, e.Name())
		if !gofile(e.Name()) {
			continue
		}
		if !e.Type().IsRegular() {
			return nil, fmt.Errorf(irregular, name)
		}
		text, err := fs.ReadFile(m.Files, name)
		if err != nil {
			return nil, unreadable(name, err)
		}
		list = append(list, Source{Name: name, Package: importPath, Text: text})
	}
	if list == nil {
		return nil, fmt.Errorf("%s has no .go file", dir)
	}
	return list, nil
}

// pack is the contract or one package. A name of its declarations is unique in
// the build with the prefix, which is empty for the contract.
type pack struct {
	path, name, prefix string
	decls              map[string]bool
	owners             map[string]bool // types with methods
	open               bool            // its imports are being loaded
	bad                bool            // some file or import failed, so names may be missing
}

type source struct {
	Source
	file *ast.File
	pack *pack
}

// parse adds one file to the build. It returns nil after an error.
func (u *unit) parse(s Source, p *pack) *source {
	s.Start = u.files.Base() - 1
	bad := func(offset int, id, reason string) *source {
		u.errs = append(u.errs, At(s.Name, s.Text, offset, id, reason))
		return nil
	}
	if !utf8.Valid(s.Text) {
		return bad(0, "E_INPUT", "source is not valid UTF-8")
	}
	file, err := parser.ParseFile(u.files, s.Name, s.Text, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		var list scanner.ErrorList
		if errors.As(err, &list) && len(list) > 0 {
			// Only the offset ignores line comments.
			e := slices.MinFunc(list, func(a, b *scanner.Error) int { return a.Pos.Offset - b.Pos.Offset })
			return bad(e.Pos.Offset, "E_PARSE", e.Msg)
		}
		return bad(0, "E_PARSE", err.Error())
	}
	ungroup(file)
	out := &source{s, file, p}
	u.sources = append(u.sources, out)
	return out
}

// ungroup makes a declaration of its own from each type of a group.
func ungroup(file *ast.File) {
	var list []ast.Decl
	for _, d := range file.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.TYPE || !g.Lparen.IsValid() || len(g.Specs) == 0 {
			list = append(list, d)
			continue
		}
		for _, s := range g.Specs {
			list = append(list, &ast.GenDecl{Doc: s.(*ast.TypeSpec).Doc, TokPos: s.Pos(), Tok: token.TYPE, Specs: []ast.Spec{s}})
		}
	}
	file.Decls = list
}

// home returns the source that holds a position.
func (u *unit) home(pos token.Pos) *source {
	i := len(u.sources) - 1
	for i > 0 && int(pos) <= u.sources[i].Start {
		i--
	}
	return u.sources[i]
}

// sym returns the unique name of what an identifier means at package level. An
// identifier that is no such name gets one that nothing has.
func (u *unit) sym(id *ast.Ident) string {
	if name, ok := u.symbols[id]; ok {
		return name
	}
	return u.home(id.Pos()).pack.prefix + id.Name
}

// owned returns the unique name of a callee that its package declares, or "".
// Such a declaration hides a built-in of that name.
func (u *unit) owned(callee ast.Expr) string {
	if x, ok := callee.(*ast.IndexExpr); ok {
		callee = x.X
	}
	if id, ok := callee.(*ast.Ident); ok && u.taken[u.sym(id)] {
		return u.sym(id)
	}
	return ""
}

// library loads an imported package and everything that it imports.
func (u *unit) library(importPath string, at token.Pos) *pack {
	if p := u.packs[importPath]; p != nil {
		if p.open {
			u.report(at, "E_CYCLE", "package %s imports itself", importPath)
		}
		return p
	}
	p := &pack{path: importPath, name: path.Base(importPath), open: true}
	u.packs[importPath] = p
	defer func() { p.open = false }()
	errs := len(u.errs)
	files, err := u.module.Package(importPath)
	if err != nil {
		u.report(at, "E_INPUT", "cannot import %s: %s", importPath, err)
	}
	var list []*source
	for _, f := range files {
		s := u.parse(f, p)
		if s == nil {
			continue
		}
		if name := s.file.Name; len(list) == 0 {
			p.name = name.Name
		} else if name.Name != p.name {
			u.report(name.Pos(), "E_NAME", "package %s is called %s in another file", importPath, p.name)
		}
		u.directives(s)
		list = append(list, s)
	}
	p.prefix = p.name + "."
	for _, other := range u.packs {
		// The functions that the compiler writes are called avm.Join, for example.
		if other != p && other.prefix == p.prefix || p.name == "avm" {
			p.prefix = importPath + "."
		}
	}
	if len(u.sources) > 0 && u.sources[0].pack.owners[p.name] {
		p.prefix = importPath + "." // Owner.Name is a method of the contract
	}
	p.bad = len(u.errs) > errs
	u.enter(p, list)
	return p
}

// enter resolves the imports of a package and adds its declarations to those
// of the packages that it needs.
func (u *unit) enter(p *pack, list []*source) {
	p.decls, p.owners = map[string]bool{}, map[string]bool{}
	for _, s := range list {
		for _, d := range s.file.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil {
					p.decls[d.Name.Name] = true
				} else if of, _ := receiver(d); of != nil {
					p.owners[of.Name] = true
				}
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					switch s := spec.(type) {
					case *ast.TypeSpec:
						p.decls[s.Name.Name] = true
					case *ast.ValueSpec:
						for _, id := range s.Names {
							p.decls[id.Name] = true
						}
					}
				}
			}
		}
	}
	for _, s := range list {
		u.link(s)
		u.syntax(s.file)
		u.decls = append(u.decls, s.file.Decls...)
	}
}

// link loads the imports of a file. It replaces each name that is qualified by
// an import with one identifier that covers the same text.
func (u *unit) link(s *source) {
	type use struct {
		*pack
		at   token.Pos
		used bool
	}
	names := map[string]*use{}
	for _, spec := range s.file.Imports {
		importPath, _ := strconv.Unquote(spec.Path.Value)
		if importPath == "errors" {
			u.report(spec.Pos(), "E_INPUT", "remove this import: errors.New is built in, like txn")
			continue
		}
		p := u.library(importPath, spec.Pos())
		name := p.name
		if spec.Name != nil {
			name = spec.Name.Name
		}
		switch {
		case spec.Name != nil && (name == "_" || name == "."):
			u.report(spec.Pos(), "E_SYNTAX", "an import cannot be blank or unqualified")
			continue
		case reserved(name):
			u.report(spec.Pos(), "E_NAME", "%s cannot be declared, import the package under another name", name)
		case names[name] != nil:
			u.report(spec.Pos(), "E_NAME", "%s is already imported", name)
		}
		names[name] = &use{pack: p, at: spec.Pos()}
		u.taken[s.pack.prefix+name] = true
	}
	for _, d := range s.file.Decls {
		replace(reflect.ValueOf(d), func(x *ast.SelectorExpr) ast.Expr {
			id, _ := x.X.(*ast.Ident)
			if id == nil || names[id.Name] == nil {
				return nil
			}
			from := names[id.Name]
			from.used = true
			out := &ast.Ident{NamePos: x.Pos(), Name: string(s.Text[int(x.Pos())-1-s.Start : int(x.End())-1-s.Start])}
			u.symbols[out] = from.prefix + x.Sel.Name
			switch {
			case from.bad:
			case !from.decls[x.Sel.Name]:
				u.report(x.Sel.Pos(), "E_NAME", "package %s has no %s", from.path, x.Sel.Name)
			case !x.Sel.IsExported():
				u.report(x.Sel.Pos(), "E_NAME", "%s is not exported by package %s", x.Sel.Name, from.path)
			}
			return out
		})
	}
	for name, p := range names {
		if !p.used && !p.bad {
			u.report(p.at, "E_NAME", "package %s is imported and not used", name)
		}
	}
}

// replace offers every qualified expression below v to f, innermost first, and
// puts the result in its place. go/ast can only visit nodes, and the function
// that also replaces them is in a module that the compiler does not need
// otherwise.
func replace(v reflect.Value, f func(*ast.SelectorExpr) ast.Expr) {
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			replace(v.Elem(), f)
		}
	case reflect.Interface:
		replace(v.Elem(), f)
		if x, ok := v.Interface().(*ast.SelectorExpr); ok {
			if to := f(x); to != nil {
				v.Set(reflect.ValueOf(to))
			}
		}
	case reflect.Struct:
		for i := range v.NumField() {
			replace(v.Field(i), f)
		}
	case reflect.Slice:
		for i := range v.Len() {
			replace(v.Index(i), f)
		}
	}
}

var contractForm = regexp.MustCompile(`^//tealgo:(app|lsig)( |$)`)

// shared checks the directive of a package. A package has nothing else that a
// contract would have to declare itself, above all no entry points.
func (u *unit) shared(s *source) {
	var found []*ast.Comment
	for _, c := range cmp.Or(s.file.Doc, &ast.CommentGroup{}).List {
		if strings.HasPrefix(c.Text, prefix) {
			found = append(found, c)
		}
	}
	switch {
	case len(found) == 0:
		u.report(s.file.FileStart, "E_DIRECTIVE", "missing //tealgo:package before the package clause")
	case contractForm.MatchString(found[0].Text):
		u.report(found[0].Pos(), "E_DIRECTIVE", "a contract cannot be imported")
	case versioned(found[0]) != "":
		u.versionError(found[0].Pos(), versioned(found[0]))
	case len(found) > 1 || found[0].Text != prefix+"package":
		u.report(found[0].Pos(), "E_DIRECTIVE", "expected one //tealgo:package")
	}
}

// Check checks a package without a contract.
func Check(importPath string, values map[string]string, target *avm.Target, module *Module, build Builder) error {
	u := newUnit(values, target, module, build)
	u.library(importPath, token.NoPos)
	if err := u.failures(); err != nil {
		return err
	}
	u.declare()
	u.bodies()
	u.cycles()
	u.unread()
	if len(u.errs) == 0 {
		u.lengths(nil)
	}
	return u.failures()
}
