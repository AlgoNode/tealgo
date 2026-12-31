package command

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/spf13/cobra"
	"github.com/xo/terminfo"
)

func (a *app) backupCommand() *cobra.Command {
	return &cobra.Command{
		Use: "backup [flags] ALIAS", Short: "Show the 25 words of a stored key once, to write them down",
		Long: "Shows the mnemonic of an alias on the terminal, after a question, until you press a key. It works\n" +
			"only for a person at a terminal: no option answers the question, and it refuses a pipe, a file and CI.",
		Args: exactly("ALIAS"),
		RunE: func(_ *cobra.Command, args []string) error { return a.backup(args[0]) },
	}
}

func (a *app) backup(name string) error {
	if os.Getenv("CI") != "" {
		return errors.New("the words of a key are not shown with the variable CI")
	}
	if !terminal() {
		return errors.New("the words of a key are shown only on a terminal. Neither the input nor the output can be a file or a pipe")
	}
	one, err := a.alias(name)
	if err != nil {
		return err
	}
	if !one.Signs {
		return fmt.Errorf("the alias %s has only an address, %s, and no private key. So there are no words to show. If the account was rekeyed, make a backup of the alias that has its new key", one.Name, one.Address)
	}
	second := secondScreen()
	// All of this goes to the output, since that is known to be a terminal.
	fmt.Fprintf(a.out, "%s: %s\n%s\n", one.Name, one.Address, alarm("Whoever sees the 25 words owns the account. Look around you, and share no screen."))
	fmt.Fprintln(a.out, "They are the key of this address. If the account was rekeyed, they do not sign for it: make a backup of the alias that has its new key.")
	if !second {
		fmt.Fprintln(a.out, alarm("This terminal has no second screen, as far as it says. The words are erased after a key, but look whether they are gone, and clear the terminal if not."))
	}
	if yes, err := ask(os.Stdout, fmt.Sprintf("Show the words of %s now?\n%s", one.Name, one.Address)); err != nil {
		return err
	} else if !yes {
		return errors.New("nothing was shown")
	}
	ring, err := a.ring()
	if err != nil {
		return err
	}
	key, err := ring.Key(name)
	if err != nil {
		return err
	}
	words, err := key.Mnemonic()
	if err != nil {
		return err
	}
	options := []tea.ProgramOption{tea.WithFilter(eraseFirst)}
	if second {
		options = append(options, tea.WithAltScreen())
	}
	end, err := shown(page{title: one.Address.String(), words: strings.Fields(words), start: time.Now()}, options...)
	if err != nil {
		return err
	}
	if p, ok := end.(page); !ok || !p.seen {
		return errors.New("the window is too small for the words, so nothing was shown. Make it larger and try again")
	}
	a.note("The words are off the screen. This brings the account back: tealgokit task wallet add %s -m -a %s", one.Name, one.Address)
	return nil
}

// secondScreen reports whether the terminal says that it has a screen of its own
// for programs, which leaves nothing in the scrollback. GNU screen says so, but
// has it only with a setting.
func secondScreen() bool {
	if runtime.GOOS == "windows" {
		return true
	}
	info, err := terminfo.LoadFromEnv()
	return err == nil && len(info.Strings[terminfo.EnterCaMode]) > 0 && os.Getenv("STY") == ""
}

// page shows the words until a key is pressed.
type page struct {
	title         string
	words         []string
	start         time.Time
	width, height int
	seen, closed  bool
}

type closePage struct{}

// eraseFirst turns a signal to end into one that erases the words before.
func eraseFirst(m tea.Model, msg tea.Msg) tea.Msg {
	switch msg.(type) {
	case tea.QuitMsg, tea.InterruptMsg, tea.SuspendMsg:
		if p, ok := m.(page); ok && !p.closed {
			return closePage{}
		}
	}
	return msg
}

func (p page) Init() tea.Cmd { return nil }

func (p page) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		p.width, p.height = msg.Width, msg.Height
		p.seen = p.seen || p.table() != ""
	case tea.KeyMsg:
		// What was typed right after the answer is no wish to end this.
		if msg.Type == tea.KeyCtrlC || time.Since(p.start) > 500*time.Millisecond {
			p.closed = true
		}
	case closePage:
		p.closed = true
	}
	if p.closed {
		return p, tea.Quit
	}
	return p, nil
}

func (p page) View() string {
	switch {
	case p.closed, p.width == 0: // the size comes first
		return ""
	case p.table() == "":
		return "Make the window larger\nto see all 25 words."
	}
	return p.table()
}

// table has all words in the lines and columns that fit, or nothing: a word that
// is cut off would go unnoticed.
func (p page) table() string {
	const last = "Write them down in this order. Press a key to remove them."
	if p.width <= max(len(p.title), len(last)) {
		return ""
	}
	columns := min(5, p.width/14)
	var out strings.Builder
	out.WriteString(p.title + "\n\n")
	for i, word := range p.words {
		fmt.Fprintf(&out, "%2d %-10s", i+1, word)
		if (i+1)%columns == 0 || i+1 == len(p.words) {
			out.WriteString("\n")
		}
	}
	out.WriteString("\n" + last)
	if strings.Count(out.String(), "\n")+1 > p.height {
		return ""
	}
	return out.String()
}
