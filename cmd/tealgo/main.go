// Command tealgo builds TealGo contracts for the AVM.
package main

import (
	"cmp"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/internal/cli"
)

var usage = `TealGo ` + compiler.Language + ` (compiler ` + compiler.Version + `)
usage: tealgo build -o DIR [OPTION]... contract.go    build a contract into the new directory DIR
           -D NAME=VALUE    set a template value
           -avm 13|14       program version, 14 by default
           -O 0|1           leave out the optimizer or run it, 1 by default
           -lookup auto|cheap|match    find the method at lower cost where it pays, always or never
           -debug           also write source maps for the AVM debugger
           --strict         write nothing if tealgo vet has a finding or the optimizer made a mistake, and name the hints
       tealgo vet [-json] [OPTION]... contract.go    look for common mistakes, with the options of build
       tealgo get [-from MODULE=REPOSITORY]... PACKAGE[@VERSION]...    copy packages of other repositories into this module
           @VERSION         such as v1.2.3, the latest by default. none removes the copy
           -from            where a module is: an address with https or ssh, or a directory with its git repository
       tealgo get -list     show the copies and compare them with their digests
       tealgo asm [-o OUT] FILE.teal    assemble TEAL of version 13 or 14 to FILE.bin and FILE.map.json
       tealgo clientspec DIR > client.arc56.json    describe that build for client generators
       tealgo interface [OPTION]... FILE.json > shop.go    declare the methods of an ARC-56 or ARC-4 file for typed calls
           -name NAME       name of the interface, that of the contract by default
           -m METHOD        only this method, by name or signature. Can be repeated
       tealgo interface -o DIR SOURCE    the same for all *.arc56.json files below SOURCE, with a list in DIR/interfaces.tsv
       tealgo fix [OPTION]... FILE...    rewrite older forms of the language, also in Markdown files, tables (.csv) and strings of Go tests
           -d               show the changes and write nothing
           -strings         in Go tests also take strings that hold a part of a source`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, out, stderr io.Writer) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(out, usage)
		return 0
	}
	if len(args) > 0 && args[0] == "build" {
		return build(args[1:], out, stderr)
	}
	if len(args) > 0 && args[0] == "vet" {
		return vet(args[1:], out, stderr)
	}
	if len(args) > 0 && args[0] == "get" {
		return copies(args[1:], out, stderr)
	}
	if n := len(args); n == 2 && args[0] == "asm" || n == 4 && args[0] == "asm" && args[1] == "-o" {
		dest := ""
		if n == 4 {
			dest = args[2]
		}
		if err := cli.Assemble(args[n-1], dest); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	}
	if len(args) == 2 && args[0] == "clientspec" {
		if err := cli.ClientSpec(args[1], out); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	}
	if len(args) == 4 && args[0] == "interface" && args[1] == "-o" {
		if err := cli.Catalogue(args[3], args[2], stderr); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	}
	if len(args) >= 2 && args[0] == "interface" {
		options, err := parseInterface(args[1 : len(args)-1])
		if err != nil {
			fmt.Fprintf(stderr, "%v\n%s\n", err, usage)
			return 2
		}
		if err := cli.Interface(args[len(args)-1], options, out, stderr); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	}
	if len(args) > 0 && args[0] == "fix" {
		return rewrite(args[1:], out, stderr)
	}
	what := "name a command, such as build"
	if len(args) > 0 {
		what = fmt.Sprintf("there is no command %q", args[0])
		if slices.Contains([]string{"asm", "clientspec", "interface"}, args[0]) {
			what = "wrong number of arguments for " + args[0]
		}
	}
	fmt.Fprintf(stderr, "%s\n%s\n", what, usage)
	return 2
}

// build runs tealgo build.
func build(args []string, out, stderr io.Writer) int {
	var options compiler.Options
	var mode cli.Mode
	source, dir, pairs, err := split(args, nil, &mode)
	if err == nil {
		options, err = parse(pairs)
	}
	if err == nil && dir == "" {
		err = fmt.Errorf("add -o DIR, a new directory for the files of the build: tealgo build -o out %s", source)
	}
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(out, usage)
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "%v\n%s\n", err, usage)
		return 2
	}
	if err := cli.Build(source, dir, options, mode, stderr); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if version := cmp.Or(options.AVM, avm.V14.Version); version > avm.MainNet {
		fmt.Fprintf(stderr, "note: MainNet and TestNet do not accept AVM %d yet, use -avm %d for them\n", version, avm.MainNet)
	}
	return 0
}

