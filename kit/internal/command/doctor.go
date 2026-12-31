package command

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/atotto/clipboard"
	"github.com/spf13/cobra"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/kit/internal/project"
	"github.com/AlgoNode/tealgo/tealtest/devnode"
)

func doctorCommand(a *app) *cobra.Command {
	var copies bool
	c := &cobra.Command{
		Use: "doctor", Short: "Show versions, missing programs and the project file", Args: noArgs,
		Long: "Shows what tealgokit works with: its version, the programs that it can use, and the project\n" +
			"file as it was read. The exit code is 1 if something is wrong.",
		RunE: func(*cobra.Command, []string) error {
			text, err := diagnose()
			fmt.Fprint(a.out, text)
			if copies {
				if failed := clipboard.WriteAll(text); failed != nil {
					err = errors.Join(err, fmt.Errorf("cannot copy: %w", failed))
				}
			}
			return err
		},
	}
	c.Flags().BoolVarP(&copies, "copy-to-clipboard", "c", false, "also copy the text to the clipboard")
	return c
}

// tool is a program that some work needs.
type tool struct {
	name    string
	command []string
	purpose string
	needed  bool
}

func tools() (list []tool, err error) {
	node, _ := devnode.Find()
	engine, err := containerEngine.get()
	list = []tool{
		{"go", []string{"go", "version"}, "to run the tests of a Go module", true},
		{"git", []string{"git", "--version"}, "to keep versions of a project", false},
		{"algod", []string{cmp.Or(node, os.Getenv("TEALGO_ALGOD"), "algod"), "-v"}, "for contract tests with tealtest, set TEALGO_ALGOD", false},
		{engine, []string{engine, "--version"}, "for a local network", false},
		{engine + " compose", []string{engine, "compose", "version"}, "for a local network", false},
		{"gh", []string{"gh", "--version"}, "for a local network in a GitHub Codespace", false},
	}
	for _, m := range []struct {
		setting
		base    tool
		purpose string
	}{
		{pyManager, tool{"python", []string{"python3", "--version"}, "for Python clients and tests", false}, "for the packages of Python projects"},
		{jsManager, tool{"node", []string{"node", "--version"}, "for TypeScript clients", false}, "for the packages of TypeScript projects"},
	} {
		if m.base.name == "python" && runtime.GOOS == "windows" {
			m.base.command[0] = "python"
		}
		list = append(list, m.base)
		chosen, failed := m.get()
		err = errors.Join(err, failed)
		for _, name := range m.values {
			if chosen == "" || chosen == name {
				list = append(list, tool{name, []string{name, "--version"}, m.purpose, false})
			}
		}
	}
	return list, err
}

// version returns the line in which a program tells its version, the first one
// with a dot.
func (t tool) version() (string, error) {
	c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(c, t.command[0], t.command[1:]...).CombinedOutput()
	for line := range strings.Lines(string(out)) {
		if strings.Contains(line, ".") {
			return strings.TrimSpace(line), err
		}
	}
	return "unknown version", err
}

func diagnose() (string, error) {
	var text strings.Builder
	say := func(name, format string, args ...any) { fmt.Fprintf(&text, name+": "+format+"\n", args...) }
	say("timestamp", "%s", time.Now().UTC().Format(time.RFC3339))
	say("tealgokit", "%s", Version)
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			if s.Key == "vcs.revision" {
				say("commit", "%s", s.Value)
			}
		}
	}
	say("compiler", "%s, which builds TealGo %s", compiler.Version, compiler.Language)
	say("OS", "%s/%s", runtime.GOOS, runtime.GOARCH)

	list, err := tools()
	versions, failures := make([]string, len(list)), make([]error, len(list))
	var group sync.WaitGroup
	for i, t := range list {
		group.Go(func() {
			versions[i], failures[i] = t.version()
			if t.name != "algod" || failures[i] != nil {
				return
			}
			versions[i] = t.command[0] + ", version " + versions[i]
			if old := (*devnode.TooOld)(nil); errors.As(tooOld(t.command[0]), &old) {
				versions[i] = fmt.Sprintf("%s is %v. Get the right one: %s", t.command[0], old, devnode.Script())
			}
		})
	}
	group.Wait()
	for i, t := range list {
		switch failed := failures[i]; {
		case errors.Is(failed, exec.ErrNotFound) || errors.Is(failed, os.ErrNotExist):
			say(t.name, "not found, needed %s", t.purpose)
			if t.needed {
				err = errors.Join(err, fmt.Errorf("%s is missing", t.name))
			}
		case failed != nil:
			say(t.name, "found, but it failed: %v", failed)
		default:
			say(t.name, "%s", versions[i])
		}
	}

	text.WriteString("\n")
	here, failed := os.Getwd()
	if failed != nil {
		return text.String(), errors.Join(err, failed)
	}
	p, failed := project.Find(here)
	if failed != nil {
		return text.String(), errors.Join(err, failed)
	}
	if !p.Found {
		say("project", "none, there is no %s here or above", project.Name)
		return text.String(), err
	}
	describe(say, "", p)
	if p.Type == project.Workspace {
		members, failed := p.Members()
		err = errors.Join(err, failed)
		for _, m := range members {
			describe(say, "  ", m)
		}
	}
	return text.String(), err
}

func describe(say func(name, format string, args ...any), indent string, p *project.Project) {
	say(indent+"project", "%s, type %s, in %s", p.Title(), cmp.Or(p.Type, "not given"), p.Dir)
	indent += "  "
	if p.Type != project.Workspace {
		say(indent+"builds go to", "%s", p.Output())
	}
	if p.AlgoKit != "" {
		say(indent+"wants AlgoKit", "%s or later, tealgokit follows 2.10.2", p.AlgoKit)
	}
	if len(p.Unused) > 0 {
		say(indent+"not used yet", "%s", strings.Join(p.Unused, ", "))
	}
	if len(p.Unknown) > 0 {
		say(indent+"ignored, AlgoKit has no such key", "%s", strings.Join(p.Unknown, ", "))
	}
}
