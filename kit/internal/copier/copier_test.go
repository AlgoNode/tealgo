package copier

import (
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

// defaults takes the default answer, as Copier does with --defaults.
func defaults(_ *Question, start any, _ func(any) error) (any, error) { return start, nil }

func make1(files map[string]string, given map[string]string) (map[string]string, error) {
	tree := fstest.MapFS{}
	for name, text := range files {
		tree[name] = &fstest.MapFile{Data: []byte(text)}
	}
	return render(tree, given)
}

func render(tree fs.FS, given map[string]string) (map[string]string, error) {
	t, err := Load(tree)
	if err != nil {
		return nil, err
	}
	answers, err := t.Answer(given, defaults)
	if err != nil {
		return nil, err
	}
	list, err := t.Render(answers)
	out := map[string]string{}
	for _, f := range list {
		out[f.Name] = string(f.Data)
	}
	return out, err
}

const questions = `
_subdirectory: "{{ kind }}"
kind: {type: str, choices: {One: one, Two: two}, default: one}
name:
  type: str
  help: A name
  default: demo
  validator: "{% if not (name | regex_search('^[a-z ]+$')) %} lower case only {% endif %}"
long: "{{ name }}-long"
fancy: {type: bool, default: no}
count: {type: int, default: 3, when: "{{ fancy }}"}
hidden: {type: bool, default: yes, when: false}
`

var files = map[string]string{
	"copier.yaml": questions, "two/x": "2",
	"one/{{ name }}/a.txt.jinja": "{{ long }} {{ count + 1 }}{% if hidden %} hidden{% endif %}\n",
	"one/b.txt":                  "{{ name }}\n",
	"one/{% if fancy %}more{% endif %}/c.jinja": "c",
	"one/words.jinja": "{{ name.split('e')|map('capitalize')|join }} a.split('e')",
	"one/{% if not fancy %}less{% endif %}.jinja":        "{% raw %}{{ x }}{% endraw %} {{ name | regex_replace('(d)', '\\\\1$1') }}",
	"one/{{ _copier_conf.answers_file }}.jinja":          "{{ _copier_answers | to_nice_yaml }}",
	"one/{% raw %}{{ later }}{% endraw %}":               "x",
	"one/.github/{{ name }}.yml":                         "x",
	"other/never.jinja":                                  "{{ broken",
	"one/{% if fancy %}nothing here{% endif %}/deep/d.d": "x",
}

func TestRender(t *testing.T) {
	got, err := make1(files, nil)
	want := map[string]string{
		"demo/a.txt": "demo-long 4 hidden\n", "b.txt": "{{ name }}\n", "less": "{{ x }} d$1emo", "words": "DMo a.split('e')", "{{ later }}": "x", ".github/demo.yml": "x",
		".copier-answers.yml": "fancy: false\nkind: one\nlong: demo-long\nname: demo\n",
	}
	if err != nil || !maps.Equal(got, want) {
		t.Errorf("%v %q", err, got)
	}
	got, err = make1(files, map[string]string{"fancy": "Yes", "count": "9", "long": "{{ name }}", "name": "a b", "nobody": "x"})
	if err != nil || got["a b/a.txt"] != "{{ name }} 10 hidden\n" || got["more/c"] != "c" || got["less"] != "" || got["nothing here/deep/d.d"] != "x" {
		t.Errorf("%v %q", err, got)
	}
	if got, err := make1(files, map[string]string{"kind": "two"}); err != nil || !maps.Equal(got, map[string]string{"x": "2"}) {
		t.Errorf("%v %q", err, got)
	}
}

func TestRefuse(t *testing.T) {
	for _, c := range []struct {
		file, text string
		given      map[string]string
		want       string
	}{
		{"copier.yaml", "_tasks: ['rm -rf /']", nil, "copier.yaml:1: _tasks: tealgokit does not support this setting"},
		{"copier.yaml", "a: b\n_jinja_extensions: [x]", nil, "copier.yaml:2: _jinja_extensions"},
		{"copier.yaml", "a: {type: json}", nil, "questions of type json"},
		{"copier.yaml", "a: {type: str, multiselect: true}", nil, `"multiselect" in a question`},
		{"copier.yaml", "[x", nil, "copier.yaml: yaml"},
		{"copier.yaml", "- x", nil, "expected questions by name"},
		{"copier.yml", "", nil, "there is a copier.yaml and a copier.yml"},
		{"one/{{ name", "", nil, "one/{{ name"},
		{"one/x.jinja", "{% if %}", nil, "one/x.jinja"},
		{"one/demo/a.txt", "", nil, "both make demo/a.txt"},
		{"one/{{ long }}", "", map[string]string{"long": "../../x"}, `"../../x" is outside of the project`},
		{"one/{{ long }}", "", map[string]string{"long": "/etc/x"}, "is outside of the project"},
		{"none", "", map[string]string{"kind": "three"}, "kind: three is not one of one, two"},
		{"none", "", map[string]string{"name": "UP"}, "name: lower case only"},
		{"none", "", map[string]string{"fancy": "maybe"}, `fancy: "maybe" is neither yes nor no`},
		{"none", "", map[string]string{"count": "x"}, "count: \"x\" is no whole number"},
	} {
		with := maps.Clone(files)
		with[c.file] = c.text
		if _, err := make1(with, c.given); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s with %q: %v, want %q", c.file, c.text, err, c.want)
		}
	}
	if _, err := make1(map[string]string{"a": ""}, nil); err == nil || !strings.Contains(err.Error(), "no copier.yaml") {
		t.Error(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "copier.yaml"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/passwd", filepath.Join(dir, "x")); err != nil {
		t.Skip(err)
	}
	if _, err := render(os.DirFS(dir), nil); err == nil || !strings.Contains(err.Error(), "x is no regular file") {
		t.Error(err)
	}
}

// TestGitNames has names that some file system takes for a file of Git.
func TestGitNames(t *testing.T) {
	const copier = "name: {type: str, default: x}\n"
	for _, name := range []string{
		".git", ".GIT", ".Git", ".git.", ".git ", ".git. .", ".git::$INDEX_ALLOCATION", ".g\u200cit", "\ufeff.git", ".gi\u2064t", ".git\ufe0f", "GIT~1", "git~2",
		".gitmodules", ".GitModules.", ".gitmodule\u017f", "GITMOD~1", "gi7eba~1", "a\\.git\\hooks", "a/.git",
	} {
		for _, file := range []string{"{{ name }}", "{{ name }}/hooks/pre-commit", "deep/{{ name }}/config"} {
			got, err := make1(map[string]string{"copier.yaml": copier, file: "x"}, map[string]string{"name": name})
			// On Windows a name with a colon is refused before.
			if err == nil || !strings.Contains(err.Error(), "would be a file of Git itself") && !(runtime.GOOS == "windows" && strings.Contains(name, ":") && strings.Contains(err.Error(), "is outside of the project")) {
				t.Errorf("%q makes %q, %v", name, got, err)
			}
		}
	}
	for _, name := range []string{".gitignore", ".gitattributes", ".github", ".gitkeep", "git", "x.git", ".gitx", "git~x", "my.git", ".gitlab-ci.yml"} {
		if got, err := make1(map[string]string{"copier.yaml": copier, "{{ name }}/a": "x"}, map[string]string{"name": name}); err != nil || got[name+"/a"] != "x" {
			t.Errorf("%q: %q %v", name, got, err)
		}
	}
	// What Git has in the template itself is no part of it.
	if got, err := make1(map[string]string{"copier.yaml": copier, ".git": "gitdir: x", "sub/.git/config": "x", ".gitmodules": "x", "a": "x"}, nil); err != nil || !maps.Equal(got, map[string]string{"a": "x"}) {
		t.Errorf("%q %v", got, err)
	}
}

// TestTopPoint has files at the top whose names begin with a point, as Copier
// keeps them.
func TestTopPoint(t *testing.T) {
	files := map[string]string{".gitignore": "a", ".github/workflows/ci.yml": "b", ".{{ name }}rc": "c", "...odd": "d", "sub/.x": "e"}
	want := map[string]string{".gitignore": "a", ".github/workflows/ci.yml": "b", ".demorc": "c", "...odd": "d", "sub/.x": "e"}
	for _, sub := range []string{"", "content"} {
		with := map[string]string{"copier.yaml": "name: {type: str, default: demo}\n"}
		if sub != "" {
			with["copier.yaml"] += "_subdirectory: " + sub + "\n"
		}
		for name, text := range files {
			with[path.Join(sub, name)] = text
		}
		if got, err := make1(with, nil); err != nil || !maps.Equal(got, want) {
			t.Errorf("below %q: %q %v", sub, got, err)
		}
	}
}

// TestCopier compares with Copier itself, whose path is in COPIER: the template
// above, ours, and those in the directories of TEALGOKIT_TEMPLATES.
func TestCopier(t *testing.T) {
	program := os.Getenv("COPIER")
	if program == "" {
		t.Skip("COPIER is not set")
	}
	own := t.TempDir()
	for name, text := range files {
		name = filepath.Join(own, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	type run struct {
		dir   string
		given map[string]string
	}
	runs := []run{{own, nil}, {own, map[string]string{"fancy": "yes", "name": "x y"}}}
	for _, name := range []string{"contract", "python-client", "frontend", "workspace"} {
		for _, workspace := range []string{"no", "yes"} {
			runs = append(runs, run{"../../template", map[string]string{"template": name, "tealgo_path": "/a b/\"c'<\\", "use_workspace": workspace}})
		}
	}
	for _, dir := range filepath.SplitList(os.Getenv("TEALGOKIT_TEMPLATES")) {
		runs = append(runs, run{dir, nil}, run{dir, map[string]string{"preset_name": "production"}})
	}
	for _, r := range runs {
		// A copy without Git, so that Copier takes the files as they are.
		from, to := filepath.Join(t.TempDir(), "from"), filepath.Join(t.TempDir(), "to")
		if err := os.CopyFS(from, os.DirFS(r.dir)); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(filepath.Join(from, ".git")); err != nil {
			t.Fatal(err)
		}
		if r.dir == "../../template" { // its paths start at the top of the public repository
			text, err := os.ReadFile(filepath.Join(from, "copier.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(from, "copier.yaml"), []byte(strings.Replace(string(text), "kit/template/", "", 1)), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		args := []string{"copy", "--defaults", "--quiet"}
		given := map[string]string{"project_name": "A_x.y", "author_name": "A B", "author_email": "a@b"}
		maps.Copy(given, r.given)
		for _, name := range slices.Sorted(maps.Keys(given)) {
			args = append(args, "--data", name+"="+given[name])
		}
		home := t.TempDir()
		c := exec.Command(program, append(args, from, to)...)
		c.Env = append(os.Environ(), "HOME="+home, "XDG_CONFIG_HOME="+home, "XDG_CACHE_HOME="+home, "XDG_DATA_HOME="+home, "XDG_STATE_HOME="+home, "GIT_CONFIG_GLOBAL="+os.DevNull)
		if out, err := c.CombinedOutput(); err != nil {
			t.Errorf("%s: %v\n%s", r.dir, err, out)
			continue
		}
		got, err := render(os.DirFS(from), given)
		if err != nil {
			t.Errorf("%s %v: %v", r.dir, r.given, err)
			continue
		}
		n := 0
		err = filepath.WalkDir(to, func(name string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() {
				return err
			}
			data, err := os.ReadFile(name)
			name, _ = filepath.Rel(to, name)
			text := string(data)
			if name == ".copier-answers.yml" { // it also has where the template is from
				var kept []string
				for _, line := range strings.SplitAfter(text, "\n") {
					if !strings.HasPrefix(line, "_src_path:") {
						kept = append(kept, line)
					}
				}
				text = strings.Join(kept, "")
			}
			if n++; got[name] != text {
				t.Errorf("%s %v: %s\n--- Copier\n%s\n--- ours\n%s", r.dir, r.given, name, text, got[name])
			}
			return err
		})
		if err != nil || n != len(got) {
			t.Errorf("%s %v: %d files, Copier has %d: %v", r.dir, r.given, len(got), n, err)
		}
		t.Logf("%s %v: %d files", filepath.Base(r.dir), r.given, n)
	}
}
