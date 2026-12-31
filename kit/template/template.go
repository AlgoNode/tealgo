// Package template has the templates of tealgokit init. They are templates of
// Copier, and docs/TEALGOKIT.md says how they are made.
package template

import (
	"embed"
	"io/fs"
	"strings"
)

//go:generate go test . -run TestCopies -update

//go:embed copier.yaml all:contract all:python-client all:frontend all:workspace
var files embed.FS

// Names are the templates that a user can choose, with the projects of each.
var Names = []struct {
	Name, Title string
	Projects    []string
}{
	{"contract", "A contract with a test", []string{"contract"}},
	{"python-client", "A contract with a client in Python", []string{"contract", "python-client"}},
	{"frontend", "A contract with a page in TypeScript", []string{"contract", "frontend"}},
}

// Workspace is the template of the directory around projects.
const Workspace = "workspace"

// place is where the public repository has the templates. copier.yaml is at its
// top, so that Copier and AlgoKit find it.
const place = "kit/template/"

// Files is the template directory as Copier sees it in the public repository.
var Files fs.FS = root{}

type root struct{}

func (root) Open(name string) (fs.File, error) { return files.Open(strings.TrimPrefix(name, place)) }
