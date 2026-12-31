package files

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCheck(t *testing.T) {
	top, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"project/real", "other", "home"} {
		if err := os.MkdirAll(filepath.Join(top, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	link := func(to, at string) {
		t.Helper()
		if err := os.Symlink(filepath.FromSlash(to), filepath.Join(top, at)); err != nil {
			t.Skip(err)
		}
	}
	link("../other", "project/out")
	link("real", "project/near")
	link("../away/nothing", "project/.env")
	link("project", "alias")
	link("other", "beside")
	for path, want := range map[string]bool{
		"project/new": true, "project/real/new": true, "project/real/a/b/c": true, "project/real": true, "other/x": true, "alias/real/x": false,
		"project/out/x": false, "project/out": false, "project/near/x": false, "project/.env": false, "project/real/../out/x": false, "beside/x": false,
	} {
		if err := Check(filepath.Join(top, "project"), filepath.Join(top, path)); (err == nil) != want {
			t.Errorf("%s: %v", path, err)
		}
	}
	// The way to the project itself can have links.
	if err := Check(filepath.Join(top, "alias"), filepath.Join(top, "alias/real/x")); err != nil {
		t.Error(err)
	}
	if err := Create(filepath.Join(top, "project"), filepath.Join(top, "project/.env"), []byte("x"), 0o600); err == nil {
		t.Error("it wrote through a link")
	}
	path := filepath.Join(top, "project/a")
	if err := Create(top, path, []byte("x"), 0o600); err != nil {
		t.Error(err)
	}
	if err := Create(top, path, []byte("y"), 0o600); err == nil {
		t.Error("it wrote over a file")
	}
}
