package command

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/kballard/go-shellquote"
	"github.com/spf13/cobra"
)

func completionsCommand(a *app) *cobra.Command {
	return group("completions", "Install or remove the completions for the shell",
		a.shellCommand("install", "Install the completions for bash or zsh", a.install),
		a.shellCommand("uninstall", "Remove the completions for bash or zsh", a.uninstall))
}

// shell is where the completions of one shell are.
type shell struct {
	name    string
	script  string // written by us
	profile string // of the user, gets one line
	line    string
}

func (a *app) shellCommand(use, short string, do func(*cobra.Command, shell) error) *cobra.Command {
	var name string
	names := []string{"bash", "zsh"}
	c := &cobra.Command{
		Use: use, Short: short, Args: noArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			if name != "" && !slices.Contains(names, name) {
				return wrong("Invalid value for '--shell': '%s' is not one of 'bash', 'zsh'.", name)
			}
			if name == "" {
				if name = filepath.Base(os.Getenv("SHELL")); !slices.Contains(names, name) {
					return errors.New("cannot tell the shell, name it with --shell bash or --shell zsh")
				}
			}
			s, err := newShell(name)
			if err != nil {
				return err
			}
			return do(c, s)
		},
	}
	c.Flags().StringVar(&name, "shell", "", "bash or zsh, by default the shell in use")
	return c
}

func newShell(name string) (s shell, err error) {
	if runtime.GOOS == "windows" {
		return s, errors.New("there are no completions for the shells of Windows")
	}
	dir, err := configDir()
	if err != nil {
		return s, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return s, err
	}
	if other := os.Getenv("ZDOTDIR"); name == "zsh" && other != "" {
		home = other
	}
	s = shell{name: name, script: filepath.Join(dir, "completions."+name), profile: filepath.Join(home, "."+name+"rc")}
	s.line = ". " + shellquote.Join(s.script)
	return s, nil
}

// text returns the profile and whether it has our line.
func (s shell) text() (text string, installed bool, err error) {
	data, err := os.ReadFile(s.profile)
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return string(data), slices.Contains(strings.Split(string(data), "\n"), s.line), err
}

func (a *app) install(c *cobra.Command, s shell) error {
	var script bytes.Buffer
	var err error
	if s.name == "zsh" {
		script.WriteString("(( $+functions[compdef] )) || { autoload -Uz compinit && compinit; }\n")
		err = c.Root().GenZshCompletion(&script)
	} else {
		err = c.Root().GenBashCompletionV2(&script, true)
	}
	if err != nil {
		return err
	}
	text, installed, err := s.text()
	if err != nil {
		return err
	}
	if err := replace(s.script, script.Bytes()); err != nil {
		return err
	}
	if installed {
		fmt.Fprintf(a.out, "%s already loads the completions\n", s.profile)
		return nil
	}
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	if err := replace(s.profile, []byte(text+s.line+"\n")); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "Completions installed for %s. They work in a new shell, or after `. %s`\n", s.name, s.profile)
	return nil
}

func (a *app) uninstall(_ *cobra.Command, s shell) error {
	text, installed, err := s.text()
	if err != nil {
		return err
	}
	if installed {
		lines := slices.DeleteFunc(strings.Split(text, "\n"), func(line string) bool { return line == s.line })
		if err := replace(s.profile, []byte(strings.Join(lines, "\n"))); err != nil {
			return err
		}
	}
	if err := os.Remove(s.script); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if !installed {
		fmt.Fprintf(a.out, "Completions are not installed for %s\n", s.name)
		return nil
	}
	fmt.Fprintf(a.out, "Completions removed for %s\n", s.name)
	return nil
}
