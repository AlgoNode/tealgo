package command

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/huh"
	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"

	"github.com/AlgoNode/tealgo/kit/internal/localnet"
)

// wanted is what the command line says about a network. Without an option the
// network keeps what it has.
type wanted struct {
	project, dir      string // empty for the default one
	force             bool
	avm, offset       int
	dev               bool
	avmSet, offsetSet bool
	devSet            bool
}

func localnetCommand(a *app) *cobra.Command {
	config := a.settingCommand(containerEngine, "Set the container engine, as tealgokit config container-engine does")
	config.Use = strings.Replace(config.Use, containerEngine.name, "config", 1)
	config.Flags().BoolP("force", "f", false, "accepted as in AlgoKit, there is no question to skip")
	c := group("localnet", "Run a private Algorand network in containers",
		config, a.localnetStart(), a.localnetReset(), a.localnetLogs(), a.localnetCodespace(),
		&cobra.Command{
			Use: "stop", Short: "Stop the network and keep its state", Args: noArgs,
			RunE: func(*cobra.Command, []string) error { return a.stop() },
		},
		&cobra.Command{
			Use: "console", Short: "Open a shell beside the node, for goal and other programs", Args: noArgs,
			RunE: func(*cobra.Command, []string) error { return a.console() },
		},
		&cobra.Command{
			Use: "explore", Short: "Show the network in the explorer Lora", Args: noArgs,
			RunE: func(*cobra.Command, []string) error { return a.explore("localnet") },
		})
	status := &cobra.Command{
		Use: "status", Short: "Show the addresses and the state of the network", Args: noArgs,
		Long: "Shows the addresses and the state of the network. The exit code is 1 if a part of it does not run.",
		RunE: func(*cobra.Command, []string) error { return a.status() },
	}
	images(status)
	c.AddCommand(status)
	return c
}

func images(c *cobra.Command) {
	c.Flags().Bool("check", false, "accepted as in AlgoKit, the version of tealgokit decides about the images")
}

func (a *app) localnetStart() *cobra.Command {
	var w wanted
	var name string
	c := &cobra.Command{
		Use: "start", Short: "Start the network, or make one", Args: noArgs,
		Long: "Starts a private Algorand network with algod, KMD and the indexer, at the ports and with the\n" +
			"token of AlgoKit. A network that exists starts again as it was. For another AVM version, mode or\n" +
			"other ports it is made anew, after a question.",
		RunE: func(c *cobra.Command, _ []string) (err error) {
			if w.project, err = localnet.Name(name); err != nil {
				return wrong("Invalid value for '--name': %w.", err)
			}
			w.avmSet, w.offsetSet = c.Flags().Changed("avm"), c.Flags().Changed("port-offset")
			_, err = a.start(w)
			return err
		},
	}
	f := c.Flags()
	f.SortFlags = false
	f.IntVar(&w.avm, "avm", localnet.Defaults.AVM, "14 runs the future rules, 13 those that MainNet has (v43)")
	f.IntVar(&w.offset, "port-offset", 0, "a number to add to all ports, to run beside AlgoKit LocalNet")
	mode := func(dev bool) func(string) error {
		return func(string) error {
			w.dev, w.devSet = dev, true // the last one counts, as in AlgoKit
			return nil
		}
	}
	f.BoolFuncP("dev", "d", "make a block for each group at once, as a new network does", mode(true))
	f.BoolFunc("no-dev", "make blocks every few seconds, like MainNet", mode(false))
	f.StringVarP(&name, "name", "n", "", "a network of its own, whose files you can change")
	f.StringVarP(&w.dir, "config-dir", "P", "", "directory for the files, instead of the one for all settings")
	f.BoolVar(&w.force, "force", false, "do not ask before a network is stopped or made anew")
	images(c)
	return c
}

// engine is the chosen container engine, after a check that it works.
func (a *app) engine() (*localnet.Engine, error) {
	program, err := containerEngine.get()
	if err != nil {
		return nil, err
	}
	e := &localnet.Engine{Program: program, Out: a.out, Err: a.err, Debug: a.debug}
	return e, e.Check()
}

