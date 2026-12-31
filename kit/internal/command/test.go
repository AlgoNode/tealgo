package command

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/joho/godotenv"
	"github.com/spf13/cobra"

	"github.com/AlgoNode/tealgo/kit/internal/project"
)

// inside names the project whose tests run. Then project.run.test can be
// tealgokit test, so that algokit project run test works too.
const inside = "TEALGOKIT_TEST"

func testCommand(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "test [-- ARG...]",
		Short: "Run the tests of the project",
		Long: "Runs the commands of project.run.test in the project file, or go test ./... without them. In a\n" +
			"workspace it runs the tests of each project. Arguments go to the last command, options for it\n" +
			"after two dashes, as in tealgokit test -- -run Counter.",
		RunE: func(_ *cobra.Command, args []string) error { return a.test(args) },
	}
}

func (a *app) test(args []string) error {
	_, members, err := a.project()
	if err != nil {
		return err
	}
	ran := 0
	var failed []string
	for _, p := range members {
		c := tests(p)
		if c == nil {
			a.debug("%s: no tests", p.Title())
			continue
		}
		ran++
		if ok, err := a.run(p, "test", c, args, a.out, a.err); err != nil {
			return err
		} else if !ok {
			failed = append(failed, p.Title())
		}
	}
	if ran == 0 {
		return errors.New("no tests: the project file has no project.run.test and there is no go.mod")
	}
	if len(failed) > 0 {
		return fmt.Errorf("the tests failed in %s", strings.Join(failed, ", "))
	}
	return nil
}

// tests returns the commands for the tests of a project, or nil.
func tests(p *project.Project) *project.Command {
	if c := p.Run["test"]; c != nil && os.Getenv(inside) != p.Dir {
		return c
	}
	for at := p.Dir; ; at = filepath.Dir(at) {
		if _, err := os.Stat(filepath.Join(at, "go.mod")); err == nil {
			return &project.Command{Commands: []string{"go test ./..."}}
		}
		if at == filepath.Dir(at) {
			return nil
		}
	}
}

// run runs an entry of project.run until one of its commands fails. The
// arguments go to the last one. An error is a wrong entry.
func (a *app) run(p *project.Project, name string, entry *project.Command, args []string, out, diag io.Writer) (ok bool, err error) {
	var steps [][]string
	for _, text := range entry.Commands {
		// AlgoKit splits a command like a shell but runs none, so there is no
		// pipe and no variable.
		step, err := splitCommand(text)
		if err != nil || len(step) == 0 {
			return false, fmt.Errorf("%s: project.run.%s: cannot read the command %q", p.File(), name, text)
		}
		steps = append(steps, step)
	}
	env := append(os.Environ(), inside+"="+p.Dir)
	if entry.EnvFile != "" {
		values, err := godotenv.Read(filepath.Join(p.Dir, entry.EnvFile))
		if errors.Is(err, os.ErrNotExist) {
			fmt.Fprintf(diag, "%s: there is no %s\n", p.Title(), entry.EnvFile)
		} else if err != nil {
			// The text of the error can have a value from the file.
			return false, fmt.Errorf("%s: %s cannot be read as an environment file", p.File(), entry.EnvFile)
		}
		for name, value := range values {
			if _, set := os.LookupEnv(name); !set {
				env = append(env, name+"="+value)
			}
		}
	}
	steps[len(steps)-1] = append(steps[len(steps)-1], args...)
	for _, step := range steps {
		c := exec.Command(step[0], step[1:]...)
		c.Dir, c.Env, c.Stdin, c.Stdout, c.Stderr = filepath.Join(p.Dir, entry.Dir), env, os.Stdin, out, diag
		if a.verbose {
			fmt.Fprintf(diag, "%s: %s\n", p.Title(), joinCommand(step...))
		}
		if err := c.Run(); err != nil {
			fmt.Fprintf(diag, "%s: %s: %v\n", p.Title(), joinCommand(step...), err)
			return false, nil
		}
	}
	return true, nil
}
