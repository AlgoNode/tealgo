//go:build unix

package project

import (
	"os"
	"strconv"

	"golang.org/x/sys/unix"
)

// isMine tells if a file belongs to this user, or to root, who can do anything
// anyway. After sudo it can also belong to the user who called it, as with Git.
func isMine(path string) (bool, error) {
	var info unix.Stat_t
	if err := unix.Lstat(path, &info); err != nil {
		return false, &os.PathError{Op: "lstat", Path: path, Err: err}
	}
	me := os.Geteuid()
	return int(info.Uid) == me || info.Uid == 0 || me == 0 && os.Getenv("SUDO_UID") == strconv.Itoa(int(info.Uid)), nil
}

func deviceOf(path string) (uint64, error) {
	var info unix.Stat_t
	err := unix.Stat(path, &info)
	return uint64(info.Dev), err
}