func (a *app) start(w wanted) (*localnet.Network, error) {
	e, err := a.engine()
	if err != nil {
		return nil, err
	}
	all, err := e.Networks()
	if err != nil {
		return nil, err
	}
	base, err := configDir()
	if w.dir != "" {
		base, err = filepath.Abs(w.dir)
		base = filepath.Join(base, "tealgokit")
	}
	if err != nil {
		return nil, err
	}
	n := e.New(w.project, base)
	var old *localnet.Network
	if at := slices.IndexFunc(all, func(o *localnet.Network) bool { return o.Project == n.Project }); at >= 0 {
		old = all[at]
		if w.dir == "" {
			n.Dir = old.Dir
		}
	}
	s, err := n.Settings()
	if err != nil {
		return nil, err
	}
	if w.avmSet {
		s.AVM = w.avm
	}
	if w.offsetSet {
		s.Offset = w.offset
	}
	if w.devSet {
		s.Dev = w.dev
	}
	if err := s.Check(); err != nil {
		return nil, wrong("Invalid value: %w.", err)
	}

	var stops []*localnet.Network
	var own []localnet.Settings
	for _, other := range all {
		if !other.Running && !other.Rest {
			continue
		}
		has, err := other.Settings()
		if err != nil {
			return nil, err
		}
		own = append(own, has)
		if other.Project != n.Project {
			stops = append(stops, other)
		}
	}
	anew := false
	if old != nil {
		if anew, err = n.Changed(s); err != nil {
			return nil, err
		}
	}
	if taken := e.Taken(s, own...); len(taken) > 0 {
		return nil, blocked(taken)
	}
	for _, other := range stops {
		if err := a.confirm(w.force, "This stops the running network "+other.Project+"."); err != nil {
			return nil, err
		}
	}
	if anew {
		if err := a.confirm(w.force, "The network was made with other settings. A new one replaces it, without its accounts and applications."); err != nil {
			return nil, err
		}
	}
	for _, other := range stops {
		if err := other.Compose("stop").Run(); err != nil {
			return nil, err
		}
	}
	if anew {
		if err := old.Down(); err != nil {
			return nil, err
		}
	}
	return n, a.up(n, s)
}

func (a *app) up(n *localnet.Network, s localnet.Settings) error {
	if err := n.Write(s); err != nil {
		return err
	}
	a.note("Starting %s.", n.Project)
	if err := n.Up(s); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "%s runs with %s.\n", n.Project, describeRules(s))
	for _, service := range []string{"algod", "KMD", "indexer"} {
		fmt.Fprintf(a.out, "%-8s %s\n", service, s.URL(service))
	}
	fmt.Fprintf(a.out, "%-8s %s\n", "token", localnet.Token)
	return nil
}

func describeRules(s localnet.Settings) string {
	mode := "a block for each group"
	if !s.Dev {
		mode = "blocks every few seconds"
	}
	return fmt.Sprintf("AVM %d and %s", s.AVM, mode)
}

// blocked says who has the ports and how to go on.
func blocked(taken []localnet.Taken) error {
	var text strings.Builder
	algokit := false
	for _, t := range taken {
		fmt.Fprintf(&text, "port %d is taken by %s\n", t.Port, cmp.Or(t.Container, "another program"))
		algokit = algokit || strings.HasPrefix(t.Container, "algokit_")
	}
	stop := "Free them"
	if algokit {
		stop = "AlgoKit LocalNet runs and stays as it is. Use that one, or stop it with algokit localnet stop"
	}
	text.WriteString(stop)
	if offset := localnet.Offset(); offset != 0 {
		fmt.Fprintf(&text, ", or take other ports: tealgokit localnet start --port-offset %d", offset)
	}
	return errors.New(text.String())
}

// confirm asks before something is lost.
func (a *app) confirm(force bool, what string) error {
	if force {
		a.note("%s", what)
		return nil
	}
	if !isatty.IsTerminal(os.Stdin.Fd()) || !isatty.IsTerminal(os.Stdout.Fd()) {
		return fmt.Errorf("%s Nothing was changed. Say --force to go on", what)
	}
	yes := false
	if err := question(huh.NewConfirm().Title(what).Description("Go on?").Value(&yes)); err != nil {
		return err
	}
	if !yes {
		return errors.New("nothing was changed")
	}
	return nil
}

// network is the one that commands without a name mean, or nil.
func (a *app) network() (*localnet.Network, error) {
	e, err := a.engine()
	if err != nil {
		return nil, err
	}
	all, err := e.Networks()
	if err != nil || len(all) == 0 {
		return nil, err
	}
	return all[0], nil
}

var errNoNetwork = errors.New("there is no network, tealgokit localnet start makes one")

func (a *app) stop() error {
	n, err := a.network()
	if err != nil || n == nil || !n.Running && !n.Rest {
		if err == nil {
			a.note("No network of tealgokit runs.")
		}
		return err
	}
	if err := n.Compose("stop").Run(); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "%s is stopped. tealgokit localnet start goes on with it.\n", n.Project)
	return nil
}

