package command

import (
	"encoding/json"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/compiler/front"
	"github.com/AlgoNode/tealgo/kit/internal/build"
)

func vetCommand(a *app) *cobra.Command {
	o, list := &options{}, false
	c := &cobra.Command{
		Use:   "vet [flags] [PATH]...",
		Short: "Look for common mistakes in TealGo contracts",
		Long: "Runs the checks of tealgo vet on the contracts of the project, or of the files and\n" +
			"directories that you name. The exit code is 1 with findings, hints do not count, and 2 if a\n" +
			"contract could not be checked. Algorand Python contracts are not checked.",
		RunE: func(_ *cobra.Command, args []string) error { return a.vet(o, list, args) },
	}
	o.add(c, "")
	for _, name := range []string{"out-dir", "version", "lookup", "optimization-level"} { // these are for builds
		c.Flags().Lookup(name).Hidden = true
	}
	c.Flags().BoolVar(&list, "json", false, "write one JSON list, with the fields of tealgo vet")
	return c
}

// found is a finding with the names that tealgo vet -json gives its parts.
type found struct {
	File    string   `json:"file"`
	Line    int      `json:"line"`
	Column  int      `json:"column"`
	Rule    string   `json:"rule"`
	Level   string   `json:"level"`
	Message string   `json:"message"`
	Repair  string   `json:"repair"`
	Methods []string `json:"methods,omitempty"`
}

func (a *app) vet(o *options, list bool, args []string) error {
	options, err := o.compiler()
	if err != nil {
		return err
	}
	paths, err := a.paths(args)
	if err != nil {
		return err
	}
	sources, err := find(paths, build.Where{Only: build.TealGo})
	if err != nil {
		return err
	}
	rows, broken := a.check(sources, options)
	findings := 0
	for _, r := range rows {
		if r.Level != "hint" {
			findings++
		}
		if !list {
			fmt.Fprintln(a.out, r)
		}
	}
	if list {
		e := json.NewEncoder(a.out)
		e.SetEscapeHTML(false)
		e.SetIndent("", "  ")
		if err := e.Encode(rows); err != nil {
			return err
		}
	}
	switch {
	case broken > 0:
		return exit{code: exitUsage, err: fmt.Errorf("%d of %d contracts could not be checked", broken, len(sources))}
	case findings > 0:
		return exit{code: exitFailed}
	case len(sources) == 0:
		a.note("no TealGo contracts found")
	}
	return nil
}

func (f found) String() string {
	return fmt.Sprintf("%s:%d:%d: %s: %s: %s. Repair: %s", f.File, f.Line, f.Column, f.Level, f.Rule, f.Message, f.Repair)
}

// check runs the checks on each source. It says which ones it could not check.
func (a *app) check(sources []*build.Source, options compiler.Options) (rows []found, broken int) {
	rows = []found{}
	for _, s := range sources {
		text, err := s.Read()
		options.Module = compiler.ModuleOf(s.Path)
		var all []front.Finding
		if err == nil {
			all, _, err = build.WithTemplates(options, func(options compiler.Options) ([]front.Finding, error) {
				return compiler.Vet(s.Path, text, options)
			})
		}
		if err != nil {
			broken++
			a.note("%v", s.Rename(err))
			continue
		}
		for _, f := range all {
			rows = append(rows, found{s.Name(f.File), f.Line, f.Col, f.ID, f.Level(), f.Reason, f.Repair, f.Methods})
		}
	}
	return rows, broken
}
