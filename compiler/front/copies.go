package front

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Packages of other repositories that tealgo get has copied, and the file with
// their versions and digests. Both are at the root of the module. The go command
// passes over a directory whose name starts with _.
const (
	CopyDir = "_tealgo"
	SumFile = "tealgo.sum"
)

// Copy is one line of SumFile: a package of another module, or that module as a
// whole if Package is empty.
type Copy struct {
	Module, Version string
	Package         string // directory in the module, "." for its root
	Digest          string
}

// Path returns the import path.
func (c Copy) Path() string { return path.Join(c.Module, c.Package) }

func (c Copy) String() string {
	version := c.Version
	if c.Package != "" {
		version += "/" + c.Package
	}
	return c.Module + " " + version + " " + c.Digest
}

// released is a version that tealgo get writes: a semantic version without build
// metadata, as golang.org/x/mod/semver reads it. A test compares the two.
var released = regexp.MustCompile(`^v(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(-(0|[1-9]\d*|\d*[A-Za-z-][\dA-Za-z-]*)(\.(0|[1-9]\d*|\d*[A-Za-z-][\dA-Za-z-]*))*)?$`)

// Elsewhere refuses a path that cannot be in the repository of somebody else. own
// is the path of the module that asks. So no copy takes the place of a package of
// the library, of Go or of that module.
func Elsewhere(importPath, own string) error {
	if first, _, _ := strings.Cut(importPath, "/"); !strings.Contains(first, ".") {
		return fmt.Errorf("%s has no name of a host in front, so it is in no other repository", importPath)
	}
	if strings.HasPrefix(importPath+"/", own+"/") {
		return fmt.Errorf("%s belongs to this module, not to another one", importPath)
	}
	return nil
}

// ReadSum reads the lines of SumFile in the module own. Each has the form of a line
// in go.sum: the module, its version with the package behind it, and a digest. A
// package needs the line of its module too.
func ReadSum(text []byte, own string) (list []Copy, err error) {
	seen := map[string]bool{}
	for i, line := range strings.Split(string(text), "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		bad := func(why string) ([]Copy, error) {
			return nil, fmt.Errorf("%s:%d is not a line that tealgo get writes%s", SumFile, i+1, why)
		}
		if len(f) != 3 {
			return bad("")
		}
		version, dir, within := strings.Cut(f[1], "/")
		c := Copy{f[0], version, dir, f[2]}
		key := c.Path()
		if !within {
			key += " " // the module, not the package at its root
		}
		if !fs.ValidPath(c.Module) || within && !fs.ValidPath(dir) || !strings.HasPrefix(c.Digest, "h1:") {
			return bad("")
		}
		if !released.MatchString(version) {
			return bad(fmt.Sprintf(": %q is no version such as v1.2.3", version))
		}
		if err := Elsewhere(c.Path(), own); err != nil {
			return bad(": " + err.Error())
		}
		if seen[key] {
			return bad(": the path has a line already")
		}
		seen[key] = true
		list = append(list, c)
	}
	for _, c := range list {
		if c.Package != "" && !slices.ContainsFunc(list, func(m Copy) bool { return m.Package == "" && m.Module == c.Module && m.Version == c.Version }) {
			return nil, fmt.Errorf("%s has no line for %s %s, which %s needs", SumFile, c.Module, c.Version, c.Path())
		}
	}
	return list, nil
}

var (
	license = regexp.MustCompile(`(?i)^(licen[sc]e|copying|notice)([.-].*)?$`)
	readme  = regexp.MustCompile(`(?i)^readme(\..*)?$`)
)

// gofile reports whether a file is a part of the package in its directory, as in Go.
func gofile(name string) bool {
	return path.Ext(name) == ".go" && !strings.HasSuffix(name, "_test.go") && !strings.ContainsRune("._", rune(name[0]))
}

