package command

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/huh"
	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"

	"github.com/AlgoNode/tealgo/kit/internal/localnet"
)

// blank is the template of GitHub for an empty Codespace. It has the default
// image, with Docker and an SSH server, whose storage GitHub does not count.
const blank = "github/codespaces-blank"

// pricing says what a Codespace costs.
const pricing = "https://docs.github.com/en/billing/concepts/product-billing/github-codespaces"

// hosted is what the command line says about a network in a Codespace.
type hosted struct {
	machine, name, repository string
	algod, kmd, indexer       int
	minutes                   int
	force, keep               bool
}

func (a *app) localnetCodespace() *cobra.Command {
	var w hosted
	c := &cobra.Command{
		Use: "codespace", Short: "Run the network in a GitHub Codespace, without containers here", Args: noArgs,
		Long: "Makes a Codespace in your GitHub account, starts the network of localnet start in it and leads\n" +
			"its ports to this machine until you press Ctrl-C or the time is over. Then the Codespace is\n" +
			"deleted, or stopped if it existed before or with --keep. It needs the GitHub CLI gh with the\n" +
			"right to use Codespaces.\n\n" +
			"A Codespace can cost money, see " + pricing,
		RunE: func(*cobra.Command, []string) error {
			if err := w.check(); err != nil {
				return err
			}
			return a.codespace(w)
		},
	}
	f := c.Flags()
	f.SortFlags = false
	f.StringVarP(&w.machine, "machine", "m", localnet.Machines[0], "type of the machine: "+strings.Join(localnet.Machines, ", "))
	f.IntVarP(&w.algod, "algod-port", "a", 4001, "port here for algod")
	f.IntVarP(&w.indexer, "indexer-port", "i", 8980, "port here for the indexer")
	f.IntVarP(&w.kmd, "kmd-port", "k", 4002, "port here for KMD")
	f.StringVarP(&w.name, "codespace-name", "n", "", "name of the Codespace, a new one or one to use again (default "+localnet.CodespacePrefix+"TIME)")
	f.StringVarP(&w.repository, "repo-url", "r", blank, "repository for a new Codespace, its image needs Docker and an SSH server")
	f.IntVarP(&w.minutes, "timeout", "t", 240, "minutes until the end")
	f.BoolVar(&w.keep, "keep", false, "stop a new Codespace at the end and do not delete it, to go on with its network later")
	f.BoolVarP(&w.force, "force", "f", false, "delete the earlier Codespaces named "+localnet.CodespacePrefix+"* without a question")
	return c
}

func (w hosted) ports() []int { return []int{w.algod, w.kmd, w.indexer} }

func (w hosted) check() error {
	if !slices.Contains(localnet.Machines, w.machine) {
		return wrong("Invalid value for '--machine': '%s' is not one of '%s'.", w.machine, strings.Join(localnet.Machines, "', '"))
	}
	ports := w.ports()
	for i, p := range ports {
		if p < 1 || p > 65535 {
			return wrong("Invalid value: there is no port %d.", p)
		}
		if slices.Contains(ports[:i], p) {
			return wrong("Invalid value: port %d is there twice.", p)
		}
	}
	if w.minutes < 1 {
		return wrong("Invalid value for '--timeout': %d is not a number of minutes above zero.", w.minutes)
	}
	return nil
}

func (a *app) codespace(w hosted) (err error) {
	if err := localnet.CheckHub(); err != nil {
		return err
	}
	for _, p := range w.ports() {
		if !localnet.Free(p) {
			return fmt.Errorf("port %d is taken by another program. Free it, or name other ports with --algod-port, --kmd-port and --indexer-port", p)
		}
	}
	// The first signal ends the work and leaves time to delete or stop the Codespace.
	c, release := ending()
	defer release()
	h := &localnet.Hub{Err: a.err, Debug: a.debug, Every: 2 * time.Second, Patience: 10 * time.Minute, Closing: 3 * time.Minute}

	old, err := a.earlier(c, h, &w)
	if err != nil {
		return err
	}
	name, id := cmp.Or(w.name, fmt.Sprint(localnet.CodespacePrefix, time.Now().Unix())), ""
	running := false
	defer func() {
		interrupted := c.Err() != nil
		release() // so a second Ctrl-C ends the program at once
		if interrupted && !running {
			err = errors.New("interrupted before the network was ready")
		}
		if id == "" && !interrupted {
			return // there is none
		}
		if id == "" {
			left, failed := a.leftover(h, name)
			if left == "" {
				err = errors.Join(err, failed)
				return
			}
			id = left
		}
		if old == nil && !w.keep {
			err = errors.Join(err, a.deleteCodespace(h, id, name))
		} else {
			err = errors.Join(err, a.stopCodespace(h, id, name))
		}
	}()

	if old != nil {
		id, name = old.Name, cmp.Or(old.DisplayName, old.Name)
		a.note("The Codespace %s is used again, as it was made.", name)
	} else {
		a.note("GitHub makes the Codespace %s in your account. That takes some minutes. What it can cost: %s", name, pricing)
		idle := time.Duration(min(w.minutes+5, 240)) * time.Minute // 240 is the most that GitHub takes
		if id, err = h.Create(c, name, w.repository, w.machine, idle); err != nil {
			return err
		}
	}
	a.note("Starting the network in it.")
	if err := h.Up(c, id); err != nil {
		return err
	}

	c, cancel := context.WithTimeout(c, time.Duration(w.minutes)*time.Minute)
	defer cancel()
	end, _ := c.Deadline()
	return h.Forward(c, id, w.ports(), func() {
		running = true
		fmt.Fprintf(a.out, "%s runs with %s.\n", name, describeRules(localnet.Defaults))
		for i, service := range []string{"algod", "KMD", "indexer"} {
			fmt.Fprintf(a.out, "%-8s http://localhost:%d\n", service, w.ports()[i])
		}
		fmt.Fprintf(a.out, "%-8s %s\n", "token", localnet.Token)
		what := "deletes"
		if old != nil || w.keep {
			what = "stops"
		}
		fmt.Fprintf(a.out, "Keep this terminal open. Ctrl-C %s the Codespace, else that happens at %s.\n", what, end.Format("2006-01-02 15:04"))
	})
}

