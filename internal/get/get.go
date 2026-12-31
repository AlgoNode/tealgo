// Package get copies packages of other repositories into the module of a
// contract. The compiler finds them there by the path of their repository and
// checks their digests, see compiler/front/copies.go. A build never needs this
// package, git or a network.
package get

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/compiler/front"
)

// attributes is the name of a file in front.CopyDir that keeps git from
// changing the ends of lines there, which would change the digests.
const attributes = ".gitattributes"

// before is the name of a file in the directory of a get that has begun to put
// its copies in place. It names what was there, so that restore can take the
// changes back, also for a get that was killed.
const before = "before"

var rename = os.Rename // tests break it

// copied is a package in the tree or on its way there. A copy that somebody
// changed keeps its line, so that it stays an error of the build.
type copied struct {
	front.Copy
	files map[string][]byte // by the name in the module
}

type getter struct {
	dir, own string // the root of the module of the contract, and its path
	modules  map[string]front.Copy
	packages map[string]*copied
	from     map[string]string
	out      io.Writer

	temp         string
	repositories map[string]*repository
	sources      map[string]*source // the version of each module that this get uses
	done         map[string]bool    // packages that it has copied
	number       int                // of files, and their size
	size         int64
}

// Get does what the arguments of tealgo get say, in the module around dir. An
// argument is a package with a version, with none to remove it, or with nothing
// for the latest version. from has pairs MODULE=REPOSITORY. After an error the
// module is as it was. Two gets in one module wait for each other.
func Get(ctx context.Context, dir string, args, from []string, out io.Writer) (err error) {
	m, err := root(dir)
	if err != nil {
		return err
	}
	unlock, err := lock(ctx, m.Dir, out)
	if err != nil {
		return err
	}
	defer unlock()
	if err := tidy(m, out); err != nil {
		return err
	}
	g, err := load(m)
	if err != nil {
		return err
	}
	g.out = out
	for _, pair := range from {
		root, text, _ := strings.Cut(pair, "=")
		if err := module.CheckPath(root); err != nil {
			return fmt.Errorf("-from needs MODULE=REPOSITORY: %w", err)
		}
		if g.from[root], err = address(text); err != nil {
			return fmt.Errorf("-from %s: %w", root, err)
		}
	}
	// A hook of git can run this program, and its repository is not ours.
	for _, name := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_COMMON_DIR", "GIT_NAMESPACE", "GIT_PREFIX"} {
		os.Unsetenv(name)
	}
	if g.temp, err = os.MkdirTemp("", "tealgo-get-"); err != nil {
		return err
	}
	defer func() {
		for _, s := range g.sources {
			s.Close()
		}
		err = errors.Join(err, os.RemoveAll(g.temp))
	}()
	ctx, stop := context.WithTimeoutCause(ctx, maxTime, fmt.Errorf("stopped after %v", maxTime))
	defer stop()
	old := maps.Clone(g.packages)
	if err := g.change(ctx, args); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	if err := g.write(); err != nil {
		return err
	}
	g.report(old)
	return nil
}

// root finds the module of a contract in dir.
func root(dir string) (*front.Module, error) {
	m := compiler.ModuleOf(filepath.Join(dir, "contract.go"))
	if m == nil {
		return nil, errors.New("no directory above has a go.mod with a module path. The copies belong beside it. Make one with one line, such as: module example.com/shop")
	}
	return m, nil
}

// load reads the tree of a contract and the copies in it.
func load(m *front.Module) (*getter, error) {
	g := &getter{dir: m.Dir, own: m.Path, modules: map[string]front.Copy{}, packages: map[string]*copied{}, from: map[string]string{},
		repositories: map[string]*repository{}, sources: map[string]*source{}, done: map[string]bool{}}
	text, err := fs.ReadFile(m.Files, front.SumFile)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	lines, err := front.ReadSum(text, m.Path)
	if err != nil {
		return nil, err
	}
	for _, c := range lines {
		if err := module.Check(c.Module, c.Version); err != nil {
			return nil, fmt.Errorf("%s: %w", front.SumFile, err)
		}
		if c.Package == "" {
			g.modules[c.Module] = c
			continue
		}
		files, err := c.Files(m.Files)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		g.packages[c.Path()] = &copied{c, files}
	}
	return g, g.strange()
}

// strange refuses files that no line stands for. The directory is replaced as a
// whole, and what somebody else put there must not get lost.
func (g *getter) strange() error {
	root, err := os.OpenRoot(g.dir)
	if err != nil {
		return err
	}
	defer root.Close()
	info, err := root.Lstat(front.CopyDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err == nil && !info.IsDir() {
		err = fmt.Errorf("%s is no directory", front.CopyDir)
	}
	if err != nil {
		return err
	}
	known := g.files()
	return fs.WalkDir(root.FS(), front.CopyDir, func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if known[name] == nil {
			return fmt.Errorf("%s belongs to no line of %s. Move it away, tealgo get replaces that directory", name, front.SumFile)
		}
		return nil
	})
}

