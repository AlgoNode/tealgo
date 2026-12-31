package command

import (
	"cmp"
	"context"
	"errors"
	"io"
	"os"
	"os/signal"
	"runtime"
	"syscall"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/huh"
	"github.com/mattn/go-isatty"
)

// errStopped is the answer to a question that nobody can answer any more.
var errStopped = errors.New("stopped at a question: the program was told to end, or its terminal is gone")

// question asks for the values of the fields. All questions of tealgokit are
// asked here or in shown.
func question(fields ...huh.Field) error {
	return questions(os.Stderr, huh.NewForm(huh.NewGroup(fields...)).WithShowHelp(false))
}

func questions(out *os.File, form *huh.Form) error {
	ctx, options, release, err := watched(out)
	if err != nil {
		return err
	}
	defer release()
	err = form.WithProgramOptions(options...).RunWithContext(ctx)
	if ctx.Err() != nil || errors.Is(err, huh.ErrTimeout) { // which is also its name for a terminal that fails
		return errStopped
	}
	return err
}

// shown runs a program on the output that has to clean up before it ends. It gets
// a QuitMsg for that.
func shown(model tea.Model, more ...tea.ProgramOption) (tea.Model, error) {
	ctx, options, release, err := watched(os.Stdout)
	if err != nil {
		return model, err
	}
	defer release()
	p := tea.NewProgram(model, append(options, more...)...)
	defer context.AfterFunc(ctx, p.Quit)()
	model, err = p.Run()
	if ctx.Err() != nil || errors.Is(err, tea.ErrProgramKilled) {
		err = errStopped
	}
	return model, err
}

// ending is a context for the signals that end a program.
func ending() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
}

// watched gives a context that ends when the program shall end or the terminal is
// gone. Bubble Tea alone takes SIGTERM for the end of the form, so the answer
// that is offered first would count, ignores SIGHUP if somebody else listens to
// it, and waits forever for a terminal that is gone.
func watched(out *os.File) (context.Context, []tea.ProgramOption, func(), error) {
	in, opened := os.Stdin, false
	if !isatty.IsTerminal(in.Fd()) { // sign | send asks at the terminal, see consents
		var err error
		if in, err = os.OpenFile(cmp.Or(map[string]string{"windows": "CONIN$"}[runtime.GOOS], "/dev/tty"), os.O_RDWR, 0); err != nil {
			return nil, nil, nil, err
		}
		opened = true
	}
	ctx, release := ending()
	ctx, stop := context.WithCancel(ctx)
	return ctx, []tea.ProgramOption{
		tea.WithOutput(out), tea.WithInput(&keyboard{in, stop}), tea.WithoutSignalHandler(), tea.WithFilter(textIsNoKey),
	}, func() {
		if ctx.Err() == nil {
			release() // else the SIGHUP of a terminal that is gone could still come
		}
		stop()
		if opened {
			in.Close()
		}
	}, nil
}

// keyboard is a terminal that tells when it is gone. It has to be a file, since
// Bubble Tea changes the mode of the terminal.
type keyboard struct {
	*os.File
	gone func()
}

func (k *keyboard) Read(data []byte) (int, error) {
	n, err := k.File.Read(data)
	if errors.Is(err, io.EOF) {
		k.gone()
	}
	return n, err
}

// textIsNoKey keeps Bubble Tea from taking a word for a key. Letters that arrive
// together are one message, whose name is the text, and home, end, left, right and
// enter are names of keys as well as words of a mnemonic. The name of a text that
// was pasted is in brackets.
func textIsNoKey(_ tea.Model, msg tea.Msg) tea.Msg {
	if k, ok := msg.(tea.KeyMsg); ok && k.Type == tea.KeyRunes && len(k.Runes) > 1 {
		k.Paste = true
		return k
	}
	return msg
}