// earlier returns the Codespace to use again, or nil for a new one. With --force
// it first deletes those that tealgokit made.
func (a *app) earlier(c context.Context, h *localnet.Hub, w *hosted) (*localnet.Codespace, error) {
	all, err := h.List(c)
	if err != nil {
		return nil, err
	}
	var ours []localnet.Codespace
	for _, s := range all {
		if strings.HasPrefix(s.DisplayName, localnet.CodespacePrefix) {
			ours = append(ours, s)
		}
	}
	named := func() *localnet.Codespace {
		at := slices.IndexFunc(all, func(s localnet.Codespace) bool { return w.name != "" && (s.DisplayName == w.name || s.Name == w.name) })
		if at < 0 {
			return nil
		}
		return &all[at]
	}
	clear := func() error {
		for _, s := range ours {
			if err := h.Delete(c, s.Name); err != nil {
				return err
			}
			a.note("Deleted the Codespace %s.", s.DisplayName)
		}
		all = slices.DeleteFunc(all, func(s localnet.Codespace) bool { return slices.Contains(ours, s) })
		return nil
	}
	if w.force {
		if err := clear(); err != nil {
			return nil, err
		}
		return named(), nil
	}
	if s := named(); s != nil || w.name != "" || len(ours) == 0 {
		return s, nil
	}

	if !isatty.IsTerminal(os.Stdin.Fd()) || !isatty.IsTerminal(os.Stdout.Fd()) {
		var text strings.Builder
		for _, s := range ours {
			fmt.Fprintf(&text, "there is the Codespace %s already, its state is %s\n", s.DisplayName, s.State)
		}
		return nil, fmt.Errorf("%sUse one again or give a new one a name: --codespace-name NAME. Delete all of them and make a new one: --force", &text)
	}
	const another, anew = -1, -2
	choice := 0
	var options []huh.Option[int]
	for i, s := range ours {
		options = append(options, huh.NewOption(fmt.Sprintf("Use %s again (%s)", s.DisplayName, s.State), i))
	}
	options = append(options, huh.NewOption("Keep what is there and make another one", another), huh.NewOption("Delete what is there and make a new one", anew))
	if err := question(huh.NewSelect[int]().Title("There is a Codespace of tealgokit already.").Options(options...).Value(&choice)); err != nil {
		return nil, err
	}
	switch choice {
	case another:
		return nil, nil
	case anew:
		return nil, clear()
	}
	return &ours[choice], nil
}

// leftover looks for the Codespace of a creation that was cut off.
func (a *app) leftover(h *localnet.Hub, name string) (string, error) {
	c, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	s, err := h.Left(c, name)
	if s != nil {
		return s.Name, nil
	}
	if err != nil {
		err = fmt.Errorf("it is not known if there is a Codespace %s now, which can cost money. Look with gh codespace list: %w", name, err)
	} else {
		a.note("There is no Codespace %s. If it appears later, gh codespace list shows it.", name)
	}
	return "", err
}

// deleteCodespace deletes one that this call made.
func (a *app) deleteCodespace(h *localnet.Hub, id, name string) error {
	remove := "gh codespace delete --codespace " + id
	a.note("Deleting the Codespace %s. If this is cut off: %s", name, remove)
	if err := h.Delete(context.Background(), id); err != nil {
		return fmt.Errorf("the Codespace %s is not deleted and can cost money: %w\nDelete it: %s", name, err, remove)
	}
	a.note("It is deleted.")
	return nil
}

// stopCodespace stops one that stays and says how to go on.
func (a *app) stopCodespace(h *localnet.Hub, id, name string) error {
	stop, remove := "gh codespace stop --codespace "+id, "gh codespace delete --codespace "+id
	a.note("Stopping the Codespace %s. If this is cut off: %s", name, stop)
	if err := h.Stop(context.Background(), id); err != nil {
		return fmt.Errorf("the Codespace %s may still run and cost money: %w\nStop it: %s\nDelete it: %s", name, err, stop, remove)
	}
	a.note("It is stopped and keeps its network. Its storage counts until it is deleted.\nUse it again: tealgokit localnet codespace --codespace-name %s\nDelete it: %s", name, remove)
	return nil
}
