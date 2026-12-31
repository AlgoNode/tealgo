package compiler

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"

	"github.com/AlgoNode/tealgo/compiler/front"
)

// moduleLine is what go mod init writes. golang.org/x/mod reads every form,
// but a compiler with one dependency does not need another for one line.
var moduleLine = regexp.MustCompile("(?m)^module[ \t]+([^\\s\"`(]+)[ \t\r]*(?://.*)?$")

// ModuleOf finds the Go module around a source file, whose packages a contract
// can import. Its root is the nearest directory above the file with a go.mod.
// Nothing else of go.mod counts. It returns nil if there is no module.
func ModuleOf(file string) *front.Module {
	file, err := filepath.Abs(file)
	dir := filepath.Dir(file)
	for err == nil {
		text, missing := os.ReadFile(filepath.Join(dir, "go.mod"))
		if missing == nil {
			if m := moduleLine.FindSubmatch(text); m != nil {
				name, _ := filepath.Rel(dir, file)
				return &front.Module{Path: string(m[1]), Files: below(dir), Dir: dir, File: filepath.ToSlash(name)}
			}
			return nil
		}
		if dir == filepath.Dir(dir) {
			break
		}
		dir = filepath.Dir(dir)
	}
	return nil
}

// below opens files of one directory tree. No name and no symbolic link leads
// out of it.
type below string

func (root below) Open(name string) (fs.File, error) { return os.OpenInRoot(string(root), name) }
