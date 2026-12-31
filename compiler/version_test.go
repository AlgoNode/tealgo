package compiler

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestNoVersion refuses every contract, signature program or shared package of
// this repository that names a version: those of TealGo 0.9 name none.
func TestNoVersion(t *testing.T) {
	directive := regexp.MustCompile(`(?m)^//(tealgo:(app|lsig|package)|goavm:|algogo:).*$`)
	found := 0
	err := filepath.WalkDir("..", func(name string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && name != ".." && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules"):
			return fs.SkipDir
		case d.IsDir() || filepath.Ext(name) != ".go" || strings.HasSuffix(name, "_test.go"):
			return nil
		}
		text, err := os.ReadFile(name)
		if errors.Is(err, fs.ErrNotExist) {
			return nil // a file of a test that runs at the same time
		}
		if err != nil {
			return err
		}
		line := string(directive.Find(text))
		switch {
		case line == "":
		case !strings.HasPrefix(line, "//tealgo:") || strings.Contains(line, " version="):
			t.Errorf("%s has not the form of today: %s", name, line)
		default:
			found++
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if found < 50 {
		t.Errorf("only %d contracts", found)
	}
}

// A text of another version has many errors, and only the one that explains them
// is shown. tealgo fix is no advice for a language before the preview.
func TestOtherVersion(t *testing.T) {
	const old = "//tealgo:app version=N\npackage p\n\n//tealgo:method\nfunc who() address { return txn.Sender() }\n\n//tealgo:clear\nfunc clear() bool { return true }\n"
	for number, reason := range map[string]string{"1": "a language before TealGo 0.9", "2": "tealgo fix FILE", "7": "this compiler builds TealGo 0.9"} {
		_, err := Build("p.go", []byte(strings.Replace(old, "N", number, 1)))
		if err == nil || strings.Contains(err.Error(), "\n") || !strings.HasPrefix(err.Error(), "p.go:1:1: E_DIRECTIVE: ") || !strings.Contains(err.Error(), reason) {
			t.Errorf("version %s: %v", number, err)
		}
	}
	if _, err := Build("p.go", []byte(strings.Replace(old, " version=N", "", 1))); err == nil || !strings.Contains(err.Error(), "tealgo fix FILE") {
		t.Error(err)
	}
}
