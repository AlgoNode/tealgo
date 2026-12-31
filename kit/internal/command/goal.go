package command

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/AlgoNode/tealgo/kit/internal/files"
	"github.com/AlgoNode/tealgo/kit/internal/localnet"
)

func goalCommand(a *app) *cobra.Command {
	var console, interactive bool
	c := &cobra.Command{
		Use: "goal [GOAL_ARGS]...", Short: "Run goal, the program of the node, on the local network",
		Long: "Runs goal in the container of the node and starts the local network if it does not run. Files\n" +
			"that the arguments name are copied to it, and those that goal writes are copied back.",
		RunE: func(_ *cobra.Command, args []string) error {
			if console {
				return a.console()
			}
			n, err := a.running()
			if err != nil {
				return err
			}
			return a.goal(n, args, interactive || terminal())
		},
	}
	c.Flags().SetInterspersed(false) // what follows the first argument belongs to goal
	c.Flags().BoolVar(&console, "console", false, "open a shell beside the node, for several calls")
	c.Flags().BoolVar(&interactive, "interactive", false, "pass the input on even if it is no terminal")
	return c
}

// running returns the network and starts it if needed.
func (a *app) running() (*localnet.Network, error) {
	n, err := a.network()
	if err != nil || n != nil && n.Running {
		return n, err
	}
	var w wanted
	if n != nil {
		w.project = n.Project
	}
	quiet := *a
	quiet.out = a.err // the output is that of goal
	if _, err = quiet.start(w); err != nil {
		return nil, err
	}
	if n, err = a.network(); err == nil && n == nil {
		err = errNoNetwork
	}
	return n, err
}

func (a *app) console() error {
	if !terminal() {
		return errors.New("a console needs a terminal. For one command use tealgokit goal")
	}
	n, err := a.running()
	if err != nil {
		return err
	}
	a.note("This is a shell in %s. exit ends it.", n.Node)
	c := n.Command("exec", "--interactive", "--tty", n.Node, "bash")
	c.Stdin = os.Stdin
	return pass(c.Run())
}

// goal runs the program below a new directory of the container that mirrors
// this machine as far as the arguments name files. So a relative path means
// the same there, and a file that goal writes beside another one comes back.
func (a *app) goal(n *localnet.Network, args []string, interactive bool) error {
	here, err := os.Getwd()
	if err != nil {
		return err
	}
	local, err := os.MkdirTemp("", "tealgokit-goal-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(local)
	remote := "/tmp/" + filepath.Base(local)
	m := mirror{here: here, local: local, remote: remote, dirs: map[string]string{}}
	args, err = m.take(args)
	if err != nil {
		return err
	}
	quiet := func(args ...string) error {
		c := n.Command(args...)
		var diag bytes.Buffer
		c.Stdout, c.Stderr = nil, &diag
		if err := c.Run(); err != nil {
			return fmt.Errorf("%s %s: %s", n.Program, args[0], cmp.Or(strings.TrimSpace(diag.String()), err.Error()))
		}
		return nil
	}
	call := []string{"exec"}
	if interactive {
		call = append(call, "--interactive")
	}
	if terminal() {
		call = append(call, "--tty")
	}
	if len(m.dirs) > 0 {
		if err := quiet("cp", local+string(filepath.Separator)+".", n.Node+":"+remote); err != nil {
			return err
		}
		defer quiet("exec", n.Node, "rm", "-rf", remote)
		call = append(call, "--workdir", path.Join(remote, m.inside(here)))
	}
	c := n.Command(append(append(call, n.Node, "goal"), args...)...)
	if interactive {
		c.Stdin = os.Stdin
	}
	done := pass(c.Run())
	if len(m.dirs) > 0 {
		back := filepath.Join(local, "back")
		if err := errors.Join(quiet("cp", n.Node+":"+remote, back), m.bring(back)); err != nil {
			return errors.Join(done, err)
		}
	}
	return done
}

// mirror maps the directories of files that a call names.
type mirror struct {
	here, local, remote string
	dirs                map[string]string // by their place in the mirror
}

// inside is the place of a path of this machine below the mirror.
func (m mirror) inside(file string) string {
	volume := filepath.VolumeName(file)
	return strings.ReplaceAll(volume, ":", "") + filepath.ToSlash(file[len(volume):])
}

// take copies the files that the arguments name and returns the arguments for
// the container.
func (m mirror) take(args []string) ([]string, error) {
	out := make([]string, len(args))
	for i, arg := range args {
		option, name := "", arg
		if strings.HasPrefix(arg, "-") {
			at := strings.Index(arg, "=")
			if at < 0 {
				out[i] = arg
				continue
			}
			option, name = arg[:at+1], arg[at+1:]
		}
		out[i] = arg
		file := name
		if !filepath.IsAbs(file) {
			file = filepath.Join(m.here, file)
		}
		info, err := os.Stat(file)
		exists := err == nil && info.Mode().IsRegular()
		parent, err := os.Stat(filepath.Dir(file))
		writes := !exists && err == nil && parent.IsDir() && (i > 0 && output(args[i-1]) || output(strings.TrimSuffix(option, "=")))
		if name == "" || !exists && !writes {
			continue
		}
		dir := m.inside(filepath.Dir(file))
		m.dirs[dir] = filepath.Dir(file)
		for _, d := range []string{dir, m.inside(m.here)} {
			if err := os.MkdirAll(filepath.Join(m.local, filepath.FromSlash(d)), 0o755); err != nil {
				return nil, err
			}
		}
		if exists {
			text, err := os.ReadFile(file)
			if err == nil {
				err = os.WriteFile(filepath.Join(m.local, filepath.FromSlash(dir), filepath.Base(file)), text, 0o600)
			}
			if err != nil {
				return nil, err
			}
		}
		if filepath.IsAbs(name) {
			out[i] = option + path.Join(m.remote, m.inside(file))
		} else {
			out[i] = option + filepath.ToSlash(name)
		}
	}
	return out, nil
}

// output tells if an option of goal names a file to write.
func output(option string) bool {
	return option == "-o" || strings.HasPrefix(option, "--") && strings.Contains(option, "out")
}

// bring writes the files that are new or different to where they belong.
func (m mirror) bring(back string) error {
	for dir, target := range m.dirs {
		entries, err := os.ReadDir(filepath.Join(back, filepath.FromSlash(dir)))
		if err != nil {
			return err
		}
		for _, e := range entries {
			if !e.Type().IsRegular() {
				continue
			}
			name := filepath.Join(filepath.FromSlash(dir), e.Name())
			text, err := os.ReadFile(filepath.Join(back, name))
			if err != nil {
				return err
			}
			if before, err := os.ReadFile(filepath.Join(m.local, name)); err == nil && bytes.Equal(before, text) {
				continue
			}
			to := filepath.Join(target, e.Name())
			if err := files.Check(target, to); err != nil {
				return err
			}
			if err := os.WriteFile(to, text, 0o644); err != nil {
				return err
			}
		}
	}
	return nil
}
