package project

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSearch looks for a project above a directory, where others can write.
func TestSearch(t *testing.T) {
	top, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	at := func(name string) string { return filepath.Join(top, filepath.FromSlash(name)) }
	for _, dir := range []string{"home/a/b", "shared/a/b", "disk/a", "space/p/x"} {
		if err := os.MkdirAll(at(dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	put := func(dir, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(at(dir), Name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const file = "[project]\nname = 'above'\n"
	put("", file)
	settings := at("gitconfig")
	t.Setenv("HOME", at("home"))
	t.Setenv("USERPROFILE", at("home"))
	t.Setenv("GIT_CONFIG_GLOBAL", settings)
	t.Setenv("GIT_CONFIG_SYSTEM", at("none")) // the Windows machines of GitHub trust every directory there
	t.Setenv("GIT_DISCOVERY_ACROSS_FILESYSTEM", "")
	t.Cleanup(func() { mine, device = isMine, deviceOf })
	foreign := map[string]bool{}
	mine = func(path string) (bool, error) { return !foreign[filepath.Dir(path)], nil }
	device = func(path string) (uint64, error) {
		if strings.HasPrefix(path, at("disk")) {
			return 1, nil
		}
		return 0, nil
	}
	find := func(dir, want, notice string) {
		t.Helper()
		p, err := Find(at(dir))
		if err != nil {
			t.Fatal(err)
		}
		if want != "-" && (!p.Found || p.Dir != at(want)) || want == "-" && (p.Found || p.Dir != at(dir)) {
			t.Errorf("%s: %v in %s, not %s", dir, p.Found, p.Dir, want)
		}
		if notice == "" && p.Notice != "" || !strings.Contains(p.Notice, notice) {
			t.Errorf("%s: %q", dir, p.Notice)
		}
	}
	find("", "", "")
	find("shared/a/b", "", "The project file is "+filepath.Join(top, Name))
	find("home/a/b", "-", "") // the search ends at the home directory
	find("home", "-", "")
	put("home", file)
	find("home/a/b", "home", "The project file is ")
	find("disk/a", "-", "") // and at the border of a file system
	t.Setenv("GIT_DISCOVERY_ACROSS_FILESYSTEM", "1")
	find("disk/a", "", "The project file is ")

	foreign[at("shared")] = true
	put("shared", file)
	find("shared/a/b", "-", "does not count: "+at("shared"))
	if _, err := Find(at("shared")); !errors.Is(err, ErrForeign) || !strings.Contains(err.Error(), "git config --global --add safe.directory") {
		t.Error(err)
	}
	put("space", "[project]\ntype = 'workspace'\nprojects_root_path = 'p'\n")
	put("space/p/x", file)
	above := func(want bool) {
		t.Helper()
		p, err := Load(at("space/p/x"))
		if err != nil {
			t.Fatal(err)
		}
		if w, err := p.Above(); err != nil || (w != nil) != want {
			t.Error(w, err)
		}
	}
	above(true)
	foreign[at("space")] = true
	above(false)
	delete(foreign, at("space"))
	foreign[at("space/p/x")] = true
	if w, err := Load(at("space")); err != nil {
		t.Error(err)
	} else if _, err := w.Members(); !errors.Is(err, ErrForeign) {
		t.Error(err)
	}

	for text, want := range map[string]bool{
		at("shared"): true, "*": true, top + "/*": true, "~/../shared": false, at("home"): false, at("shar"): false, at("shared") + "\n\tdirectory =": false,
	} {
		if err := os.WriteFile(settings, []byte("[safe]\n\tdirectory = "+filepath.ToSlash(text)+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := Find(at("shared")); (err == nil) != want {
			t.Errorf("safe.directory %s: %v", text, err)
		}
	}
}

// TestOwner has a file of this user and one of the system.
func TestOwner(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if ok, err := isMine(path); err != nil || !ok {
		t.Error(ok, err)
	}
	if ok, err := isMine(filepath.Join(t.TempDir(), "nothing")); err == nil || ok {
		t.Error("a missing file is mine")
	}
}
