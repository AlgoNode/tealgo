package localnet

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kballard/go-shellquote"
)

// CodespacePrefix begins the names of the Codespaces that tealgokit makes. That
// of AlgoKit is another one, so neither deletes those of the other.
const CodespacePrefix = "tealgokit-localnet_"

// Machines are the types that AlgoKit offers, the smallest first.
var Machines = []string{"basicLinux32gb", "standardLinux32gb", "premiumLinux", "largePremiumLinux"}

// forwarded are the services whose ports a Codespace shares, in the order of
// Ports.
var forwarded = Ports[:3]

// Hub runs networks in GitHub Codespaces through the GitHub CLI.
type Hub struct {
	Err      io.Writer
	Debug    func(format string, args ...any)
	Every    time.Duration // between two looks at a state, or two attempts
	Patience time.Duration // until a new Codespace has to be ready
	Closing  time.Duration // until one has to be stopped or deleted
}

// Codespace is one as the GitHub CLI lists it.
type Codespace struct {
	Name, DisplayName, State, Repository string
}

// Stopped tells that it costs no compute time any more.
func (s Codespace) Stopped() bool { return s.State == "Shutdown" || s.State == "ShuttingDown" }

// command prepares a call of gh that ends with the context, first by a signal.
func (h *Hub) command(c context.Context, args ...string) *exec.Cmd {
	h.Debug("gh %s", strings.Join(args, " "))
	cmd := exec.CommandContext(c, "gh", args...)
	cmd.Env = append(os.Environ(), "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1")
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 5 * time.Second
	cmd.Stdout, cmd.Stderr = h.Err, h.Err
	return cmd
}

// ask returns what gh answers.
func (h *Hub) ask(c context.Context, args ...string) (string, error) {
	cmd := h.command(c, args...)
	var out, diag bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &diag
	err := cmd.Run()
	if err == nil {
		return strings.TrimSpace(out.String()), nil
	}
	said := cmp.Or(strings.TrimSpace(diag.String()), err.Error())
	var failed *exec.ExitError
	switch {
	case errors.As(err, &failed) && failed.ExitCode() == 4: // see gh help exit-codes
		return "", errors.New("gh is not logged in to GitHub. Log in with the right to use Codespaces: gh auth login --scopes codespace")
	case strings.Contains(said, "HTTP 403") || strings.Contains(said, `"codespace" scope`):
		return "", fmt.Errorf("gh %s: %s\nIf the login lacks the right to use Codespaces: gh auth refresh --scopes codespace", shellquote.Join(args[:2]...), said)
	}
	return "", fmt.Errorf("gh %s: %s", shellquote.Join(args[:2]...), said)
}

// CheckHub tells if the GitHub CLI is missing.
func CheckHub() error {
	if _, err := exec.LookPath("gh"); err != nil {
		return errors.New("the GitHub CLI gh is not installed, see https://cli.github.com")
	}
	return nil
}

// List returns the Codespaces of the user.
func (h *Hub) List(c context.Context) (all []Codespace, err error) {
	text, err := h.ask(c, "codespace", "list", "--limit", "1000", "--json", "name,displayName,state,repository")
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(text), &all); err != nil {
		return nil, fmt.Errorf("gh codespace list: cannot read the answer: %w", err)
	}
	return all, nil
}

// find returns the Codespace with one of its two names, or nil.
func (h *Hub) find(c context.Context, name string) (*Codespace, error) {
	all, err := h.List(c)
	if at := slices.IndexFunc(all, func(s Codespace) bool { return s.Name == name || s.DisplayName == name }); at >= 0 {
		return &all[at], nil
	}
	return nil, err
}

