package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"github.com/rogpeppe/go-internal/diff"

	"github.com/AlgoNode/tealgo/internal/fix"
)

// rewrite runs tealgo fix. It rewrites files of the preview in their place and
// lists those that it changes. A file that fails stays as it is, and the others
// go on.
func rewrite(args []string, out, stderr io.Writer) int {
	set := flag.NewFlagSet("fix", flag.ContinueOnError)
	set.SetOutput(io.Discard)
	show := set.Bool("d", false, "")
	parts := set.Bool("strings", false, "")
	err := set.Parse(args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(out, usage)
		return 0
	}
	if err == nil && set.NArg() == 0 {
		err = errors.New("name the files to rewrite, such as contract.go")
	}
	if err != nil {
		fmt.Fprintf(stderr, "%v\n%s\n", err, usage)
		return 2
	}
	code := 0
	for _, name := range set.Args() {
		if err := rewriteFile(name, *show, *parts, out); err != nil {
			fmt.Fprintf(stderr, "%s: %v\n", name, err)
			code = 1
		}
	}
	return code
}

func rewriteFile(name string, show, parts bool, out io.Writer) error {
	info, err := os.Stat(name)
	if err != nil {
		return err
	}
	text, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	options := fix.Options{Strings: parts, Declared: map[string]bool{}}
	if filepath.Ext(name) == ".go" { // the other files of a package
		siblings, err := filepath.Glob(filepath.Join(filepath.Dir(name), "*.go"))
		if err != nil {
			return err
		}
		for _, other := range siblings {
			if more, err := os.ReadFile(other); err == nil && other != name && !strings.HasSuffix(other, "_test.go") {
				maps.Copy(options.Declared, fix.Declared(text, more))
			}
		}
	}
	fixed, err := fix.File(name, text, options)
	if err != nil || bytes.Equal(fixed, text) {
		return err
	}
	if show {
		_, err = out.Write(diff.Diff(name, text, name+" (fixed)", fixed))
		return err
	}
	if err := os.WriteFile(name, fixed, info.Mode().Perm()); err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, name)
	return err
}
