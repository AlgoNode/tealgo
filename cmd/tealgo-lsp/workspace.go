package main

import (
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"io/fs"
	"maps"
	"net/url"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/compiler/front"
	"github.com/owenrumney/go-lsp/document"
	"github.com/owenrumney/go-lsp/lsp"
)

// workspace is what surrounds a file: its Go module, in which the text of an
// open file counts instead of the saved one.
type workspace struct {
	file   string // path of the file
	name   string // what the compiler calls it
	module *front.Module
	shared string // import path of the file's package, empty for a contract
}

func (h *handler) around(doc *document.Document) *workspace {
	w := &workspace{file: pathOf(doc.URI())}
	w.name, w.module = path.Base(w.file), compiler.ModuleOf(w.file)
	shared := slices.ContainsFunc(directives([]byte(doc.Text())), func(d string) bool { return strings.HasPrefix(d, "//tealgo:package") })
	if shared {
		w.shared = "."
	}
	if w.module == nil {
		return w
	}
	if dir, err := filepath.Rel(w.module.Dir, w.file); err == nil && shared {
		w.name = filepath.ToSlash(dir)
		w.shared = path.Join(w.module.Path, path.Dir(w.name))
	}
	texts := map[string]string{}
	for _, each := range h.open.URIs() {
		texts[pathOf(each)], _ = h.open.Text(each)
	}
	texts[w.file] = doc.Text() // this version, even if there is a newer one
	w.module.Files = edited{w.module.Files, w.module.Dir, texts}
	return w
}

func pathOf(uri lsp.DocumentURI) string {
	if u, err := url.Parse(string(uri)); err == nil && u.Path != "" {
		return u.Path
	}
	return string(uri)
}

type edited struct {
	fs.FS
	dir   string
	texts map[string]string // open files by path
}

func (e edited) ReadFile(name string) ([]byte, error) {
	if text, ok := e.texts[filepath.Join(e.dir, name)]; ok {
		return []byte(text), nil
	}
	return fs.ReadFile(e.FS, name)
}

// ReadDir also lists open files that nobody has saved yet. Their directory can
// be as new as they are.
func (e edited) ReadDir(name string) ([]fs.DirEntry, error) {
	list, err := fs.ReadDir(e.FS, name)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	dir, saved := filepath.Join(e.dir, name), len(list)
	for file := range e.texts {
		same := func(old fs.DirEntry) bool { return old.Name() == filepath.Base(file) }
		if filepath.Dir(file) == dir && !slices.ContainsFunc(list[:saved], same) {
			list = append(list, unsaved(filepath.Base(file)))
		}
	}
	if len(list) == 0 {
		return nil, err
	}
	slices.SortFunc(list, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	return list, nil
}

// unsaved is the directory entry of a file that only the editor has.
type unsaved string

func (name unsaved) Name() string               { return string(name) }
func (name unsaved) IsDir() bool                { return false }
func (name unsaved) Type() fs.FileMode          { return 0 }
func (name unsaved) Info() (fs.FileInfo, error) { return nil, fs.ErrNotExist }

// located converts byte offsets in a file of the module to a place.
func (w *workspace) located(name, text string, from, to int) lsp.Location {
	uri := lsp.DocumentURI((&url.URL{Scheme: "file", Path: filepath.ToSlash(filepath.Join(w.module.Dir, name))}).String())
	doc, err := document.NewStore().Open(&lsp.DidOpenTextDocumentParams{TextDocument: lsp.TextDocumentItem{URI: uri, Text: text}})
	if err != nil {
		return lsp.Location{URI: uri}
	}
	return lsp.Location{URI: uri, Range: span(doc, from, to)}
}

// embedded finds the paths that Program declarations name.
func embedded(file *ast.File) (list []*ast.BasicLit) {
	for _, d := range file.Decls {
		ast.Inspect(d, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok && len(call.Args) > 0 {
				id, _ := call.Fun.(*ast.Ident)
				lit, _ := call.Args[0].(*ast.BasicLit)
				if id != nil && id.Name == "Program" && id.Obj == nil && lit != nil && lit.Kind == token.STRING {
					list = append(list, lit)
				}
			}
			_, function := n.(*ast.FuncDecl)
			return !function
		})
	}
	return list
}