func (a *app) localnetReset() *cobra.Command {
	var dir string
	c := &cobra.Command{
		Use: "reset", Short: "Replace the network by a new one with the same settings", Args: noArgs,
		RunE: func(*cobra.Command, []string) error {
			n, err := a.network()
			if err != nil {
				return err
			}
			if n == nil {
				_, err = a.start(wanted{dir: dir})
				return err
			}
			s, err := n.Settings()
			if err != nil {
				return err
			}
			var own []localnet.Settings
			if n.Running || n.Rest {
				own = append(own, s)
			}
			if taken := n.Taken(s, own...); len(taken) > 0 {
				return blocked(taken)
			}
			if err := n.Down(); err != nil {
				return err
			}
			return a.up(n, s)
		},
	}
	images(c)
	c.Flags().Bool("update", false, "accepted as in AlgoKit, the version of tealgokit decides about the images")
	c.Flags().Bool("no-update", false, "accepted as in AlgoKit")
	c.Flags().StringVarP(&dir, "config-dir", "P", "", "directory for the files if there is no network yet")
	return c
}

func (a *app) localnetLogs() *cobra.Command {
	var follow bool
	var tail string
	c := &cobra.Command{
		Use: "logs", Short: "Show what the containers wrote", Args: noArgs,
		RunE: func(*cobra.Command, []string) error {
			n, err := a.network()
			if err != nil {
				return err
			}
			if n == nil {
				return errNoNetwork
			}
			args := []string{"logs", "--tail", tail}
			if follow {
				args = append(args, "--follow")
			}
			return pass(n.Compose(args...).Run())
		},
	}
	c.Flags().BoolVarP(&follow, "follow", "f", false, "go on until interrupted")
	c.Flags().StringVar(&tail, "tail", "all", "number of last lines of each container")
	return c
}

// pass gives the exit code of another program on, which said what was wrong.
func pass(err error) error {
	var failed *exec.ExitError
	if errors.As(err, &failed) && failed.ExitCode() > 0 {
		return exit{code: failed.ExitCode()}
	}
	return err
}

func (a *app) status() error {
	n, err := a.network()
	if err != nil {
		return err
	}
	if n == nil {
		return errNoNetwork
	}
	s, err := n.Settings()
	if err != nil {
		return err
	}
	line := func(name, format string, args ...any) {
		fmt.Fprintf(a.out, "%-9s "+format+"\n", append([]any{name}, args...)...)
	}
	line("network", "%s, %s, files in %s", n.Project, describeRules(s), n.Dir)
	line("engine", "%s", n.Program)
	if !n.Running {
		return fmt.Errorf("%s does not run, tealgokit localnet start starts it", n.Project)
	}

	c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	read := func(url string, v any) error {
		text, err := localnet.Get(c, url)
		if err == nil {
			err = json.Unmarshal(text, v)
		}
		return err
	}
	var node struct {
		Round     uint64 `json:"last-round"`
		Consensus string `json:"last-version"`
	}
	var versions struct {
		Genesis string `json:"genesis_id"`
		Build   struct{ Major, Minor, Build_Number int }
	}
	var health struct {
		Round   uint64
		Version string
	}
	var broken []string
	report := func(name string, err error, format string, args ...any) {
		if err != nil {
			broken = append(broken, name)
			format, args = "does not answer: %v", []any{err}
		}
		line(name, format, args...)
	}
	algod := s.URL("algod")
	err = errors.Join(read(algod+"/v2/status", &node), read(algod+"/versions", &versions))
	report("algod", err, "%s, version %d.%d.%d, round %d", algod, versions.Build.Major, versions.Build.Minor, versions.Build.Build_Number, node.Round)
	if err == nil {
		line("genesis", "%s", versions.Genesis)
		line("consensus", "%s", node.Consensus)
	}
	_, err = localnet.Get(c, s.URL("KMD")+"/versions")
	report("KMD", err, "%s", s.URL("KMD"))
	err = read(s.URL("indexer")+"/health", &health)
	report("indexer", err, "%s, version %s, round %d", s.URL("indexer"), health.Version, health.Round)
	line("token", "%s", localnet.Token)
	if len(broken) > 0 {
		return fmt.Errorf("%s of %s failed, see tealgokit localnet logs", strings.Join(broken, " and "), n.Project)
	}
	return nil
}