// Create makes a Codespace and waits until it is ready. With an error it returns
// the name of the one that exists all the same. After an interruption there can
// be one without that, see Left.
func (h *Hub) Create(c context.Context, name, repository, machine string, idle time.Duration) (string, error) {
	started := time.Now()
	text, err := h.ask(c, "codespace", "create", "--repo", repository, "--display-name", name, "--machine", machine,
		"--idle-timeout", strconv.Itoa(int(idle.Minutes()))+"m", "--default-permissions")
	id := text[strings.LastIndex(text, "\n")+1:]
	if err != nil {
		// gh waits for two minutes at most, while GitHub goes on.
		s, failed := h.Left(c, name)
		if failed != nil && c.Err() == nil {
			return "", fmt.Errorf("%w\nIt is not known if there is a Codespace %s now, which can cost money. Look with gh codespace list", err, name)
		}
		if s == nil {
			return "", err
		}
		id = s.Name
	}
	for last := ""; ; {
		s, err := h.find(c, id)
		if err != nil {
			return id, err
		}
		state := "not listed"
		if s != nil {
			state = s.State
		}
		switch {
		case state == "Available" || state == "Shutdown": // the next command starts it
			return id, nil
		case state == "Failed" || state == "Deleted":
			return id, fmt.Errorf("GitHub could not make the Codespace %s, its state is %s", id, state)
		case time.Since(started) > h.Patience:
			return id, fmt.Errorf("the Codespace %s is not ready after %s, its state is %s", id, h.Patience, state)
		case state != last:
			fmt.Fprintf(h.Err, "The Codespace is not ready yet: %s\n", state)
			last = state
		}
		if err := pause(c, h.Every); err != nil {
			return id, err
		}
	}
}

func pause(c context.Context, d time.Duration) error {
	select {
	case <-c.Done():
		return c.Err()
	case <-time.After(d):
		return nil
	}
}

// connected is the first line of the script, so what went wrong before it is the
// connection.
const connected = "tealgokit: connected"

// script starts the network inside a Codespace. Its files are those of a network
// here, so the images are the same. A network that exists there goes on.
func script() (string, error) {
	env, err := Defaults.env()
	if err != nil {
		return "", err
	}
	return `echo '` + connected + `'
set -e
mkdir -p ~/.tealgokit
cd ~/.tealgokit
cat >.env <<'END_OF_FILE'
` + env + `
END_OF_FILE
cat >docker-compose.yml <<'END_OF_FILE'
` + string(definition) + `
END_OF_FILE
command -v docker >/dev/null || { echo "there is no Docker in this Codespace" >&2; exit 1; }
for i in $(seq 60); do
	docker info >/dev/null 2>&1 && break
	[ "$i" != 60 ] || { echo "Docker does not start in this Codespace" >&2; exit 1; }
	sleep 2
done
version=$(docker compose version --short)
printf '%s\n' "` + strings.TrimPrefix(oldest, "v") + `" "${version#v}" | sort -VC || { echo "the network needs docker compose ` + oldest + ` or later, this Codespace has $version" >&2; exit 1; }
unset COMPOSE_FILE COMPOSE_PROJECT_NAME
docker compose --project-name ` + project + `_codespace up --detach --wait --quiet-pull </dev/null
`, nil
}

// Up starts the network in a Codespace, and the Codespace if it is stopped.
func (h *Hub) Up(c context.Context, name string) error {
	text, err := script()
	if err != nil {
		return err
	}
	for try := 1; ; try++ {
		cmd := h.command(c, "codespace", "ssh", "--codespace", name, "--", "bash", "-s")
		var out bytes.Buffer
		cmd.Stdin, cmd.Stdout = strings.NewReader(text), &out
		err := cmd.Run()
		switch {
		case c.Err() != nil:
			return c.Err()
		case err == nil:
			return nil
		case strings.Contains(out.String(), connected):
			return errors.New("the network did not start in the Codespace " + name)
		case try == attempts:
			return fmt.Errorf("no connection to the Codespace %s: gh codespace ssh: %w. Its image needs an SSH server", name, err)
		}
		if err := pause(c, h.Every); err != nil {
			return err
		}
	}
}

