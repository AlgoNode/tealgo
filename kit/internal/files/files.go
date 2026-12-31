// Package files keeps what tealgokit writes where the user expects it. A project
// can come from anybody, and a link in it can lead to any file of the user.
package files

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Check refuses a path that leads through a link below a directory, or that is a
// link itself. What is above the directory does not count. For a path outside of
// it the directory is the one above both, unless that is the root: then the user
// named the whole path, and only its last part counts.
func Check(base, path string) error {
	base, err := filepath.Abs(base)
	if err != nil {
		return err
	}
	if path, err = filepath.Abs(path); err != nil {
		return err
	}
	in, err := filepath.Rel(base, path)
	for err == nil && !filepath.IsLocal(in) && filepath.Dir(base) != base {
		base = filepath.Dir(base)
		in, err = filepath.Rel(base, path)
	}
	if err != nil || filepath.Dir(base) == base {
		base, in = filepath.Dir(path), filepath.Base(path)
	}
	for part := range strings.SplitSeq(in, string(filepath.Separator)) {
		base = filepath.Join(base, part)
		info, err := os.Lstat(base)
		if errors.Is(err, fs.ErrNotExist) {
			return nil // so nothing below it exists
		}
		if err != nil {
			return err
		}
		if info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 { // Windows has links that are only irregular
			return fmt.Errorf("%s is a link, and tealgokit writes nothing through a link. Replace it, or name another place", base)
		}
	}
	return nil
}

// Create writes a new file and never over another one.
func Create(base, path string, text []byte, mode fs.FileMode) error {
	if err := Check(base, path); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, err = f.Write(text)
	return errors.Join(err, f.Close())
}