// files are those of all copies, by their names in the tree.
func (g *getter) files() map[string][]byte {
	all := map[string][]byte{path.Join(front.CopyDir, attributes): []byte("* -text\n")}
	for _, c := range g.packages {
		for name, text := range c.files {
			all[path.Join(front.CopyDir, c.Module, name)] = append([]byte{}, text...)
		}
	}
	return all
}

// change brings the packages to what the arguments say.
func (g *getter) change(ctx context.Context, args []string) error {
	var wanted, removed []string
	named := map[string]string{} // package or module, for each the argument
	for _, arg := range args {
		pkg, version, at := strings.Cut(arg, "@")
		if err := g.importable(pkg); err != nil {
			return err
		}
		if named[pkg] != "" {
			return fmt.Errorf("%s is named twice", pkg)
		}
		named[pkg] = arg
		switch {
		case version == "none":
			if g.packages[pkg] == nil {
				return fmt.Errorf("there is no copy of %s", pkg)
			}
			removed = append(removed, pkg)
			continue
		case version == "latest" || !at:
			version = ""
		case version == "" || module.CanonicalVersion(version) != version || semver.Build(version) != "":
			return fmt.Errorf("%s: a version is a tag such as v1.2.3, latest or none", arg)
		}
		r, err := g.repository(ctx, pkg)
		if err != nil {
			return err
		}
		found, err := r.find(pkg, version)
		if err != nil {
			return err
		}
		if s := g.sources[found.Path]; s != nil && s.Version != found.Version {
			return fmt.Errorf("%s cannot have %s and %s in one module", found.Path, s.Version.Version, found.Version.Version)
		}
		if _, err := g.source(ctx, r, found); err != nil {
			return err
		}
		wanted = append(wanted, pkg)
	}
	gone := map[string]*copied{}
	for _, pkg := range removed {
		gone[pkg] = g.packages[pkg]
		delete(g.packages, pkg)
	}
	// The other packages of a module that was named move with it.
	for _, pkg := range slices.Sorted(maps.Keys(g.packages)) {
		if g.sources[g.packages[pkg].Module] != nil {
			wanted = append(wanted, pkg)
		}
	}
	for _, pkg := range wanted {
		if err := g.need(ctx, pkg, nil); err != nil {
			return err
		}
	}
	return g.unneeded(gone)
}

// importable refuses what the compiler would not look up in a copy.
func (g *getter) importable(pkg string) error {
	if err := module.CheckImportPath(pkg); err != nil {
		return err
	}
	return front.Elsewhere(pkg, g.own)
}

func (g *getter) repository(ctx context.Context, pkg string) (*repository, error) {
	r, err := locate(pkg, g.from)
	if err != nil {
		return nil, err
	}
	if known := g.repositories[r.root]; known != nil {
		return known, nil
	}
	g.repositories[r.root] = r
	return r, r.read(ctx)
}

// source fetches one version of a module for this get.
func (g *getter) source(ctx context.Context, r *repository, at release) (*source, error) {
	if s := g.sources[at.Path]; s != nil {
		return s, nil
	}
	s, err := r.fetch(ctx, at, g.temp)
	if err != nil {
		return nil, err
	}
	g.sources[at.Path] = s
	if old := g.modules[at.Path]; old.Version == at.Version.Version && old.Digest != s.digest {
		return nil, fmt.Errorf("%s %s is not what it was: %s has the digest %s and the repository now %s. Somebody moved the tag, or it is another repository", at.Path, old.Version, front.SumFile, old.Digest, s.digest)
	}
	g.modules[at.Path] = front.Copy{Module: at.Path, Version: at.Version.Version, Digest: s.digest}
	return s, nil
}

