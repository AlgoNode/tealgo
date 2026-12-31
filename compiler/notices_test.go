package compiler

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The packages of the library that derive from AVM.sol keep its terms.
func TestLibraryNotices(t *testing.T) {
	own := map[string]bool{
		"access.go":         true,
		"arc200.go":         true,
		"arcs.go":           true,
		"bin.go":            true,
		"closing.go":        true,
		"fixed.go":          true,
		"guard.go":          true,
		"ledger.go":         true,
		"lsig.go":           true,
		"math.go":           true,
		"send.go":           true,
		"smartasa.go":       true,
		"smartasaclient.go": true,
	}
	files, err := filepath.Glob("../stdlib/_src/*.go")
	if err != nil || len(files) != 21 {
		t.Fatal(files, err)
	}
	for _, path := range files {
		source, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if own[filepath.Base(path)] {
			continue
		}
		for _, problem := range notice(string(source), filepath.Dir(path)) {
			t.Errorf("%s: %s", path, problem)
		}
	}
}

// TestNotice plants what notice has to find.
func TestNotice(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "LICENSE"), []byte("Copyright (c) <year> <copyright holders>\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := notice("// Derived from X.\n// License: MIT, see LICENSE.\n// Source: x\n\n", dir); len(got) != 1 || !strings.Contains(got[0], "names nobody") {
		t.Errorf("a template of a license: %q", got)
	}
	if err := os.MkdirAll(filepath.Join(dir, "licenses/someone"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "licenses/someone/LICENSE"), []byte("Copyright (c) 2026 Someone\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	good := "// Derived from X, (c) Y.\n// License: MIT, see the file licenses/someone/LICENSE.\n// Source: x.py\n\npackage x\n"
	for _, c := range []struct{ old, new, want string }{
		{"", "", ""},
		{"// Derived from X, (c) Y.\n", "", "no line"},
		{"// Source: x.py\n", "", "no line"},
		{", see the file licenses/someone/LICENSE", "", "names no file"},
		{"licenses/someone/", "licenses/nobody/", "no such file"},
		{"licenses/someone/", "../licenses/someone/", "no such file"},
	} {
		got := strings.Join(notice(strings.Replace(good, c.old, c.new, 1), dir), "; ")
		if (got == "") != (c.want == "") || !strings.Contains(got, c.want) {
			t.Errorf("notice without %q: %q, want %q", c.old, got, c.want)
		}
	}
}

// notice returns what the first comment of a port in dir lacks.
func notice(source, dir string) (problems []string) {
	text := header(source)
	for _, want := range []string{"Derived from ", "License: ", "Source: "} {
		if !strings.Contains(text, want) {
			problems = append(problems, "the first comment has no line with "+want)
		}
	}
	if strings.Contains(text, unpublished) {
		return problems
	}
	files := licenses(text)
	if len(files) == 0 {
		problems = append(problems, "the first comment names no file with the text of the license")
	}
	for _, file := range files {
		terms, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil || len(terms) == 0 {
			problems = append(problems, "no such file: "+file)
		}
		if strings.Contains(string(terms), "<copyright holder") { // the GPL has other templates in its appendix
			problems = append(problems, "the copyright line names nobody: "+file)
		}
	}
	return problems
}

const unpublished = "License: none is published"

// header returns the first comment of a source in one line.
func header(source string) string {
	head, _, _ := strings.Cut(source, "\n\n")
	return strings.Join(strings.Fields(strings.ReplaceAll("\n"+head, "\n//", " ")), " ")
}

var licensePath = regexp.MustCompile(`((?:\.\./)*(?:licenses/\w+/)?)\b(LICENSE[\w.-]*)\b|\bin ((?:\.\./)*licenses/\w+)`)

// licenses returns the files that a header names, relative to its directory.
// Each is written with its path, or as "the files A and B in licenses/x".
func licenses(text string) (files []string) {
	bare := 0 // the first of the files that still wait for their directory
	for _, m := range licensePath.FindAllStringSubmatch(text, -1) {
		if m[2] != "" {
			files = append(files, m[1]+m[2])
			continue
		}
		for ; bare < len(files); bare++ {
			if !strings.Contains(files[bare], "/") {
				files[bare] = m[3] + "/" + files[bare]
			}
		}
	}
	return files
}

// terms returns the licenses of a header by their text, each with its name. If
// none is published, the text is what the header says about that.
func terms(source, dir string) map[string]string {
	text, all := header(source), map[string]string{}
	if _, after, found := strings.Cut(text, unpublished); found {
		said, _, _ := strings.Cut(after, "Source: ")
		all[unpublished+said] = "the words \"" + strings.TrimSpace(unpublished+said) + "\""
		return all
	}
	for _, file := range licenses(text) {
		if data, err := os.ReadFile(filepath.Join(dir, file)); err == nil {
			all[string(data)] = filepath.Join(dir, file)
		}
	}
	return all
}

var repository = regexp.MustCompile(`\bgithub\.com/[\w.-]+/[\w.-]*\w`)

// elsewhere reports a package that comes from another repository than the
// contract that uses it, such as a library of the same authors.
func elsewhere(shared, contract string) bool {
	its, theirs := repository.FindAllString(header(shared), -1), repository.FindAllString(header(contract), -1)
	return len(its) > 0 && !slices.ContainsFunc(its, func(r string) bool { return slices.Contains(theirs, r) })
}

const here = "github.com/AlgoNode/tealgo/"

// family checks the packages of the module at root that a contract imports, also
// through other packages. Every file of them has a notice of its own. It names
// each license of the contract, unless the file comes from another repository.
// The packages are added to seen.
func family(root, contract string, seen map[string]bool) (problems []string) {
	source, err := os.ReadFile(filepath.Join(root, contract))
	if err != nil {
		return []string{err.Error()}
	}
	due := terms(string(source), filepath.Join(root, filepath.Dir(contract)))
	done := map[string]bool{}
	var visit func(name string, text []byte)
	visit = func(name string, text []byte) {
		file, err := parser.ParseFile(token.NewFileSet(), name, text, parser.ImportsOnly)
		if err != nil {
			problems = append(problems, err.Error())
			return
		}
		for _, spec := range file.Imports {
			path, _ := strconv.Unquote(spec.Path.Value)
			dir, ours := strings.CutPrefix(path, here)
			if !ours || done[dir] {
				continue // tealgo/NAME has a test of its own
			}
			done[dir], seen[dir] = true, true
			members, _ := filepath.Glob(filepath.Join(root, dir, "[^._]*.go"))
			for _, member := range members {
				if strings.HasSuffix(member, "_test.go") {
					continue
				}
				data, err := os.ReadFile(member)
				if err != nil {
					problems = append(problems, err.Error())
					continue
				}
				at := dir + "/" + filepath.Base(member) + ": "
				for _, problem := range notice(string(data), filepath.Dir(member)) {
					problems = append(problems, at+problem)
				}
				if has := terms(string(data), filepath.Dir(member)); !elsewhere(string(data), string(source)) {
					for text, name := range due {
						if has[text] == "" {
							problems = append(problems, at+"does not name "+name)
						}
					}
				}
				visit(member, data)
			}
		}
	}
	visit(contract, source)
	return problems
}

// TestFamily plants what family has to find in a package of two contracts with
// different licenses, one of which reaches it through another package.
func TestFamily(t *testing.T) {
	const (
		first  = "// Derived from X, (c) Y.\n// License: A, see the files LICENSE and LICENSE-MORE in licenses/a.\n// Source: x.py, github.com/y/x at 1.\n\npackage a\n\n"
		second = "// Derived from X, (c) Y.\n// License: B, see licenses/b/LICENSE.\n// Source: z.py, github.com/y/x at 2.\n\npackage b\n\n"
		free   = "// Derived from W.\n// License: none is published. Used as agreed.\n// Source: w.py.\n\npackage w\n\n"
		both   = "// Derived from X, (c) Y.\n// License: A, see the files LICENSE and LICENSE-MORE in ../../licenses/a, and B,\n// see the file LICENSE in ../../licenses/b.\n// Source: x.py and z.py, github.com/y/x at 1 and 2.\n\npackage common\n"
		uses   = "import \"" + here + "c/x/common\"\n"
	)
	good := map[string]string{
		"c/a.go": first + uses, "c/b.go": second + "import \"" + here + "c/x/between\"\n", "c/w.go": free + "import \"" + here + "c/x/w\"\n",
		"c/x/between/between.go": strings.Replace(both, "common", "between", 1) + "\n" + uses, "c/x/common/common.go": both,
		"c/x/w/w.go": strings.Replace(free, "w.py", "v.py", 1), "c/x/common/common_test.go": "package common\n",
		"c/licenses/a/LICENSE": "A (c) Y", "c/licenses/a/LICENSE-MORE": "more", "c/licenses/b/LICENSE": "B (c) Y",
	}
	for _, c := range []struct{ file, old, new, want string }{
		{"", "", "", ""},
		{"c/x/common/common.go", "// Derived from X, (c) Y.\n", "", "common.go: the first comment has no line with Derived from"},
		{"c/x/common/common.go", " and LICENSE-MORE", "", "common.go: does not name c/licenses/a/LICENSE-MORE"},
		{"c/x/common/common.go", ", and B,\n// see the file LICENSE in ../../licenses/b", "", "common.go: does not name c/licenses/b/LICENSE"},
		{"c/x/common/common.go", "../../licenses/b", "../../licenses/d", "no such file: ../../licenses/d/LICENSE"},
		{"c/x/common/common.go", "../../licenses/a", "licenses/a", "no such file: licenses/a/LICENSE"},
		{"c/x/between/between.go", both[:strings.Index(both, "\n\n")+2], "", "between.go: the first comment has no line with License"},
		{"c/x/w/w.go", " Used as agreed.", "", "w.go: does not name the words"},
		{"c/x/w/w.go", "none is published. Used as agreed.", "B, see ../../licenses/b/LICENSE.", "w.go: does not name the words"},
		// A library of other origin has only its own license.
		{"c/x/common/common.go", both, strings.ReplaceAll(strings.ReplaceAll(second, "licenses/b", "../../licenses/b"), "y/x", "y/library"), ""},
	} {
		root := t.TempDir()
		for name, text := range good {
			if name == c.file {
				if !strings.Contains(text, c.old) {
					t.Fatalf("%s has no %q", name, c.old)
				}
				text = strings.Replace(text, c.old, c.new, 1)
			}
			path := filepath.Join(root, name)
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		var all []string
		seen := map[string]bool{}
		for _, contract := range []string{"c/a.go", "c/b.go", "c/w.go"} {
			all = append(all, family(root, contract, seen)...)
		}
		got := strings.ReplaceAll(strings.Join(all, "; "), root+string(filepath.Separator), "")
		if (got == "") != (c.want == "") || !strings.Contains(got, c.want) || len(seen) != 3 {
			t.Errorf("%s without %q: %q, want %q; %d packages", c.file, c.old, got, c.want, len(seen))
		}
	}
}
