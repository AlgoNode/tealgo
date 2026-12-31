// Package gettest gives tests repositories that tealgo get can read without a
// network.
package gettest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
)

// Publish makes the files of a directory a repository on this machine, with one
// commit and the given tags, and sends git there for the address of that repository
// below site, such as https://github.com/AlgoNode. It can be called for several
// directories. No other setting of git counts then. The directory stays as it is.
// It returns the directory of the repository.
func Publish(t *testing.T, dir, site string, tags ...string) string {
	t.Helper()
	n := 0
	if os.Getenv("GIT_CONFIG_GLOBAL") == os.DevNull {
		n, _ = strconv.Atoi(os.Getenv("GIT_CONFIG_COUNT"))
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	name := filepath.Base(dir)
	at := filepath.Join(t.TempDir(), name)
	run := func(args ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "--git-dir=" + at, "--work-tree=" + dir}, args...)...)
		c.Dir = dir
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	run("add", "-A")
	run("commit", "-qm", "x")
	for _, tag := range tags {
		run("tag", tag)
	}
	// git takes the longest address that fits, so one name can begin with another.
	t.Setenv("GIT_CONFIG_COUNT", strconv.Itoa(n+1))
	t.Setenv(fmt.Sprintf("GIT_CONFIG_KEY_%d", n), "url."+filepath.ToSlash(at)+".insteadOf")
	t.Setenv(fmt.Sprintf("GIT_CONFIG_VALUE_%d", n), site+"/"+name)
	return at
}