// Holds reports whether a copy of the package has a file of its module: a
// source, the README and each license from its directory up to the root.
func (c Copy) Holds(name string) bool {
	dir, base := path.Dir(name), path.Base(name)
	return dir == c.Package && (gofile(base) || readme.MatchString(base)) ||
		IsLicense(name) && (dir == "." || dir == c.Package || strings.HasPrefix(c.Package, dir+"/"))
}

// IsLicense reports whether a file has the name of a license or notice.
func IsLicense(name string) bool { return license.MatchString(path.Base(name)) }

// Files reads the copy of a package. The names start at the root of its module.
func (c Copy) Files(root fs.FS) (map[string][]byte, error) {
	files := map[string][]byte{}
	for dir := c.Package; ; dir = path.Dir(dir) {
		at := path.Join(CopyDir, c.Module, dir)
		entries, err := fs.ReadDir(root, at)
		if err != nil {
			return nil, unreadable(at, err)
		}
		for _, e := range entries {
			name := path.Join(dir, e.Name())
			if e.IsDir() || !c.Holds(name) {
				continue
			}
			at := path.Join(at, e.Name())
			if !e.Type().IsRegular() || strings.Contains(name, "\n") { // which would be another line of the digest
				return nil, fmt.Errorf(irregular, strconv.Quote(at))
			}
			if files[name], err = fs.ReadFile(root, at); err != nil {
				return nil, unreadable(at, err)
			}
		}
		if dir == "." {
			return files, nil
		}
	}
}

// Digest is dirhash.Hash1 of golang.org/x/mod. The compiler has one module that
// it needs, and these lines are no reason for another in each program that links
// it. A test compares the two.
func Digest(files map[string][]byte) string {
	all := sha256.New()
	for _, name := range slices.Sorted(maps.Keys(files)) {
		fmt.Fprintf(all, "%x  %s\n", sha256.Sum256(files[name]), name)
	}
	return "h1:" + base64.StdEncoding.EncodeToString(all.Sum(nil))
}

// Check reads the copy and compares it with its line.
func (c Copy) Check(root fs.FS) (map[string][]byte, error) {
	files, err := c.Files(root)
	if err == nil && Digest(files) != c.Digest {
		err = fmt.Errorf("the files in %s are not those of %s in %s", path.Join(CopyDir, c.Path()), c.Version, SumFile)
	}
	if err != nil {
		return nil, fmt.Errorf("%w. Get them again with: tealgo get %s@%s", err, c.Path(), c.Version)
	}
	return files, nil
}

// Once returns the module for one build, which reads SumFile once. A tealgo get that
// ends between two imports then changes a digest, and the build stops. It never
// has packages of two versions.
func (m *Module) Once() *Module {
	if m == nil {
		return nil
	}
	one := *m
	one.sum = sync.OnceValues(m.lines)
	return &one
}

// lines reads SumFile. A module without one has no copies.
func (m *Module) lines() ([]Copy, error) {
	if m.sum != nil {
		return m.sum()
	}
	text, err := fs.ReadFile(m.Files, SumFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, unreadable(SumFile, err)
	}
	return ReadSum(text, m.Path)
}

// copied reads a package of another module from its copy. It returns nothing if
// there is no line for it.
func (m *Module) copied(importPath string) ([]Source, error) {
	lines, err := m.lines()
	if err != nil {
		return nil, err
	}
	at := slices.IndexFunc(lines, func(c Copy) bool { return c.Package != "" && c.Path() == importPath })
	if at < 0 {
		return nil, nil
	}
	c := lines[at]
	files, err := c.Check(m.Files)
	if err != nil {
		return nil, err
	}
	var list []Source
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if path.Dir(name) == c.Package && gofile(path.Base(name)) {
			list = append(list, Source{Name: path.Join(CopyDir, c.Module, name), Package: importPath, Text: files[name], Copy: &c})
		}
	}
	if list == nil {
		return nil, fmt.Errorf("%s has no .go file", path.Join(CopyDir, importPath))
	}
	return list, nil
}
