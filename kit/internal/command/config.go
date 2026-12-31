package command

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/charmbracelet/huh"
	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"
)

// setting is a choice that the user makes once for all projects.
type setting struct {
	name, title string
	values      []string
	fallback    string // or empty if nothing is chosen
}

var (
	containerEngine = setting{"container-engine", "Container engine", []string{"docker", "podman"}, "docker"}
	pyManager       = setting{"py-package-manager", "Python package manager", []string{"poetry", "uv"}, ""}
	jsManager       = setting{"js-package-manager", "JavaScript package manager", []string{"npm", "pnpm"}, ""}
)

func configCommand(a *app) *cobra.Command {
	engine := a.settingCommand(containerEngine, "Set the container engine for a local network")
	engine.Flags().BoolP("force", "f", false, "accepted as in AlgoKit, there is no question to skip")
	return group("config", "Change the settings of tealgokit", engine,
		a.settingCommand(jsManager, "Set the package manager for JavaScript"),
		a.settingCommand(pyManager, "Set the package manager for Python"))
}

func (a *app) settingCommand(s setting, short string) *cobra.Command {
	return &cobra.Command{
		Use: fmt.Sprintf("%s [%s]", s.name, strings.Join(s.values, "|")), Short: short, ValidArgs: s.values,
		Args: func(c *cobra.Command, args []string) error {
			if len(args) > 1 {
				return noArgs(c, args[1:])
			}
			if len(args) == 1 && !slices.Contains(s.values, args[0]) {
				return wrong("Invalid value: '%s' is not one of '%s'.", args[0], strings.Join(s.values, "', '"))
			}
			return nil
		},
		RunE: func(_ *cobra.Command, args []string) error {
			value := ""
			if len(args) == 1 {
				value = args[0]
			} else {
				var err error
				if value, err = s.ask(); err != nil {
					return err
				}
			}
			if err := s.save(value); err != nil {
				return err
			}
			fmt.Fprintf(a.out, "%s set to `%s`\n", s.title, value)
			return nil
		},
	}
}

func (s setting) ask() (string, error) {
	value, err := s.get()
	if err != nil {
		return "", err
	}
	if !isatty.IsTerminal(os.Stdin.Fd()) || !isatty.IsTerminal(os.Stdout.Fd()) {
		return "", fmt.Errorf("nothing changed: without a terminal, name one of %s", strings.Join(s.values, ", "))
	}
	err = question(huh.NewSelect[string]().Title(s.title).Options(huh.NewOptions(s.values...)...).Value(&value))
	return value, err
}

// configDir is the directory for the files of tealgokit, beside that of AlgoKit.
func configDir() (string, error) {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if runtime.GOOS == "windows" {
		dir = os.Getenv("APPDATA")
	}
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "tealgokit"), nil
}

// settings reads the file with all settings.
func settings() (path string, all map[string]string, err error) {
	dir, err := configDir()
	if err != nil {
		return "", nil, err
	}
	path, all = filepath.Join(dir, "config.toml"), map[string]string{}
	if _, err = toml.DecodeFile(path, &all); errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	if err != nil {
		err = fmt.Errorf("%s: %w", path, err)
	}
	return path, all, err
}

func (s setting) get() (string, error) {
	_, all, err := settings()
	if value, set := all[s.name]; set && slices.Contains(s.values, value) {
		return value, err
	}
	return s.fallback, err
}

func (s setting) save(value string) error {
	path, all, err := settings()
	if err != nil {
		return err
	}
	all[s.name] = value
	text, err := toml.Marshal(all)
	if err != nil {
		return err
	}
	return replace(path, text)
}

// replace writes a file as a whole, so that no failure leaves a part of it. It
// follows a link and keeps the mode.
func replace(path string, text []byte) error {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	mode := fs.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".tealgokit-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(text)
	if err := errors.Join(err, f.Close(), os.Chmod(f.Name(), mode)); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
