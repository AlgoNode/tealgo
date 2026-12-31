package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/AlgoNode/tealgo/kit/internal/faketest"
)

// No test here calls the real gh: the fake one is first on the path, in a home
// without a login.

func init() { faketest.Programs["gh"] = fakeHub }

// space is a Codespace of the fake GitHub, which keeps them in a file.
type space struct {
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
	State       string `json:"state"`
	Repository  string `json:"repository"`
	Wait        int    `json:"wait"` // lists until it is ready
}

// fakeHub is gh. It writes its calls down and does what the files in FAKE say:
//
//	fail-list, fail-create, fail-ssh, fail-ports   the message of an error, once
//	late      the creation gives up while GitHub goes on
//	hang      the creation does not end by itself
//	wait      how often a new Codespace is listed before it is ready
func fakeHub(args []string) int {
	dir := os.Getenv("FAKE")
	file := func(name string) string { return filepath.Join(dir, name) }
	fail := func(format string, args ...any) int {
		fmt.Fprintf(os.Stderr, format+"\n", args...)
		return 1
	}
	calls, err := os.OpenFile(file("gh"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return fail("%v", err)
	}
	fmt.Fprintln(calls, strings.Join(args, " "))
	calls.Close()

	stopped := make(chan os.Signal, 1)
	signal.Notify(stopped, os.Interrupt)
	what := args[1]
	if text, err := os.ReadFile(file("fail-" + what)); err == nil {
		os.Remove(file("fail-" + what))
		fail("%s", bytes.TrimSpace(text))
		if strings.Contains(string(text), "gh auth login") {
			return 4
		}
		return 1
	}
	var all []space
	if text, err := os.ReadFile(file("spaces")); err == nil {
		if err := json.Unmarshal(text, &all); err != nil {
			return fail("%v", err)
		}
	}
	defer func() {
		if what == "ports" { // which changes nothing and runs long
			return
		}
		text, _ := json.Marshal(all)
		os.WriteFile(file("spaces.new"), text, 0o644)
		os.Rename(file("spaces.new"), file("spaces"))
	}()
	has := func(name string) bool { _, err := os.Stat(file(name)); return err == nil }
	value := func(name string) string { return args[slices.Index(args, name)+1] }
	at := -1
	if slices.Contains(args, "--codespace") {
		if at = slices.IndexFunc(all, func(s space) bool { return s.Name == value("--codespace") }); at < 0 {
			return fail("HTTP 404: Not Found")
		}
	}
	switch what {
	case "list":
		json.NewEncoder(os.Stdout).Encode(all)
		for i := range all {
			if all[i].Wait--; all[i].State == "Provisioning" && all[i].Wait < 0 {
				all[i].State = "Available"
			}
		}
	case "create":
		s := space{Name: value("--display-name") + "-x7", DisplayName: value("--display-name"), State: "Available", Repository: value("--repo")}
		if text, err := os.ReadFile(file("wait")); err == nil {
			s.State = "Provisioning"
			fmt.Sscan(string(text), &s.Wait)
		}
		all = append(all, s)
		switch {
		case has("late"):
			return fail("error creating codespace: context deadline exceeded")
		case has("hang"):
			<-stopped
			return 130
		}
		fmt.Println(s.Name)
	case "ssh":
		all[at].State = "Available"
		script := exec.Command("bash", "-s")
		script.Stdin, script.Stdout, script.Stderr = os.Stdin, os.Stdout, os.Stderr
		script.Env = append(os.Environ(), "HOME="+file("remote"))
		if err := script.Run(); err != nil {
			return 1
		}
	case "ports":
		for _, pair := range args[5:] {
			_, port, _ := strings.Cut(pair, ":")
			l, err := net.Listen("tcp", ":"+port)
			if err != nil {
				return fail("%v", err)
			}
			go http.Serve(l, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		}
		for {
			select {
			case <-stopped:
				return 130
			case <-time.After(20 * time.Millisecond):
				if has("cut") {
					os.Remove(file("cut"))
					return fail("tunnel closed")
				}
			}
		}
	case "stop":
		if all[at].State != "Available" {
			return fail("codespace %q is not running", all[at].Name)
		}
		all[at].State = "Shutdown"
	case "delete":
		all = slices.Delete(all, at, at+1)
	default:
		return fail("the fake gh has no %s", what)
	}
	return 0
}

type hub struct {
	fake
	ports []string // the options for free ports
	at    []int
}

func newHub(t *testing.T, spaces ...space) hub {
	f := newFake(t)
	f.put("../bin/gh")
	h := hub{fake: f}
	for _, option := range []string{"-a", "-k", "-i"} {
		l, err := net.Listen("tcp", ":0")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		port := l.Addr().(*net.TCPAddr).Port
		h.at = append(h.at, port)
		h.ports = append(h.ports, option, fmt.Sprint(port))
	}
	text, _ := json.Marshal(spaces)
	h.write(map[string]string{"fake/spaces": string(text), "fake/works": "", "fake/remote/x": ""})
	return h
}

// gh returns the calls since the last time.
func (h hub) gh() []string {
	text, _ := os.ReadFile(filepath.Join(h.dir, "fake/gh"))
	os.Remove(filepath.Join(h.dir, "fake/gh"))
	return strings.Split(strings.TrimSpace(string(text)), "\n")
}

func (h hub) spaces() (all []space) {
	h.Helper()
	if err := json.Unmarshal([]byte(h.read(filepath.Join(h.dir, "fake/spaces"))), &all); err != nil {
		h.Fatal(err)
	}
	return all
}

// until runs tealgokit localnet codespace, waits for a text in its output or its
// messages and then presses Ctrl-C, which each program of the terminal gets.
func (h hub) until(text string, args ...string) (code int, out, diag string) {
	h.Helper()
	c := exec.Command(os.Args[0], append(append([]string{"localnet", "codespace"}, h.ports...), args...)...)
	var stdout, stderr lines
	c.Dir, c.Env, c.Stdout, c.Stderr = h.dir, h.env, &stdout, &stderr
	together(h.T, c)
	if err := c.Start(); err != nil {
		h.Fatal(err)
	}
	done := make(chan bool)
	go func() { c.Wait(); close(done) }()
	pressed := false
	for deadline := time.After(40 * time.Second); ; {
		select {
		case <-done:
			if text != "" && !pressed {
				h.Errorf("it ended without %q", text)
			}
			return c.ProcessState.ExitCode(), stdout.String(), stderr.String()
		case <-deadline:
			signalAll(c, syscall.SIGKILL)
			<-done
			h.Fatalf("no end\n%s%s", stdout.String(), stderr.String())
		case <-time.After(20 * time.Millisecond):
			calls, _ := os.ReadFile(filepath.Join(h.dir, "fake/gh"))
			if text != "" && !pressed && strings.Contains(stdout.String()+stderr.String()+string(calls), text) {
				pressed = true
				time.Sleep(50 * time.Millisecond)
				signalAll(c, syscall.SIGINT)
			}
		}
	}
}

func TestCodespace(t *testing.T) {
	h := newHub(t, space{Name: "mine-1", DisplayName: "mine", State: "Available"}, space{Name: "theirs-1", DisplayName: "algokit-localnet_1", State: "Available"})
	h.write(map[string]string{"fake/wait": "1"})
	code, out, diag := h.until("Keep this terminal open", "-t", "30", "-m", "standardLinux32gb", "--keep")
	if code != 0 {
		t.Fatalf("exit code %d\n%s%s", code, out, diag)
	}
	for _, part := range []string{" runs with AVM 14 and a block for each group.\n", fmt.Sprintf("algod    http://localhost:%d\nKMD      http://localhost:%d\nindexer  http://localhost:%d\ntoken    aaaa", h.at[0], h.at[1], h.at[2])} {
		if !strings.Contains(out, part) {
			t.Errorf("no %q in\n%s", part, out)
		}
	}
	all := h.spaces()
	if len(all) != 3 || all[2].State != "Shutdown" || all[0].State != "Available" || all[1].State != "Available" || !regexp.MustCompile(`^tealgokit-localnet_\d+$`).MatchString(all[2].DisplayName) {
		t.Fatalf("%+v", all)
	}
	id, name := all[2].Name, all[2].DisplayName
	list := "codespace list --limit 1000 --json name,displayName,state,repository"
	want := []string{list,
		"codespace create --repo github/codespaces-blank --display-name " + name + " --machine standardLinux32gb --idle-timeout 35m --default-permissions",
		list, list, list, "codespace ssh --codespace " + id + " -- bash -s",
		fmt.Sprintf("codespace ports forward --codespace %s 4001:%d 4002:%d 8980:%d", id, h.at[0], h.at[1], h.at[2]),
		"codespace stop --codespace " + id, list}
	if got := h.gh(); !slices.Equal(got, want) {
		t.Errorf("calls\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, part := range []string{"in your account", "https://docs.github.com/", "is not ready yet: Provisioning", "gh codespace stop --codespace " + id,
		"tealgokit localnet codespace --codespace-name " + name + "\n", "gh codespace delete --codespace " + id + "\n"} {
		if !strings.Contains(diag, part) {
			t.Errorf("no %q in\n%s", part, diag)
		}
	}

	// The network there has the images and the settings of the one here.
	remote := filepath.Join(h.dir, "fake/remote/.tealgokit")
	definition := h.read(filepath.Join(root, "kit/internal/localnet/docker-compose.yml"))
	if got := h.read(filepath.Join(remote, "docker-compose.yml")); strings.TrimSpace(got) != strings.TrimSpace(definition) {
		t.Error("another definition:", got)
	}
	if env := h.read(filepath.Join(remote, ".env")); !strings.Contains(env, "TEALGOKIT_CONSENSUS=\"future\"\n") || !strings.Contains(env, "TEALGOKIT_ALGOD_PORT=4001\n") {
		t.Error(env)
	}
	if calls := h.read(filepath.Join(h.dir, "fake/calls")); !strings.HasSuffix(calls, "compose version --short\ncompose --project-name tealgokit_localnet_codespace up --detach --wait --quiet-pull\n") {
		t.Error(calls)
	}

	// The same one again, by its name.
	if code, out, diag := h.until("Keep this terminal open", "-n", name); code != 0 || !strings.Contains(diag, "is used again") || !strings.Contains(out, name+" runs with") {
		t.Errorf("%d\n%s%s", code, out, diag)
	}
	if got := strings.Join(h.gh(), "\n"); strings.Contains(got, "create") || strings.Contains(got, "delete") || !strings.HasSuffix(got, "stop --codespace "+id+"\n"+list) {
		t.Error(got)
	}

	// Without a name it needs an answer, and changes nothing.
	args := append([]string{"localnet", "codespace"}, h.ports...)
	h.want(1, nil, []string{"there is the Codespace " + name + " already, its state is Shutdown\n", "--codespace-name NAME", "--force"}, args...)
	if got := h.gh(); !slices.Equal(got, []string{list}) {
		t.Error(got)
	}
	// --force deletes those of tealgokit before, and the end what this call made.
	if code, _, diag := h.until("Keep this terminal open", "--force", "-n", "other", "-r", "o/r", "-t", "600"); code != 0 || !strings.Contains(diag, "Deleted the Codespace "+name+".") {
		t.Errorf("%d\n%s", code, diag)
	}
	if got := strings.Join(h.gh(), "\n"); strings.Count(got, "delete") != 2 || !strings.Contains(got, "codespace delete --codespace "+id+" --force\n"+list+"\ncodespace create --repo o/r --display-name other --machine basicLinux32gb --idle-timeout 240m") {
		t.Error(got)
	}
	if all := h.spaces(); len(all) != 2 || all[0].DisplayName != "mine" || all[1].DisplayName != "algokit-localnet_1" {
		t.Errorf("%+v", all)
	}
}

// TestCodespaceTrouble has all that can go wrong. After each case the Codespace
// is gone, or stopped with --keep.
func TestCodespaceTrouble(t *testing.T) {
	for _, c := range []struct {
		name  string
		files map[string]string
		press string // Ctrl-C after this text
		code  int
		diag  []string
		keep  bool
	}{
		{"no login", map[string]string{"fail-list": "To get started with GitHub CLI, please run:  gh auth login"}, "", 1,
			[]string{"gh is not logged in to GitHub", "gh auth login --scopes codespace"}, false},
		{"no scope", map[string]string{"fail-list": "error getting codespaces: HTTP 403: Must have admin rights to Repository.\nThis API operation needs the \"codespace\" scope. To request it, run:  gh auth refresh -h github.com -s codespace"}, "", 1,
			[]string{"HTTP 403", "gh auth refresh --scopes codespace"}, false},
		{"no machine", map[string]string{"fail-create": "there are no available machine types for this repository"}, "", 1,
			[]string{"Error: gh codespace create: there are no available machine types for this repository\n"}, false},
		{"slow creation", map[string]string{"late": "", "wait": "3"}, "Keep this terminal open", 0, []string{"is not ready yet: Provisioning"}, false},
		{"cut creation", map[string]string{"hang": "", "wait": "2"}, "codespace create", 1, []string{"Deleting the Codespace", "interrupted before the network was ready"}, false},
		{"cut wait", map[string]string{"wait": "3"}, "not ready yet", 1, []string{"interrupted before the network was ready"}, false},
		{"no connection once", map[string]string{"fail-ssh": "error connecting to codespace"}, "Keep this terminal open", 0, []string{"error connecting to codespace"}, false},
		{"no start", map[string]string{"works": "-"}, "", 1, []string{"the network did not start in the Codespace"}, false},
		{"old compose", map[string]string{"version": "2.20.0"}, "", 1, []string{"needs docker compose v2.23.1 or later, this Codespace has 2.20.0"}, false},
		{"broken ports", map[string]string{"fail-ports": "error connecting to tunnel"}, "Keep this terminal open", 0, []string{"error connecting to tunnel", "The connection to the ports broke"}, false},
		{"no stop", map[string]string{"fail-stop": "HTTP 502"}, "Keep this terminal open", 0, []string{"Stopping the Codespace", "gh codespace stop --codespace "}, true},
		{"no deletion once", map[string]string{"fail-delete": "HTTP 502"}, "Keep this terminal open", 0, []string{"gh codespace delete --codespace "}, false},
		{"kept, cut creation", map[string]string{"hang": "", "wait": "2"}, "codespace create", 1, []string{"Stopping the Codespace", "interrupted before the network was ready"}, true},
		{"kept, slow creation", map[string]string{"late": "", "wait": "3"}, "Keep this terminal open", 0, nil, true},
		{"kept, old compose", map[string]string{"version": "2.20.0"}, "", 1, []string{"needs docker compose"}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := newHub(t)
			for name, text := range c.files {
				if text == "-" {
					os.Remove(filepath.Join(h.dir, "fake", name))
				} else {
					h.write(map[string]string{"fake/" + name: text})
				}
			}
			var args []string
			left, last := "", "It is deleted."
			if c.keep {
				args, left, last = []string{"--keep"}, "Shutdown", "It is stopped"
			}
			code, out, diag := h.until(c.press, args...)
			calls := strings.Join(h.gh(), "\n")
			if made := strings.Contains(calls, "create") && c.name != "no machine"; made != strings.Contains(diag, last) {
				t.Errorf("no %q", last)
			}
			if code != c.code {
				t.Errorf("exit code %d, want %d", code, c.code)
			}
			for _, part := range c.diag {
				if !strings.Contains(diag, part) {
					t.Errorf("no %q", part)
				}
			}
			state := ""
			for _, s := range h.spaces() {
				state = s.State
			}
			if state != left {
				t.Errorf("the Codespace is %q, want %q", state, left)
			}
			if c.keep && strings.Contains(calls, "delete") {
				t.Errorf("deleted with --keep:\n%s", calls)
			}
			if t.Failed() {
				t.Logf("%s%s", out, diag)
			}
		})
	}
}

// TestCodespaceEnds has a Codespace that somebody else stops, a tunnel that
// breaks later and a port that is taken.
func TestCodespaceEnds(t *testing.T) {
	h := newHub(t)
	go func() {
		for range 1000 {
			time.Sleep(20 * time.Millisecond)
			if calls, _ := os.ReadFile(filepath.Join(h.dir, "fake/gh")); strings.Contains(string(calls), "ports forward") {
				time.Sleep(time.Second)
				text, _ := os.ReadFile(filepath.Join(h.dir, "fake/spaces"))
				os.WriteFile(filepath.Join(h.dir, "fake/spaces"), bytes.Replace(text, []byte("Available"), []byte("Shutdown"), 1), 0o644)
				os.WriteFile(filepath.Join(h.dir, "fake/cut"), nil, 0o644)
				return
			}
		}
	}()
	code, out, diag := h.until("")
	if code != 1 || !strings.Contains(out, " runs with ") || !strings.Contains(diag, "was stopped or deleted by somebody else") {
		t.Errorf("%d\n%s%s", code, out, diag)
	}
	if calls := strings.Join(h.gh(), "\n"); strings.Count(calls, "ports forward") != 1 {
		t.Error("a new connection starts it again:", calls)
	}

	l, err := net.Listen("tcp", fmt.Sprint(":", h.at[2]))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	h.want(1, nil, []string{fmt.Sprintf("port %d is taken by another program", h.at[2])}, append([]string{"localnet", "codespace"}, h.ports...)...)
	if calls := h.gh(); !slices.Equal(calls, []string{""}) {
		t.Error("gh was called:", calls)
	}
}

func TestCodespaceCommandLine(t *testing.T) {
	h := newHub(t)
	for _, args := range [][]string{{"x"}, {"--nope"}, {"-m", "nope"}, {"-a", "x"}, {"-a", "0"}, {"-k", "70000"}, {"-a", "4002"}, {"-t", "x"}, {"-t", "0"}, {"-n"}} {
		h.want(2, nil, []string{"Error: "}, append([]string{"localnet", "codespace"}, args...)...)
	}
	h.want(0, []string{"--codespace-name", "can cost money"}, nil, "localnet", "codespace", "-h")
	if calls := h.gh(); !slices.Equal(calls, []string{""}) {
		t.Error("gh was called:", calls)
	}
	// Without gh, but with the programs of this test.
	h.env = append(h.env, "PATH="+t.TempDir())
	h.want(1, nil, []string{"gh is not installed, see https://cli.github.com"}, append([]string{"localnet", "codespace"}, h.ports...)...)
}

// lines is a buffer that can be read while a program writes.
type lines struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (l *lines) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.Write(p)
}

func (l *lines) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.String()
}
