package project

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// ErrForeign is the error for a project file of another user. Its commands would
// run with the rights of this one.
var ErrForeign = errors.New("belongs to another user")

// These two are other functions in tests. No test can give a file away.
var (
	mine   = isMine
	device = deviceOf
)

// trust refuses a project file of another user, with the way out that Git has for
// a repository.
func trust(dir string) error {
	path := filepath.Join(dir, Name)
	ok, err := mine(path)
	if err != nil || ok || safe(dir) {
		return err
	}
	return fmt.Errorf("%s %w, and its commands would run with your rights. If you trust it, say so as for Git: git config --global --add safe.directory %q",
		path, ErrForeign, filepath.ToSlash(dir))
}

// safe tells if the user or the machine says in the settings of Git that a
// directory is safe. The settings of the repository itself do not count.
func safe(dir string) bool {
	var all []string
	for _, scope := range []string{"--system", "--global"} {
		c := exec.Command("git", "config", scope, "--path", "--null", "--get-all", "safe.directory")
		c.Dir = filepath.VolumeName(dir) + string(filepath.Separator)
		out, err := c.Output()
		if err != nil {
			continue // there is no Git or no such setting
		}
		for one := range strings.SplitSeq(strings.TrimSuffix(string(out), "\x00"), "\x00") {
			if all = append(all, one); one == "" { // it takes the earlier ones back
				all = nil
			}
		}
	}
	dir = filepath.ToSlash(dir)
	return slices.ContainsFunc(all, func(one string) bool {
		one = filepath.ToSlash(one)
		above, below := strings.CutSuffix(one, "/*")
		return one == "*" || one == dir || below && strings.HasPrefix(dir, above+"/")
	})
}

// above returns the directory over one to look for a project in, or nothing. As
// with Git the search ends at the border of a file system. It also ends at the
// directory of the user, because what is above that belongs to others.
func above(dir string) string {
	up := filepath.Dir(dir)
	if up == dir {
		return ""
	}
	if home, err := os.UserHomeDir(); err == nil {
		a, err := os.Stat(home)
		b, failed := os.Stat(dir)
		if err == nil && failed == nil && os.SameFile(a, b) {
			return ""
		}
	}
	if os.Getenv("GIT_DISCOVERY_ACROSS_FILESYSTEM") == "" {
		a, err := device(dir)
		b, failed := device(up)
		if err != nil || failed != nil || a != b {
			return ""
		}
	}
	return up
}