// vet runs tealgo vet. It exits with 1 on findings and with 2 if there is no
// answer.
func vet(args []string, out, stderr io.Writer) int {
	var options compiler.Options
	var list bool
	source, _, pairs, err := split(args, &list, nil)
	if err == nil {
		options, err = parse(pairs)
	}
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(out, usage)
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "%v\n%s\n", err, usage)
		return 2
	}
	found, err := cli.Vet(source, options, list, out)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if found {
		return 1
	}
	return 0
}

// split takes the one source file, the directory after -o and the pairs of
// other options and their values from arguments in any order. The command vet
// has -json, which goes to list, and build has -o. Those of mode change nothing
// for vet, but a line of a script works for both.
func split(args []string, list *bool, mode *cli.Mode) (source, dir string, pairs []string, err error) {
	set := flag.NewFlagSet("build", flag.ContinueOnError)
	set.SetOutput(io.Discard)
	for _, name := range []string{"D", "avm", "O", "lookup"} {
		set.Func(name, "", func(value string) error {
			pairs = append(pairs, "-"+name, value)
			return nil
		})
	}
	if mode == nil {
		mode = new(cli.Mode)
	}
	set.BoolVar(&mode.Strict, "strict", false, "")
	set.BoolVar(&mode.Debug, "debug", false, "")
	if list != nil {
		set.BoolVar(list, "json", false, "")
	} else {
		set.Func("o", "", func(value string) error {
			if dir != "" || value == "" {
				return errors.New("expected one directory")
			}
			dir = value
			return nil
		})
	}
	for err = set.Parse(args); err == nil && set.NArg() > 0; err = set.Parse(set.Args()[1:]) {
		if source != "" {
			return "", "", nil, fmt.Errorf("one source file at a time, not %s and %s", source, set.Arg(0))
		}
		source = set.Arg(0)
	}
	if err == nil && source == "" {
		err = errors.New("name the source file, such as contract.go")
	}
	return source, dir, pairs, err
}

func parseInterface(args []string) (options compiler.InterfaceOptions, err error) {
	for ; len(args) > 0; args = args[2:] {
		switch {
		case len(args) > 1 && args[0] == "-name" && options.Name == "" && args[1] != "":
			options.Name = args[1]
		case len(args) > 1 && args[0] == "-m":
			options.Methods = append(options.Methods, args[1])
		default:
			return options, errors.New("expected one -name NAME or -m METHOD before the file")
		}
	}
	return options, nil
}

// parse reads pairs of an option and its value. Errors never show a template
// value.
func parse(args []string) (options compiler.Options, err error) {
	options.Templates = map[string]string{}
	seen := map[string]bool{}
	for ; len(args) > 0; args = args[2:] {
		if !slices.Contains([]string{"-D", "-avm", "-O", "-lookup"}, args[0]) || len(args) == 1 {
			return options, errors.New("expected -D NAME=VALUE, -avm VERSION, -O LEVEL or -lookup KIND before the source file")
		}
		key := args[0]
		switch value := args[1]; key {
		case "-D":
			name, text, ok := strings.Cut(value, "=")
			if !ok || name == "" {
				return options, errors.New("-D needs NAME=VALUE")
			}
			options.Templates[name] = text
			key += " " + name
		case "-avm":
			at := slices.IndexFunc(avm.Versions, func(v int) bool { return strconv.Itoa(v) == value })
			if at < 0 {
				return options, fmt.Errorf("-avm needs one of %v", avm.Versions)
			}
			options.AVM = avm.Versions[at]
		case "-O":
			if value != "0" && value != "1" {
				return options, errors.New("-O needs 0 or 1")
			}
			options.Plain = value == "0"
		case "-lookup":
			if !slices.Contains(compiler.Lookups, value) {
				return options, fmt.Errorf("-lookup needs one of %v", compiler.Lookups)
			}
			options.Lookup = value
		}
		if seen[key] {
			return options, fmt.Errorf("%s is given twice", key)
		}
		seen[key] = true
	}
	if options.Plain && options.Lookup == "cheap" {
		return options, errors.New("-lookup cheap needs -O 1")
	}
	return options, nil
}