// need copies a package and all that it imports. by is the module that imports
// it, or nil for an argument.
func (g *getter) need(ctx context.Context, pkg string, by *source) error {
	if g.done[pkg] {
		return nil
	}
	if err := g.importable(pkg); err != nil {
		return err
	}
	in := g.owner(pkg)
	var least front.Copy // the version that the other module was made with
	if by != nil {
		for _, c := range by.sum {
			if c.Package == "" && within(pkg, c.Module) && len(c.Module) > len(least.Module) {
				least = c
			}
		}
	}
	if in == "" && least.Module == "" {
		return fmt.Errorf("%s needs %s, but its %s names no version of it. Name one too: tealgo get %s@VERSION", by.Path, pkg, front.SumFile, pkg)
	}
	if len(least.Module) > len(in) {
		in = least.Module
	}
	have, there := g.modules[in]
	if there && least.Module == in {
		switch order := semver.Compare(have.Version, least.Version); {
		case order < 0:
			return fmt.Errorf("%s %s needs %s %s or later, and here is %s. Name both: tealgo get %s@%s", by.Path, by.Version.Version, in, least.Version, have.Version, pkg, least.Version)
		case order == 0 && have.Digest != least.Digest:
			return fmt.Errorf("%s %s has the digest %s in the %s of %s and %s here", in, have.Version, least.Digest, front.SumFile, by.Path, have.Digest)
		}
	}
	s := g.sources[in]
	if s == nil && g.packages[pkg] != nil {
		return nil // it stays as it is
	}
	if s == nil {
		version := have.Version
		if !there {
			version = least.Version
		}
		r, err := g.repository(ctx, pkg)
		if err != nil {
			return err
		}
		at, err := r.find(pkg, version)
		if err != nil {
			return err
		}
		if at.Path != in {
			return fmt.Errorf("%s is in the module %s of %s and not in %s", pkg, at.Path, r.address, in)
		}
		if s, err = g.source(ctx, r, at); err != nil {
			return err
		}
		if !there && s.digest != least.Digest {
			return fmt.Errorf("%s %s has the digest %s in the %s of %s, and the repository has %s", in, version, least.Digest, front.SumFile, by.Path, s.digest)
		}
	}
	g.done[pkg] = true
	c, err := g.copy(s, pkg)
	if err != nil {
		return fmt.Errorf("%s@%s: %w", pkg, s.Version.Version, err)
	}
	g.packages[pkg] = c
	imports, err := c.imports()
	if err != nil {
		return err
	}
	for _, other := range imports {
		if err := g.need(ctx, other, s); err != nil {
			return err
		}
	}
	return nil
}

func within(pkg, mod string) bool { return strings.HasPrefix(pkg+"/", mod+"/") }

// owner finds the module of a package among those of this get and of the tree.
func (g *getter) owner(pkg string) (in string) {
	for mod := range g.modules {
		if within(pkg, mod) && len(mod) > len(in) {
			in = mod
		}
	}
	return in
}

// copy reads the files of a package from its module.
func (g *getter) copy(s *source, pkg string) (*copied, error) {
	dir := strings.TrimPrefix(strings.TrimPrefix(pkg, s.Path), "/")
	c := &copied{front.Copy{Module: s.Path, Version: s.Version.Version, Package: path.Clean(dir)}, map[string][]byte{}}
	sources := 0
	for name := range s.files {
		if !c.Holds(name) {
			continue
		}
		text, err := s.text(name)
		if err != nil {
			return nil, err
		}
		c.files[name] = text
		if g.number, g.size = g.number+1, g.size+int64(len(text)); g.number > maxFiles || g.size > maxCopied {
			return nil, fmt.Errorf("these are more than %d files or %d MiB", maxFiles, maxCopied>>20)
		}
		if path.Ext(name) != ".go" {
			continue
		}
		sources++
		if err := shared(name, text); err != nil {
			return nil, err
		}
	}
	if sources == 0 {
		return nil, errors.New("the module has no such package")
	}
	if !slices.ContainsFunc(slices.Collect(maps.Keys(c.files)), front.IsLicense) {
		fmt.Fprintf(g.out, "note: %s has no license file, so nothing says that you may use it\n", pkg)
	}
	c.Digest = front.Digest(c.files)
	return c, nil
}

// shared refuses a source that is no part of a TealGo package.
func shared(name string, text []byte) error {
	file, err := parser.ParseFile(token.NewFileSet(), name, text, parser.ImportsOnly|parser.ParseComments)
	if err != nil {
		return err
	}
	if file.Doc == nil || !slices.ContainsFunc(file.Doc.List, func(c *ast.Comment) bool { return c.Text == "//tealgo:package" }) {
		return fmt.Errorf("%s is no part of a TealGo package, it has no //tealgo:package", name)
	}
	return nil
}

// imports lists the packages of other directories that a copy needs.
func (c *copied) imports() (list []string, err error) {
	for _, name := range slices.Sorted(maps.Keys(c.files)) {
		if path.Ext(name) != ".go" {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path.Join(front.CopyDir, c.Module, name), c.files[name], parser.ImportsOnly)
		if err != nil {
			return nil, err
		}
		for _, i := range file.Imports {
			if p, err := strconv.Unquote(i.Path.Value); err == nil && !strings.HasPrefix(p, "tealgo/") && !slices.Contains(list, p) {
				list = append(list, p)
			}
		}
	}
	return list, nil
}

