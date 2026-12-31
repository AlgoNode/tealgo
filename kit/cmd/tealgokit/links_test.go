package main

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestNoLinks has projects with links out of them, as a clone can bring them. No
// command writes through one.
func TestNoLinks(t *testing.T) {
	const (
		project  = "[project]\ntype = 'contract'\nname = 'x'\n"
		frontend = "[project]\ntype = 'frontend'\nname = 'web'\nartifacts = 'src/c'\n"
		space    = "[project]\ntype = 'workspace'\nprojects_root_path = 'p'\n"
		folders  = "{\"folders\": []}\n"
	)
	for name, c := range map[string]struct {
		files map[string]string
		links map[string]string // and where they lead
		dir   string
		args  string
	}{
		"a .env to nothing":         {map[string]string{".env.template": "A=1\n"}, map[string]string{".env": "../mine/planted"}, "", "project bootstrap env --ci"},
		"the builds":                {map[string]string{".algokit.toml": project, "counter.go": text(t, counter)}, map[string]string{"artifacts": "../mine"}, "", "compile"},
		"the directory of a build":  {map[string]string{".algokit.toml": project, "c/counter.go": text(t, counter)}, map[string]string{"artifacts/c": "../../mine"}, "", "compile"},
		"the builds of an option":   {map[string]string{"counter.go": text(t, counter)}, map[string]string{"out": "../mine"}, "", "compile --out-dir out"},
		"the builds of Python":      {map[string]string{".algokit.toml": project, "hello.py": text(t, hello)}, map[string]string{"artifacts": "../mine"}, "", "compile py"},
		"a client":                  {map[string]string{".algokit.toml": project, "counter.go": text(t, counter), "node_modules/x": ""}, map[string]string{"src": "../mine"}, "", "generate client counter.go -l typescript -o src/{contract_name}.ts"},
		"the clients of a frontend": {map[string]string{".algokit.toml": space, "p/a/.algokit.toml": project, "p/a/artifacts/Same.arc56.json": `{"name":"Same"}`, "p/web/.algokit.toml": frontend}, map[string]string{"p/web/src": "../../../mine"}, "p/web", "project link --all -l typescript"},
		"a report":                  {map[string]string{".algokit.toml": project, "counter.go": text(t, counter)}, map[string]string{".algokit": "../mine"}, "", "task analyze ."},
		"a file of a workspace":     {map[string]string{".algokit.toml": space, "p/x": ""}, map[string]string{"s.code-workspace": "../mine/file"}, "", "init -n new -t contract --defaults --no-git --no-bootstrap"},
		"a directory of a template": {map[string]string{".algokit.toml": space, "p/x": ""}, map[string]string{".github": "../mine"}, "", "init -n new -t contract --defaults --no-git --no-bootstrap"},
		"the projects":              {map[string]string{".algokit.toml": space}, map[string]string{"p": "../mine"}, "", "init -n new -t contract --defaults --no-git --no-bootstrap"},
	} {
		t.Run(name, func(t *testing.T) {
			b := initBench(t, c.files)
			b.write(map[string]string{"../mine/file": folders})
			for from, to := range c.links {
				from = filepath.Join(b.dir, from)
				if err := os.MkdirAll(filepath.Dir(from), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(filepath.FromSlash(to), from); err != nil {
					t.Skip(err)
				}
			}
			b.put(filepath.Join(c.dir, "node_modules/.bin/algokitgen"))
			code, out, diag := b.start(os.Args[0], c.dir, strings.Fields(c.args)...)
			if code != 1 || !strings.Contains(diag, " is a link, and tealgokit writes nothing through a link") {
				t.Errorf("exit code %d\n%s%s", code, out, diag)
			}
			if got := b.tree("../mine"); len(got) != 1 || got["file"] != folders {
				t.Errorf("it wrote %q", slices.Sorted(maps.Keys(got)))
			}
		})
	}
	// A .env that is a link to a file stays, as before.
	b := newBench(t, map[string]string{".env.template": "A=1\n", "../mine/env": "A=2\n"})
	if err := os.Symlink(filepath.FromSlash("../mine/env"), filepath.Join(b.dir, ".env")); err != nil {
		t.Skip(err)
	}
	b.want(0, nil, []string{".env exists already, so it stays as it is"}, "project", "bootstrap", "env", "--ci")
}

// TestProjectAbove has a project file above the current directory. It counts, as
// in AlgoKit, but the user learns of it, and not from above the home directory.
func TestProjectAbove(t *testing.T) {
	const file = "[project]\ntype = 'contract'\nname = 'x'\n[project.run.test]\ncommands = ['echo above']\n"
	b := newBench(t, map[string]string{".algokit.toml": file, "a/b/x": "", "../home/1/x": ""})
	told := "The project file is " + plain(filepath.Join(b.dir, ".algokit.toml"))
	for _, args := range [][]string{{"test"}, {"project", "run", "test"}} {
		code, out, diag := b.start(os.Args[0], "a/b", args...)
		if code != 0 || out != "above\n" || strings.Count(diag, told) != 1 {
			t.Errorf("%q: %d\n%s%s", args, code, out, diag)
		}
		if _, _, diag := b.start(os.Args[0], "", args...); strings.Contains(diag, "The project file is") {
			t.Errorf("%q: %s", args, diag)
		}
	}
	b.write(map[string]string{"../.algokit.toml": file})
	if code, out, diag := b.start(os.Args[0], "../home/1", "project", "run", "test"); code != 2 || out != "" || !strings.Contains(diag, "No such command") {
		t.Errorf("%d\n%s%s", code, out, diag)
	}
}
