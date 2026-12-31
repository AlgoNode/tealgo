package command

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"

	"github.com/charmbracelet/huh"
	"github.com/mattn/go-isatty"
)

// consents asks a question on the terminal. The answer is there if it was given
// before with an option, which the error names. The output can go elsewhere, and
// so can the input: sign | send reads the transactions from it and asks at the
// terminal.
func (a *app) consents(given bool, option, question string) error {
	if given {
		return nil
	}
	if a.quiet || !isatty.IsTerminal(os.Stderr.Fd()) || !isatty.IsTerminal(os.Stdin.Fd()) && !console() {
		return fmt.Errorf("nothing was done, because nobody could answer. %s says yes to this: %s", option, question)
	}
	yes, err := ask(os.Stderr, question)
	if err == nil && !yes {
		err = errors.New("nothing was done")
	}
	return err
}

// ask has No as the answer to Enter and Ctrl-C. It opens the terminal itself
// if the input is a pipe.
func ask(out *os.File, question string) (yes bool, err error) {
	title, more, _ := strings.Cut(question, "\n")
	form := huh.NewForm(huh.NewGroup(huh.NewConfirm().Title(title).Description(more).Value(&yes))).WithShowHelp(false)
	if err = questions(out, form); errors.Is(err, huh.ErrUserAborted) {
		return false, nil
	}
	return yes && err == nil, err
}

// console reports whether there is a terminal although the input is none.
func console() bool {
	f, err := os.Open(cmp.Or(map[string]string{"windows": "CONIN$"}[runtime.GOOS], "/dev/tty"))
	if err != nil {
		return false
	}
	return f.Close() == nil
}

// missing asks for the value of an option, or says that it is missing.
func missing(option, title string, value *string, check func(string) error) error {
	if *value != "" {
		return nil
	}
	if !terminal() {
		return wrong("Missing option '%s'.", option)
	}
	return question(huh.NewInput().Title(title).Value(value).Validate(func(text string) error {
		if text == "" {
			return errors.New("a value is needed")
		}
		return check(text)
	}))
}