// elsewhere moves the report of a problem in another file to the import or
// embedded program that leads there.
func (w *workspace) elsewhere(d *lsp.Diagnostic, doc *document.Document, e front.Diagnostic) {
	d.Message = fmt.Sprintf("%s:%d:%d: %s", e.File, e.Line, e.Col, e.Reason)
	name := path.Clean(e.File)
	var pkg string
	if strings.HasPrefix(name, "stdlib/_src/") {
		pkg = "tealgo/" + strings.TrimSuffix(path.Base(name), ".go")
	} else if copied, ok := strings.CutPrefix(name, front.CopyDir+"/"); ok {
		pkg = path.Dir(copied) // the path in its own repository
	} else if w.module != nil {
		pkg = path.Join(w.module.Path, path.Dir(name))
	}
	if at, file := parse(doc.Text()); file != nil {
		var x ast.Node // the first one if none matches, because it may need the other file
		for _, spec := range file.Imports {
			if p, _ := strconv.Unquote(spec.Path.Value); x == nil || p == pkg {
				x = spec
			}
		}
		for _, lit := range embedded(file) {
			if p, _ := strconv.Unquote(lit.Value); x == nil || p == name {
				x = lit
			}
		}
		if x != nil {
			d.Range = span(doc, at.Offset(x.Pos()), at.Offset(x.End()))
		}
	}
	if w.module == nil || strings.HasPrefix(name, "stdlib/_src/") {
		return
	}
	if text, err := fs.ReadFile(w.module.Files, name); err == nil {
		place := w.located(name, string(text), e.Offset, tokenEnd(string(text), e.Offset))
		d.RelatedInformation = []lsp.DiagnosticRelatedInformation{{Location: place, Message: e.Reason}}
	}
}

// imports maps the names of a file's imports to their paths.
func (w *workspace) imports(file *ast.File) map[string]string {
	names := map[string]string{}
	for _, spec := range file.Imports {
		p, _ := strconv.Unquote(spec.Path.Value)
		name := path.Base(p)
		if spec.Name != nil {
			name = spec.Name.Name
		} else if files, _ := w.module.Package(p); len(files) > 0 {
			if _, f := parse(string(files[0].Text)); f != nil && f.Name != nil {
				name = f.Name.Name
			}
		}
		names[name] = p
	}
	return names
}

// find looks for the declaration of s in an imported package or in another
// file of its own package.
func (s *symbol) find(w *workspace, file *ast.File, around []ast.Node) bool {
	from := w.shared
	if x, ok := around[len(around)-1].(*ast.SelectorExpr); ok && x.Sel == s.id {
		id, _ := x.X.(*ast.Ident)
		if id == nil || id.Obj != nil {
			return false
		}
		from = w.imports(file)[id.Name]
	}
	if from == "" {
		return false
	}
	files, _ := w.module.Package(from)
	for _, f := range files {
		at, other := parse(string(f.Text))
		if other == nil || other.Scope == nil || other.Scope.Objects[s.id.Name] == nil {
			continue
		}
		s.decl, s.at, s.src = other.Scope.Objects[s.id.Name], at, string(f.Text)
		if strings.HasPrefix(f.Name, "stdlib/_src/") && strings.HasPrefix(from, "tealgo/") {
			s.uri = "" // embedded source has no file in the contract module
			return true
		}
		start := at.Offset(s.decl.Pos())
		place := w.located(f.Name, s.src, start, start+len(s.id.Name))
		s.uri, s.pos = place.URI, place.Range
		return true
	}
	return false
}

// visible lists the declarations that a file can use, or those of the import
// before a dot.
func (w *workspace) visible(file *ast.File, space string, qualified bool) map[string]*ast.Object {
	imports := w.imports(file)
	all, from := map[string]*ast.Object{}, w.shared
	if qualified {
		from = imports[space]
	} else {
		maps.Copy(all, file.Scope.Objects)
		for name := range imports {
			all[name] = ast.NewObj(ast.Pkg, name)
		}
	}
	if from == "" {
		return all
	}
	files, _ := w.module.Package(from)
	for _, f := range files {
		if _, other := parse(string(f.Text)); other != nil && other.Scope != nil {
			for name, object := range other.Scope.Objects {
				if !qualified || token.IsExported(name) {
					all[name] = object
				}
			}
		}
	}
	return all
}
