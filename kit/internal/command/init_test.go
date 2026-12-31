package command

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestPublic has a clone of TealGo with a commit that the public repository has,
// and one that it does not have.
func TestPublic(t *testing.T) {
	clone := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", clone, "-c", "user.name=x", "-c", "user.email=x@example.com", "-c", "commit.gpgSign=false"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %q: %s", args, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "--quiet")
	git("commit", "--quiet", "--allow-empty", "-m", "a")
	pushed := git("rev-parse", "HEAD")
	git("commit", "--quiet", "--allow-empty", "-m", "b")
	own := git("rev-parse", "HEAD")
	git("remote", "add", "mine", "https://github.com/somebody/tealgo")
	git("update-ref", "refs/remotes/mine/main", own)
	git("remote", "add", "origin", "git@github.com:AlgoNode/tealgo.git")
	git("update-ref", "refs/remotes/origin/main", pushed)
	for commit, want := range map[string]string{pushed: pushed, own: "", "": "", strings.Repeat("1", 40): ""} {
		if got := public(clone, commit); got != want {
			t.Errorf("%s: %q", commit, got)
		}
	}
	for url, want := range map[string]bool{
		"https://github.com/AlgoNode/tealgo": true, "ssh://git@github.com/AlgoNode/tealgo": true,
		"https://github.com/AlgoNode/tealgo-x": false, "https://example.com/github.com/AlgoNode/tealgo": false,
	} {
		git("remote", "set-url", "origin", url)
		if got := public(clone, pushed); (got != "") != want {
			t.Errorf("%s: %q", url, got)
		}
	}
	if got := public(filepath.Join(clone, "none"), pushed); got != "" {
		t.Error(got)
	}
}
