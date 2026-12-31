package localnet

import (
	"os"
	"path/filepath"
	"testing"
)

// TestWriteLinks has links where the files of a network go.
func TestWriteLinks(t *testing.T) {
	for _, name := range []string{"localnet", "localnet/.env", "localnet/docker-compose.yml"} {
		top := t.TempDir()
		at := filepath.Join(top, "tealgokit", name)
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(top, "mine"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(top, "mine", filepath.Ext(name)), at); err != nil {
			t.Skip(err)
		}
		if err := new(Engine).New("", filepath.Join(top, "tealgokit")).Write(Defaults); err == nil {
			t.Error(name, "it wrote through a link")
		}
		if entries, err := os.ReadDir(filepath.Join(top, "mine")); err != nil || len(entries) > 0 {
			t.Error(name, entries, err)
		}
	}
}