// attempts for one thing. Those for the ports take a minute, so that a short loss
// of the network does no harm.
const (
	attempts = 3
	repairs  = 6
)

// Forward leads the ports of a Codespace to this machine, those of the services
// in the order of Ports, until the context ends. It connects again if the
// connection breaks. ready is called once, when the network answers here.
func (h *Hub) Forward(c context.Context, name string, local []int, ready func()) error {
	args := []string{"codespace", "ports", "forward", "--codespace", name}
	for i, p := range forwarded {
		args = append(args, fmt.Sprintf("%d:%d", p.number, local[i]))
	}
	c, cancel := context.WithCancelCause(c)
	defer cancel(nil)
	answers := make(chan error, 1)
	go func() {
		err := wait(c, fmt.Sprintf("http://localhost:%d/v2/status", local[0]))
		if err == nil {
			err = wait(c, fmt.Sprintf("http://localhost:%d/health", local[2]))
		}
		if err == nil {
			ready()
		} else if c.Err() == nil {
			err = fmt.Errorf("the network does not answer through the ports: %w", err)
			cancel(err)
		}
		answers <- err
	}()
	// Nothing is printed after the return.
	defer func() { cancel(nil); <-answers }()
	for broken := 0; ; {
		start := time.Now()
		err := h.command(c, args...).Run()
		if c.Err() != nil {
			if cause := context.Cause(c); !errors.Is(cause, context.Canceled) && !errors.Is(cause, context.DeadlineExceeded) {
				return cause
			}
			return nil
		}
		if time.Since(start) > time.Minute {
			broken = 0
		}
		if broken++; broken == repairs {
			return fmt.Errorf("the connection to the ports of %s broke %d times: %s", name, repairs, describe(err))
		}
		// A new connection would start a Codespace that somebody stopped.
		if s, failed := h.find(c, name); failed == nil && (s == nil || s.Stopped()) {
			return fmt.Errorf("the Codespace %s was stopped or deleted by somebody else", name)
		}
		fmt.Fprintf(h.Err, "The connection to the ports broke: %s. It is made again.\n", describe(err))
		pause(c, h.Every<<(broken-1))
	}
}

func describe(err error) string {
	if err == nil {
		return "gh codespace ports forward ended"
	}
	return "gh codespace ports forward: " + err.Error()
}

// Stop stops a Codespace, so that it costs no compute time. gh stops only one
// that is ready, so this waits for one that is still being made.
func (h *Hub) Stop(c context.Context, name string) error {
	return h.end(c, name, Codespace.Stopped, "stop")
}

// Delete removes a Codespace with all that is in it, and returns when GitHub
// does not list it any more.
func (h *Hub) Delete(c context.Context, name string) error {
	return h.end(c, name, func(Codespace) bool { return false }, "delete", "--force")
}

// end repeats a call until the Codespace is as wanted or gone. The caller gives a
// context that an interruption did not end.
func (h *Hub) end(c context.Context, name string, done func(Codespace) bool, what string, options ...string) error {
	c, cancel := context.WithTimeout(c, h.Closing)
	defer cancel()
	var last error
	for {
		_, err := h.ask(c, append([]string{"codespace", what, "--codespace", name}, options...)...)
		s, failed := h.find(c, name)
		if failed == nil && (s == nil || done(*s)) {
			return nil
		}
		if c.Err() == nil {
			if last = cmp.Or(err, failed); last == nil {
				last = fmt.Errorf("its state is %s", s.State)
			}
		}
		if err := pause(c, h.Every); err != nil {
			return cmp.Or(last, err)
		}
	}
}

// Left finds the Codespace of a creation that failed or was cut off, or nil.
// GitHub can list it a little later.
func (h *Hub) Left(c context.Context, name string) (*Codespace, error) {
	for try := 1; ; try++ {
		s, err := h.find(c, name)
		if s != nil || try == attempts {
			return s, err
		}
		if err := pause(c, h.Every); err != nil {
			return nil, err
		}
	}
}
