package compiler

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/front"
	"github.com/AlgoNode/tealgo/internal/account"
)

// builds holds the programs that one build embeds, directly or not. Each file
// is built once for the same template values.
type builds struct {
	options Options
	open    []string // files being built
	done    map[string]*embedded
}

// Embedded is a build that another one can hold.
type Embedded = embedded

type embedded struct {
	*front.Child
	*Artifact
	text []byte
	err  error
}

func newBuilds(options Options) *builds {
	options.Module = options.Module.Once()
	all := &builds{options: options, done: map[string]*embedded{}}
	if options.Module != nil && options.Module.File != "" {
		all.open = []string{options.Module.File}
	}
	return all
}

// embed is the front.Builder of all sources. The other file gets the same
// build as from the command line, with the options of this one.
func (all *builds) embed(file string, text []byte, values map[string]string) (*front.Child, error) {
	if slices.Contains(all.open, file) {
		return nil, front.ErrCycle
	}
	key := fmt.Sprintf("%q %q", file, values) // sorted by name
	if e := all.done[key]; e != nil {
		return e.Child, e.err
	}
	options := all.options
	options.Templates, options.Vet = values, false
	all.open = append(all.open, file)
	a, err := all.build(file, text, options)
	all.open = all.open[:len(all.open)-1]
	e := &embedded{Artifact: a, text: text, err: err}
	all.done[key] = e
	if err != nil {
		var list front.Errors
		if errors.As(err, &list) {
			for i := range list {
				if list[i].File == path.Base(file) {
					list[i].File = file
				}
			}
			e.err = list
		}
		return nil, e.err
	}
	for _, same := range all.done { // 16 and 0x10 are one value
		if same.Child != nil && same.File == file && bytes.Equal(same.Files["manifest.json"], a.Files["manifest.json"]) {
			all.done[key] = same
			return same.Child, nil
		}
	}
	e.Child = Embed(file, text, a).Child
	return e.Child, nil
}

// Embed gives a build of BuildApp a name for those that hold it.
func Embed(name string, src []byte, a *Artifact) *Embedded {
	child := &front.Child{File: name, App: a.App, Programs: [][]byte{a.Files["approval.bin"], a.Files["clear.bin"]}}
	if a.App.Signature != nil {
		child.Programs, child.Address = [][]byte{a.Files["program.bin"]}, account.Of(a.Files["program.bin"])
	}
	return &embedded{Child: child, Artifact: a, text: src}
}

// within lists the builds inside a program, each after those that it needs.
func (all *builds) within(app *front.App) (list []*embedded) {
	add := func(e *embedded) {
		if !slices.Contains(list, e) {
			list = append(list, e)
		}
	}
	for _, child := range app.Programs {
		for _, e := range all.done {
			if e.Child == child {
				for _, inner := range e.embeds {
					add(inner)
				}
				add(e)
			}
		}
	}
	return list
}

func rows(list []*embedded) []object {
	rows := []object{}
	for _, e := range list {
		files := object{"manifest.json": digest(e.Files["manifest.json"])}
		for name := range e.Size {
			files[name+".bin"] = digest(e.Files[name+".bin"])
		}
		row := object{"name": e.File, "sha256": digest(e.text), "templates": templates(e.Artifact.App),
			"imports": imports(e.Artifact.App.Sources), "files": files}
		if e.Unproved != "" {
			row["fallback"] = e.Unproved
		}
		rows = append(rows, row)
	}
	return rows
}

// shares tells how many bytes of the programs hold embedded files.
func (a *Artifact) shares() (text string) {
	taken := map[string]int{}
	for _, child := range a.App.Programs {
		pages := map[string]int{}
		for _, program := range child.Programs {
			for page := range slices.Chunk(program, avm.MaxValue) {
				pages["0x"+hex.EncodeToString(page)] = len(page)
			}
		}
		for _, code := range a.code {
			for _, in := range code {
				for _, imm := range in.Imm {
					if n := pages[imm]; n > 0 {
						taken[child.File] += n
					}
				}
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(taken)) {
		text += fmt.Sprintf("; %d of them are %s", taken[name], name)
	}
	return text
}
