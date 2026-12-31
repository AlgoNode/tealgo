package nofallback

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// apart are packages that people copy and tests that never build here.
var apart = []string{"agenttest/tasks", "docs/playground", "examples/golden", "kit/internal", "kit/template", "starter", "tealtest/golden"}

// Every test package and every script of ours that builds contracts has to fail
// on a fallback.
func TestEveryBuilder(t *testing.T) {
	root := "../.."
	builds := regexp.MustCompile(`"github.com/AlgoNode/tealgo/(compiler|algopy|internal/cli|tealtest|cryptolab/wallet)"`)
	need, has := map[string]bool{}, map[string]bool{}
	scripts := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name, _ := filepath.Rel(root, path)
		if d.IsDir() {
			if slices.Contains([]string{"node_modules", "out", ".git"}, d.Name()) || slices.Contains(apart, filepath.ToSlash(name)) {
				return filepath.SkipDir
			}
			return nil
		}
		script := strings.HasSuffix(name, ".sh")
		if !script && !strings.HasSuffix(name, "_test.go") {
			return nil
		}
		text, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		source := string(text)
		if script {
			// The others are read by one of these. node.sh gets a node.
			if strings.Contains(source, "\nset -euo pipefail\n") && (strings.Contains(source, "tealgo") || strings.Contains(source, "stdlib/")) && name != "tealtest/node.sh" && !strings.HasPrefix(name, "mobile") {
				scripts++
				if !strings.Contains(source, "TEALGO_FALLBACK") {
					t.Errorf("%s: add export TEALGO_FALLBACK=refuse", name)
				}
			}
			return nil
		}
		dir := filepath.Dir(name)
		need[dir] = need[dir] || builds.MatchString(source) || dir == "compiler"
		has[dir] = has[dir] || strings.Contains(source, `"github.com/AlgoNode/tealgo/internal/nofallback"`)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	packages := 0
	for dir := range need {
		if !need[dir] {
			continue
		}
		packages++
		if !has[dir] && dir != "tools/samebytes" { // its main package has it
			t.Errorf("%s: import internal/nofallback in one of the tests", dir)
		}
	}
	// So that a change of the search does not leave out what it found before.
	// The public tree has a part of them.
	wantPackages, wantScripts := 16, 24
	if _, err := os.Stat(filepath.Join(root, "release/public/files.tsv")); err != nil {
		wantPackages, wantScripts = 10, 5
	}
	if packages < wantPackages || scripts < wantScripts {
		t.Fatalf("found %d packages and %d scripts instead of %d and %d", packages, scripts, wantPackages, wantScripts)
	}
}
