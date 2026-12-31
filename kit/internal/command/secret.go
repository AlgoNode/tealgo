package command

import (
	"bufio"
	"errors"
	"io"
	"os"
	"strings"

	"github.com/charmbracelet/huh"
	"github.com/mattn/go-isatty"
)

// secret asks for a value without showing it, also if the output goes to a file.
// Without a terminal it reads one line of the input, so that a password manager
// can give it. As in AlgoKit.
func (a *app) secret(title string) (string, error) {
	if a.quiet {
		return "", errors.New(title + ": --ci asks for nothing")
	}
	if isatty.IsTerminal(os.Stdin.Fd()) {
		value := ""
		err := question(huh.NewInput().Title(title).EchoMode(huh.EchoModePassword).Value(&value))
		if err == nil && strings.TrimSpace(value) == "" {
			err = errors.New("there is no value")
		}
		return strings.TrimSpace(value), err
	}
	// The commands that send have a handler for Ctrl-C, which this read does not see.
	ctx, release := ending()
	defer release()
	line, err := "", error(nil)
	read := make(chan struct{})
	go func() { line, err = input.ReadString('\n'); close(read) }()
	select {
	case <-read:
	case <-ctx.Done():
		return "", errStopped
	}
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	if line = strings.TrimSpace(line); line == "" {
		return "", errors.New(title + ": there is no terminal to ask, and no line on the input")
	}
	return line, nil
}

// input keeps what it has read for the next question.
var input = bufio.NewReader(os.Stdin)
