package command

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/kit/internal/build"
	"github.com/AlgoNode/tealgo/kit/internal/files"
)

// analysis has the options of task analyze.
type analysis struct {
	below, diff bool
	reports     string
	without     []string
}

func (a *app) analyzeCommand() *cobra.Command {
	var o analysis
	c := &cobra.Command{
		Use: "analyze [flags] INPUT_PATHS...", Short: "Look for common mistakes in TealGo contracts",
		Long: "Runs the checks of tealgokit vet with the options of AlgoKit, and keeps a report for each contract.\n" +
			"It reads the source of a TealGo contract, not TEAL. Checks do not replace tests or an audit.",
		Args: atLeast("INPUT_PATHS..."),
		RunE: func(_ *cobra.Command, args []string) error { return a.analyze(o, args) },
	}
	f := c.Flags()
	f.BoolVarP(&o.below, "recursive", "r", false, "look below the directories too")
	f.Bool("force", false, "accepted as in AlgoKit, there is no question to skip")
	f.BoolVar(&o.diff, "diff", false, "fail if a report is other than the last one, and only then")
	f.StringVarP(&o.reports, "output", "o", filepath.Join(".algokit", "static-analysis", "snapshots"), "`DIRECTORY` for the reports")
	f.StringArrayVarP(&o.without, "exclude", "e", nil, "leave out a `RULE`, once for each")
	return c
}

func (a *app) analyze(o analysis, args []string) error {
	for _, name := range args {
		if filepath.Ext(name) == ".teal" {
			return wrong("%s: the checks read the source of a TealGo contract, not TEAL. Name the .go file. For TEAL there is Tealer", name)
		}
	}
	sources, err := find(args, build.Where{Only: build.TealGo})
	if err != nil {
		return err
	}
	if !o.below {
		named := map[string]bool{}
		for _, name := range args {
			if path, err := filepath.Abs(name); err == nil {
				named[path] = true
			}
		}
		sources = slices.DeleteFunc(sources, func(s *build.Source) bool { return !named[s.Path] && !named[filepath.Dir(s.Path)] })
	}
	if len(sources) == 0 {
		a.note("no TealGo contracts found")
		return nil
	}
	options, err := (&options{avm: avm.V14.Version, level: 1, lookup: compiler.Lookups[0]}).compiler()
	if err != nil {
		return err
	}
	last := make([][]byte, len(sources))
	for i, s := range sources {
		last[i], err = os.ReadFile(o.report(s))
		if errors.Is(err, fs.ErrNotExist) && o.diff {
			return fmt.Errorf("there is no last report for %s. Run the command once without --diff", s.Show)
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	used := map[string]bool{}
	findings, broken, changed := 0, 0, 0
	for i, s := range sources {
		rows, failed := a.check([]*build.Source{s}, options)
		if broken += failed; failed > 0 {
			continue
		}
		rows = slices.DeleteFunc(rows, func(r found) bool {
			used[r.Rule] = true
			return slices.Contains(o.without, r.Rule)
		})
		for _, r := range rows {
			if r.Level != "hint" {
				findings++
			}
			fmt.Fprintln(a.out, r)
		}
		var text bytes.Buffer
		e := json.NewEncoder(&text)
		e.SetEscapeHTML(false)
		e.SetIndent("", "  ")
		if err := e.Encode(rows); err != nil {
			return err
		}
		if o.diff && !bytes.Equal(text.Bytes(), last[i]) {
			changed++
			a.note("%s: the report is other than the last one", s.Show)
			a.changes(last[i], rows)
		}
		if err := files.Check(".", o.report(s)); err != nil {
			return err
		}
		if err := replace(o.report(s), text.Bytes()); err != nil {
			return err
		}
	}
	for _, rule := range o.without {
		if !used[rule] {
			a.note("--exclude %s changed nothing: no contract has a finding of that rule", rule)
		}
	}
	a.note("%d contracts, %d findings. Reports: %s", len(sources), findings, build.Show(o.reports))
	switch {
	case broken > 0:
		return fmt.Errorf("%d of %d contracts could not be checked", broken, len(sources))
	case changed > 0, findings > 0 && !o.diff:
		return exit{code: exitFailed}
	}
	return nil
}

// report is the file for a source. Its path follows that of the source, so two
// contracts with the same name have two reports.
func (o analysis) report(s *build.Source) string {
	name := s.Show
	if !filepath.IsLocal(name) {
		name = strings.TrimPrefix(filepath.ToSlash(name[len(filepath.VolumeName(name)):]), "/")
	}
	return filepath.Join(o.reports, filepath.FromSlash(name)+".json")
}

func (a *app) changes(last []byte, now []found) {
	var before []found
	if json.Unmarshal(last, &before) != nil {
		return
	}
	lines := func(rows []found) (all []string) {
		for _, r := range rows {
			all = append(all, r.String())
		}
		return all
	}
	was, is := lines(before), lines(now)
	for _, l := range was {
		if !slices.Contains(is, l) {
			a.note("- %s", l)
		}
	}
	for _, l := range is {
		if !slices.Contains(was, l) {
			a.note("+ %s", l)
		}
	}
}

// atLeast refuses a call without arguments, and names them.
func atLeast(name string) cobra.PositionalArgs {
	return func(_ *cobra.Command, args []string) error {
		if len(args) == 0 {
			return wrong("Missing argument '%s'.", name)
		}
		return nil
	}
}

// exactly refuses a call with another number of arguments than one.
func exactly(name string) cobra.PositionalArgs {
	return func(c *cobra.Command, args []string) error {
		if err := atLeast(name)(c, args); err != nil {
			return err
		}
		return noArgs(c, args[1:])
	}
}
