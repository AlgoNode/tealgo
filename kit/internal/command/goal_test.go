package command

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

var epoch = time.Unix(1, 0)

// TestMirror plays the container with a copy of the directory for it.
func TestMirror(t *testing.T) {
	top := t.TempDir()
	here, other, local := filepath.Join(top, "here"), filepath.Join(top, "other"), filepath.Join(top, "local")
	write := func(name, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	files := func(dir string) map[string]string {
		t.Helper()
		all := map[string]string{}
		err := filepath.WalkDir(dir, func(path string, e os.DirEntry, err error) error {
			if err != nil || e.IsDir() {
				return err
			}
			text, err := os.ReadFile(path)
			all[path] = string(text)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return all
	}
	write(filepath.Join(here, "sub/a.teal"), "a")
	write(filepath.Join(here, "secret"), "not named")
	write(filepath.Join(other, "tx"), "tx")
	write(filepath.Join(other, "same"), "same")

	// C:\a\b is C/a/b in the container.
	in := func(path string) string {
		volume := filepath.VolumeName(path)
		rest := filepath.ToSlash(path[len(volume):])
		if volume != "" {
			return "/" + strings.TrimSuffix(volume, ":") + rest
		}
		return rest
	}
	remote := "/tmp/x"
	m := mirror{here: here, local: local, remote: remote, dirs: map[string]string{}}
	args, err := m.take([]string{"clerk", "compile", "sub/a.teal", "../other/same", "-o", "out.bin", "--tx=" + filepath.Join(other, "tx"), "--result-out", filepath.Join(other, "new"),
		"-n", "/no/such/file", "--app-arg", "str:a/b", ""})
	want := []string{"clerk", "compile", "sub/a.teal", "../other/same", "-o", "out.bin", "--tx=" + remote + in(other) + "/tx", "--result-out", remote + in(other) + "/new",
		"-n", "/no/such/file", "--app-arg", "str:a/b", ""}
	if err != nil || !slices.Equal(args, want) {
		t.Fatalf("%v\n%q\n%q", err, args, want)
	}
	sent := files(local)
	if want := map[string]string{
		filepath.Join(local, in(here), "sub/a.teal"): "a", filepath.Join(local, in(other), "tx"): "tx", filepath.Join(local, in(other), "same"): "same"}; !maps.Equal(sent, want) {
		t.Errorf("sent %q", sent)
	}

	// goal writes beside its input, into the named files and over an input.
	before := files(top)
	back := filepath.Join(top, "back")
	for path, text := range sent {
		write(back+path[len(local):], text)
	}
	write(filepath.Join(back, in(here), "sub/a.teal.tok"), "tok")
	write(filepath.Join(back, in(here), "out.bin"), "out")
	write(filepath.Join(back, in(other), "tx"), "signed")
	write(filepath.Join(back, in(other), "new"), "new")
	old := os.Chtimes(filepath.Join(other, "same"), epoch, epoch)
	if err := m.bring(back); err != nil || old != nil {
		t.Fatal(err, old)
	}
	maps.Copy(before, map[string]string{
		filepath.Join(here, "sub/a.teal.tok"): "tok", filepath.Join(here, "out.bin"): "out", filepath.Join(other, "tx"): "signed", filepath.Join(other, "new"): "new"})
	if err := os.RemoveAll(back); err != nil {
		t.Fatal(err)
	}
	if after := files(top); !maps.Equal(after, before) {
		t.Errorf("after the call:\n%q\nwant\n%q", after, before)
	}
	if info, err := os.Stat(filepath.Join(other, "same")); err != nil || !info.ModTime().Equal(epoch) {
		t.Error("a file that did not change was written", err)
	}
}

// TestMirrorLink has a link where goal writes its result.
func TestMirrorLink(t *testing.T) {
	top := t.TempDir()
	here, back := filepath.Join(top, "here"), filepath.Join(top, "back")
	for _, dir := range []string{here, filepath.Join(back, "x")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(back, "x/out"), []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../planted", filepath.Join(here, "out")); err != nil {
		t.Skip(err)
	}
	m := mirror{here: here, local: filepath.Join(top, "local"), dirs: map[string]string{"x": here}}
	if err := m.bring(back); err == nil || !strings.Contains(err.Error(), "is a link") {
		t.Error(err)
	}
	if _, err := os.Stat(filepath.Join(top, "planted")); err == nil {
		t.Error("it wrote through the link")
	}
}