// unneeded refuses to remove what another copy imports, and names what nothing
// imports any more. Only the author knows which of these the contracts use.
func (g *getter) unneeded(gone map[string]*copied) error {
	users := map[string]string{}
	for pkg, c := range g.packages {
		imports, err := c.imports()
		if err != nil {
			return err
		}
		for _, p := range imports {
			users[p] = pkg
		}
	}
	for _, pkg := range slices.Sorted(maps.Keys(gone)) {
		if g.packages[pkg] != nil || users[pkg] != "" {
			return fmt.Errorf("%s cannot go, because %s imports it", pkg, users[pkg])
		}
		imports, _ := gone[pkg].imports()
		for _, p := range imports {
			if g.packages[p] != nil && users[p] == "" {
				fmt.Fprintf(g.out, "note: %s stays. If no contract imports it: tealgo get %s@none\n", p, p)
			}
		}
	}
	return nil
}

// lines are the new SumFile.
func (g *getter) lines() string {
	var list []string
	for _, c := range g.packages {
		list = append(list, c.String()+"\n", g.modules[c.Module].String()+"\n")
	}
	slices.Sort(list)
	return strings.Join(slices.Compact(list), "")
}

// write makes the new state in a directory beside the old one and puts it in
// place.
func (g *getter) write() (err error) {
	next, err := os.MkdirTemp(g.dir, workDir)
	if err != nil {
		return err
	}
	keep := false
	defer func() {
		if !keep {
			err = errors.Join(err, os.RemoveAll(next))
		}
	}()
	root, err := os.OpenRoot(next)
	if err != nil {
		return err
	}
	defer root.Close()
	if len(g.packages) > 0 {
		all := g.files()
		all[front.SumFile] = []byte(g.lines())
		for name, text := range all {
			if err := errors.Join(root.MkdirAll(path.Dir(name), 0o755), root.WriteFile(name, text, 0o644)); err != nil {
				return err
			}
		}
		for pkg := range g.done {
			if _, err := g.packages[pkg].Check(root.FS()); err != nil {
				return fmt.Errorf("two packages cannot stand side by side: %w", err)
			}
		}
	}
	had := ""
	for _, name := range changed {
		if there(filepath.Join(g.dir, name)) {
			had += name + "\n"
		}
	}
	// This file never exists with a part of its text.
	if err := errors.Join(root.WriteFile("list", []byte(had), 0o644), root.Rename("list", before)); err != nil {
		return err
	}
	// A build between two of these steps finds other digests and stops.
	if err = g.place(next); err == nil {
		return root.Remove(before)
	}
	if failed := restore(g.dir, next); failed != nil {
		keep = true
		return errors.Join(err, failed, fmt.Errorf("the old copies are in %s", next))
	}
	return err
}

// place moves the old copies to next and the new ones from there.
func (g *getter) place(next string) error {
	for _, name := range changed {
		here := filepath.Join(g.dir, name)
		for _, step := range [][2]string{{here, filepath.Join(next, "old-"+name)}, {filepath.Join(next, name), here}} {
			if err := rename(step[0], step[1]); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}

// report names what is new, changed and gone.
func (g *getter) report(old map[string]*copied) {
	for _, pkg := range slices.Sorted(maps.Keys(g.packages)) {
		switch was, c := old[pkg], g.packages[pkg]; {
		case was == nil:
			fmt.Fprintln(g.out, "added", pkg, c.Version)
		case was.Version != c.Version:
			fmt.Fprintln(g.out, "changed", pkg, was.Version, "to", c.Version)
		case front.Digest(was.files) != front.Digest(c.files):
			fmt.Fprintln(g.out, "restored", pkg, c.Version)
		}
	}
	for _, pkg := range slices.Sorted(maps.Keys(old)) {
		if g.packages[pkg] == nil {
			fmt.Fprintln(g.out, "removed", pkg, old[pkg].Version)
		}
	}
}

// state compares a copy with its line.
func (c *copied) state() string {
	switch {
	case len(c.files) == 0:
		return "missing"
	case front.Digest(c.files) != c.Digest:
		return "changed"
	}
	return "ok"
}

// List names all copies and compares each with its digest. It returns an error
// if one is not what it was.
func List(dir string, out io.Writer) error {
	m, err := root(dir)
	if err != nil {
		return err
	}
	g, err := load(m)
	if err != nil {
		return unfinished(m.Dir, err)
	}
	bad := 0
	for _, pkg := range slices.Sorted(maps.Keys(g.packages)) {
		c := g.packages[pkg]
		if c.state() != "ok" {
			bad++
		}
		fmt.Fprintf(out, "%s\t%s\t%s\n", pkg, c.Version, c.state())
	}
	if bad > 0 {
		return unfinished(m.Dir, fmt.Errorf("%d of these copies are not what %s says. Get one again with its version, as in tealgo get PACKAGE@VERSION", bad, front.SumFile))
	}
	return nil
}
