package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/kit/internal/faketest"
)

// The programs that a test needs beside tealgokit, but the fake gh. They are in Go
// because Windows has no shell scripts.
func init() {
	for name, run := range map[string]func(args []string) int{
		"algokitgen": generator(""), "algokitgen-py": generator(""), "docker": engine, "dump": dump,
		// Those of Unix that a command of a project file can name. Only Windows gets them.
		"cat":   func([]string) int { return ended(io.Copy(os.Stdout, os.Stdin)) },
		"echo":  func(args []string) int { return ended(fmt.Println(strings.Join(args, " "))) },
		"false": func([]string) int { return 1 },
		"printenv": func(args []string) int {
			value, set := os.LookupEnv(args[0])
			if !set {
				return 1
			}
			return ended(fmt.Println(value))
		},
		"pwd": func([]string) int {
			dir, err := os.Getwd()
			if err != nil {
				return ended(0, err)
			}
			return ended(fmt.Println(dir))
		},
		// It fails like sh -c "echo out; exit 7".
		"fails": func(args []string) int { fmt.Println(strings.Join(args, " ")); return 7 },
	} {
		faketest.Programs[name] = run
	}
	for _, name := range []string{"bash", "bun", "node", "npm", "pipx", "pnpm", "poetry", "uv"} {
		faketest.Programs[name] = generator(name + " ")
	}
}

func ended[T any](_ T, err error) int {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

// add writes to the end of a file.
func add(file, text string) error {
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(text); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// generator stands for the generators of AlgoKit in a project, and for the programs
// that get one or that get packages. It writes down its arguments, copies the
// interface as the client, and fails if it is told to.
func generator(name string) func([]string) int {
	return func(args []string) int {
		if err := add(filepath.Join(os.Getenv("HOME"), "calls"), name+strings.Join(args, " ")+"\n"); err != nil {
			return ended(0, err)
		}
		if at, err := os.Getwd(); err != nil || os.WriteFile(filepath.Join(os.Getenv("HOME"), "where"), []byte(at), 0o644) != nil {
			return 2
		}
		if slices.Contains(args, "--fail") {
			fmt.Fprintln(os.Stderr, "no such option")
			return 7
		}
		from, to := slices.Index(args, "-a"), slices.Index(args, "-o")
		if from < 0 || to < 0 {
			return 0
		}
		text, err := os.ReadFile(args[from+1])
		if err == nil {
			err = os.WriteFile(args[to+1], text, 0o644)
		}
		return ended(0, err)
	}
}

// engine is a docker that writes its calls to a file and knows the containers
// of a list. Its up fails unless a file says that it works.
func engine(args []string) int {
	file := func(name string) string { return filepath.Join(os.Getenv("FAKE"), name) }
	call := strings.Join(args, " ")
	if err := add(file("calls"), call+"\n"); err != nil {
		return ended(0, err)
	}
	if strings.Contains(call, " up ") {
		if _, err := os.Stat(file("works")); err != nil {
			return 1
		}
		return 0
	}
	for start, name := range map[string]string{
		"compose version --short":                    "version",
		"ps --all --filter label=tealgokit.localnet": "networks",
		"ps --filter publish=":                       "owner",
		"ps --quiet --filter label=com.docker.compose.project=tealgokit_localnet": "rest",
	} {
		if strings.HasPrefix(call, start) {
			text, err := os.ReadFile(file(name))
			os.Stdout.Write(text)
			return ended(0, err)
		}
	}
	return 0
}

// dump is a program that deploys. It writes down what it got, and beside it the
// arguments of all programs where the system tells them.
func dump(args []string) int {
	dir, err := os.Getwd()
	if err != nil {
		return ended(0, err)
	}
	text := plain(dir) + "\n"
	for _, arg := range args {
		text += "arg " + arg + "\n"
	}
	var set []string
	for _, one := range os.Environ() {
		if kind, _, ok := strings.Cut(one, "_"); ok && slices.Contains([]string{"ALGOD", "INDEXER", "DEPLOYER", "DISPENSER", "X"}, kind) {
			set = append(set, one)
		}
	}
	slices.Sort(set)
	text += strings.Join(set, "\n") + "\n"
	lines, _ := filepath.Glob("/proc/[0-9]*/cmdline")
	seen := ""
	for _, file := range lines {
		line, _ := os.ReadFile(file)
		seen += strings.ReplaceAll(string(line), "\x00", " ")
	}
	if err := add(os.Getenv("DUMP"), text); err != nil {
		return ended(0, err)
	}
	if err := add(os.Getenv("DUMP")+".lines", seen); err != nil {
		return ended(0, err)
	}
	code := 0
	fmt.Sscan(os.Getenv("X_CODE"), &code)
	return code
}
