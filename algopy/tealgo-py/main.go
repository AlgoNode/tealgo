// Command tealgo-py compiles Algorand Python contracts without Python.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/AlgoNode/tealgo/algopy"
	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/internal/cli"
)

const usage = `usage: tealgo-py build -o DIR [-avm 13|14] [-O 0|1] [-T NAME=VALUE ...] contract.py
       tealgo-py client [-o FILE] contract.arc56.json

The first form writes one directory in DIR for each contract and each signature
program, with the same files as tealgo. DIR must not exist. Without -avm the
avm_version of the source counts, or else 14. -T gives a TemplateVar its value:
a number, True or False, 0x with hex digits, or a str in quotes. The second form
writes a class for arc4.abi_call, to the standard output or to a new file.
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		if !errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(os.Stderr, err)
		}
		os.Exit(1)
	}
}

func run(args []string) error {
	flags := flag.NewFlagSet("tealgo-py", flag.ContinueOnError)
	flags.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	dir := flags.String("o", "", "output directory")
	version := flags.Int("avm", 0, "program version")
	templates := map[string]string{}
	flags.Func("T", "NAME=VALUE of a template", func(s string) error {
		name, value, ok := strings.Cut(s, "=")
		if _, twice := templates[name]; !ok || name == "" || twice {
			return errors.New("want NAME=VALUE, each name once")
		}
		templates[name] = value
		return nil
	})
	level := flags.Int("O", 1, "optimization level")
	if len(args) > 0 && args[0] == "client" {
		return client(args[1:])
	}
	if len(args) == 0 || args[0] != "build" {
		flags.Usage()
		return flag.ErrHelp
	}
	if err := flags.Parse(args[1:]); err != nil {
		return flag.ErrHelp
	}
	if flags.NArg() != 1 || *dir == "" || *level < 0 || *level > 1 {
		flags.Usage()
		return flag.ErrHelp
	}
	name := flags.Arg(0)
	built, err := algopy.CompileFile(name, compiler.Options{AVM: *version, Templates: templates, Plain: *level == 0})
	if err != nil {
		return err
	}
	files := map[string][]byte{}
	for _, c := range built {
		for file, data := range c.Files {
			files[filepath.Join(c.Name, file)] = data
		}
	}
	if err := cli.Publish(name, *dir, files); err != nil {
		return err
	}
	for _, c := range built {
		for _, note := range c.Notes() {
			// A file can have several contracts.
			fmt.Fprintln(os.Stderr, strings.Replace(note, "note: ", "note: "+c.Name+": ", 1))
		}
	}
	for _, c := range built {
		if v := c.Target.Version; v > avm.MainNet {
			fmt.Fprintf(os.Stderr, "note: MainNet and TestNet do not accept AVM %d yet, use -avm %d for them\n", v, avm.MainNet)
			break
		}
	}
	return nil
}

func client(args []string) error {
	flags := flag.NewFlagSet("tealgo-py client", flag.ContinueOnError)
	flags.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	to := flags.String("o", "", "output file")
	if err := flags.Parse(args); err != nil {
		return flag.ErrHelp
	}
	if flags.NArg() != 1 {
		flags.Usage()
		return flag.ErrHelp
	}
	spec, err := os.ReadFile(flags.Arg(0))
	if err != nil {
		return err
	}
	text, err := algopy.Client(spec)
	if err != nil {
		return fmt.Errorf("%s: %w", flags.Arg(0), err)
	}
	if *to == "" {
		_, err = fmt.Print(text)
		return err
	}
	f, err := os.OpenFile(*to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if _, err = f.WriteString(text); err != nil {
		return errors.Join(err, f.Close())
	}
	return f.Close()
}
