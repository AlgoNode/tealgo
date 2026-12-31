// Package localnet runs a private Algorand network in containers through
// Docker Compose or Podman.
package localnet

import (
	"bytes"
	"cmp"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/algorand/go-algorand-sdk/v2/client/v2/algod"
	"github.com/joho/godotenv"
	"github.com/mattn/go-isatty"
	"golang.org/x/mod/semver"

	"github.com/AlgoNode/tealgo/kit/internal/files"
	"github.com/AlgoNode/tealgo/tealtest/devnode"
)

//go:embed docker-compose.yml
var definition []byte

// Token opens algod and KMD, as in AlgoKit.
var Token = strings.Repeat("a", 64)

// project is the name of the default network for Compose. It must not contain
// algokit_sandbox: AlgoKit takes every project with that in its name for its own.
const project = "tealgokit_localnet"

// label marks the node of each network. Its value is the project.
const label = "tealgokit.localnet"

// oldest is the first version of Compose that takes files from its own file.
const oldest = "v2.23.1"

// Ports are those of AlgoKit.
var Ports = []Port{
	{"algod", "TEALGOKIT_ALGOD_PORT", 4001},
	{"KMD", "TEALGOKIT_KMD_PORT", 4002},
	{"indexer", "TEALGOKIT_INDEXER_PORT", 8980},
	{"tealdbg", "TEALGOKIT_TEALDBG_PORT", 9392},
	{"postgres", "TEALGOKIT_POSTGRES_PORT", 5443},
}

// Port is a port of a network on this machine.
type Port struct {
	Name, variable string
	number         int
}

// Settings are what a network is made with. A change needs a new network.
type Settings struct {
	AVM    int
	Dev    bool
	Offset int // added to each port
}

// Defaults are the settings of a first network.
var Defaults = Settings{AVM: 14, Dev: true}

// Check refuses settings that no network can have.
func (s Settings) Check() error {
	if devnode.Protocol(s.AVM) == "" {
		return fmt.Errorf("%d is not one of 13, 14", s.AVM)
	}
	for _, p := range Ports {
		if n := p.number + s.Offset; n < 1 || n > 65535 {
			return fmt.Errorf("there is no port %d for %s", n, p.Name)
		}
	}
	return nil
}

// URL is the address of a service on this machine.
func (s Settings) URL(service string) string {
	at := slices.IndexFunc(Ports, func(p Port) bool { return p.Name == service })
	return fmt.Sprintf("http://localhost:%d", Ports[at].number+s.Offset)
}

// Names of the settings in the file .env. Compose reads it.
const (
	avmKey    = "TEALGOKIT_AVM"
	devKey    = "TEALGOKIT_DEV_MODE"
	offsetKey = "TEALGOKIT_PORT_OFFSET"
	protoKey  = "TEALGOKIT_CONSENSUS"
)

func (s Settings) env() (string, error) {
	values := map[string]string{
		avmKey: strconv.Itoa(s.AVM), devKey: strconv.FormatBool(s.Dev), offsetKey: strconv.Itoa(s.Offset), protoKey: devnode.Protocol(s.AVM),
	}
	for _, p := range Ports {
		values[p.variable] = strconv.Itoa(p.number + s.Offset)
	}
	return godotenv.Marshal(values)
}

// Engine runs containers.
type Engine struct {
	Program  string // docker or podman
	Out, Err io.Writer
	Debug    func(format string, args ...any)
}

// Command prepares a call of the program with its output on that of the user.
func (e *Engine) Command(args ...string) *exec.Cmd {
	e.Debug("%s %s", e.Program, strings.Join(args, " "))
	c := exec.Command(e.Program, args...)
	c.Stdout, c.Stderr = e.Out, e.Err
	return c
}

// ask returns what the program answers.
func (e *Engine) ask(args ...string) (string, error) {
	c := e.Command(args...)
	var out, diag bytes.Buffer
	c.Stdout, c.Stderr = &out, &diag
	if err := c.Run(); err != nil {
		return "", fmt.Errorf("%s %s: %s", e.Program, args[0], cmp.Or(strings.TrimSpace(diag.String()), err.Error()))
	}
	return strings.TrimSpace(out.String()), nil
}

// Check tells what is missing to run a network.
func (e *Engine) Check() error {
	if _, err := exec.LookPath(e.Program); err != nil {
		return fmt.Errorf("%s is not installed. A local network needs it, or another engine: tealgokit config container-engine", e.Program)
	}
	version, err := e.ask("compose", "version", "--short")
	if err != nil {
		return fmt.Errorf("a local network needs %s compose %s or later: %w", e.Program, oldest, err)
	}
	if v := "v" + strings.TrimPrefix(version, "v"); semver.IsValid(v) && semver.Compare(v, oldest) < 0 {
		return fmt.Errorf("a local network needs %s compose %s or later, this is %s", e.Program, oldest, version)
	}
	if _, err := e.ask("ps", "--quiet", "--last", "1"); err != nil {
		return fmt.Errorf("%s does not answer. Is it running? %w", e.Program, err)
	}
	return nil
}

// Network is one that has containers, running or not.
type Network struct {
	Project string // for Compose
	Dir     string // with its files
	Node    string // the container of algod
	Running bool   // the node
	Rest    bool   // not the node, but another container, as after a start that failed
	*Engine
}

// Name turns the value of --name into the name of a project.
func Name(name string) (string, error) {
	if name == "" {
		return project, nil
	}
	if !regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`).MatchString(name) {
		return "", fmt.Errorf("'%s' can have only small letters, digits, _ and -", name)
	}
	return project + "_" + name, nil
}

// New is a network whose files are below a directory for all settings. The
// default network is in localnet, that of a name in localnet_name.
func (e *Engine) New(name, dir string) *Network {
	name = cmp.Or(name, project)
	return &Network{Project: name, Dir: filepath.Join(dir, strings.TrimPrefix(name, "tealgokit_")), Engine: e}
}

// Networks lists those of tealgokit, never one of AlgoKit. The first is the one
// that commands without a name mean: a running one, or else the default one. Any
// image can set the labels, so a network also needs the names and files of ours.
func (e *Engine) Networks() ([]*Network, error) {
	text, err := e.ask("ps", "--all", "--filter", "label="+label, "--format",
		`{{.Label "`+label+`"}}|{{.Label "com.docker.compose.project.working_dir"}}|{{.Names}}|{{.State}}|{{.Label "com.docker.compose.project"}}`)
	if err != nil || text == "" {
		return nil, err
	}
	var all []*Network
	for line := range strings.Lines(text) {
		f := strings.Split(strings.TrimSpace(line), "|")
		n := &Network{Engine: e}
		err := errors.New("its labels are not those of a network")
		if len(f) == 5 && f[4] == f[0] {
			n.Project, n.Dir, n.Node, n.Running = f[0], f[1], f[2], f[3] == "running"
			err = n.ours()
		}
		if err != nil {
			fmt.Fprintf(e.Err, "A container has the label %s, but it is left alone: %v: %q\n", label, err, strings.TrimSpace(line))
			continue
		}
		// Compose cannot even stop a network whose directory somebody removed.
		if _, err := os.Stat(n.file("docker-compose.yml")); errors.Is(err, fs.ErrNotExist) {
			if err := n.Write(Defaults); err != nil {
				return nil, err
			}
		}
		if !n.Running {
			ids, err := e.ask("ps", "--quiet", "--filter", "label=com.docker.compose.project="+n.Project)
			if err != nil {
				return nil, err
			}
			n.Rest = ids != ""
		}
		all = append(all, n)
	}
	rank := func(n *Network) int {
		if n.Running {
			return 0
		}
		if n.Rest {
			return 1
		}
		return 2 + len(n.Project)
	}
	slices.SortStableFunc(all, func(a, b *Network) int { return rank(a) - rank(b) })
	return all, nil
}

// ours returns an error unless the names are those that New gives and the files
// are of tealgokit or missing.
func (n *Network) ours() error {
	name, named := strings.CutPrefix(n.Project, project+"_")
	if n.Project != project {
		if again, err := Name(name); !named || name == "" || err != nil || again != n.Project {
			return errors.New("that is no name of a network")
		}
	}
	if n.Node != n.Project+"_algod" {
		return errors.New("that is no name of its node")
	}
	top := filepath.Dir(n.Dir)
	if !filepath.IsAbs(n.Dir) || n.Dir != n.New(n.Project, top).Dir || filepath.Base(top) != "tealgokit" {
		return errors.New("that is no directory of a network")
	}
	for file, part := range map[string]string{"docker-compose.yml": label, ".env": avmKey} {
		text, err := os.ReadFile(n.file(file))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err == nil && !bytes.Contains(text, []byte(part)) {
			err = fmt.Errorf("%s is no file of tealgokit", n.file(file))
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (n *Network) file(name string) string { return filepath.Join(n.Dir, name) }

// Settings reads those the network was last made with.
func (n *Network) Settings() (Settings, error) {
	values, err := godotenv.Read(n.file(".env"))
	if errors.Is(err, fs.ErrNotExist) {
		return Defaults, nil
	}
	s := Settings{}
	if err == nil {
		s.AVM, err = strconv.Atoi(values[avmKey])
	}
	if err == nil {
		s.Dev, err = strconv.ParseBool(values[devKey])
	}
	if err == nil {
		s.Offset, err = strconv.Atoi(values[offsetKey])
	}
	if err == nil {
		err = s.Check()
	}
	if err != nil {
		return s, fmt.Errorf("%s: %w. Without that file the network gets the default settings", n.file(".env"), err)
	}
	return s, nil
}

// files returns what the directory should hold. Only a network with a name
// keeps a definition that it has.
func (n *Network) files(s Settings) (map[string]string, error) {
	env, err := s.env()
	if err != nil {
		return nil, err
	}
	files := map[string]string{".env": env + "\n", "docker-compose.yml": string(definition)}
	if n.Project != project {
		own, err := os.ReadFile(n.file("docker-compose.yml"))
		if err == nil {
			files["docker-compose.yml"] = string(own)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	return files, nil
}

// Changed tells if the network has to be made anew to get these settings.
func (n *Network) Changed(s Settings) (bool, error) {
	files, err := n.files(s)
	for name, text := range files {
		if now, failed := os.ReadFile(n.file(name)); failed != nil || string(now) != text {
			return true, err
		}
	}
	return false, err
}

// Write puts the files for the settings in place.
func (n *Network) Write(s Settings) error {
	all, err := n.files(s)
	if err != nil {
		return err
	}
	if err := files.Check(filepath.Dir(n.Dir), n.Dir); err != nil {
		return err
	}
	if err := os.MkdirAll(n.Dir, 0o755); err != nil {
		return err
	}
	for name, text := range all {
		if err := files.Check(filepath.Dir(n.Dir), n.file(name)); err != nil {
			return err
		}
		if err := os.WriteFile(n.file(name), []byte(text), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// Compose prepares a call of Compose for this network only. File and project
// are always named, so that neither the directory nor COMPOSE_FILE or
// COMPOSE_PROJECT_NAME of the user leads to other containers.
func (n *Network) Compose(args ...string) *exec.Cmd {
	return n.Command(append([]string{"compose", "--project-name", n.Project, "--project-directory", n.Dir,
		"--env-file", n.file(".env"), "--file", n.file("docker-compose.yml")}, args...)...)
}

// Taken is a port that something else uses.
type Taken struct {
	Port      int
	Container string // or empty
}

// Taken returns the ports for these settings that are not free, except those of
// networks that will stop first.
func (e *Engine) Taken(s Settings, own ...Settings) (taken []Taken) {
	for _, p := range Ports {
		number := p.number + s.Offset
		mine := slices.ContainsFunc(own, func(o Settings) bool {
			return slices.ContainsFunc(Ports, func(p Port) bool { return p.number+o.Offset == number })
		})
		if !mine && !Free(number) {
			name, _ := e.ask("ps", "--filter", "publish="+strconv.Itoa(number), "--format", "{{.Names}}")
			taken = append(taken, Taken{number, strings.Join(strings.Fields(name), ", ")})
		}
	}
	return taken
}

// Offset returns the first one in steps of 100 with which all ports are free.
func Offset() int {
	for offset := 100; ; offset += 100 {
		s := Settings{AVM: Defaults.AVM, Offset: offset}
		if s.Check() != nil {
			return 0
		}
		if !slices.ContainsFunc(Ports, func(p Port) bool { return !Free(p.number + offset) }) {
			return offset
		}
	}
}

// Free tells if no program here uses a port. It tries to connect as well as to
// listen, since macOS lets a program listen on one address while another one has
// the port on all.
func Free(port int) bool {
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	if c, err := net.DialTimeout("tcp", address, time.Second); err == nil {
		c.Close()
		return false
	}
	l, err := net.Listen("tcp", address)
	if err != nil {
		return false
	}
	return l.Close() == nil
}

// Up starts the containers and waits until algod and the indexer answer.
func (n *Network) Up(s Settings) error {
	args := []string{"up", "--detach", "--wait"}
	if !isatty.IsTerminal(os.Stderr.Fd()) {
		args = append(args, "--quiet-pull") // else a line for each part of each image
	}
	if err := n.Compose(args...).Run(); err != nil {
		return fmt.Errorf("%s compose up: %w. tealgokit localnet logs can say more", n.Program, err)
	}
	for _, url := range []string{s.URL("algod") + "/v2/status", s.URL("indexer") + "/health"} {
		n.Debug("waiting for %s", url)
		if err := wait(context.Background(), url); err != nil {
			return fmt.Errorf("%w. tealgokit localnet logs can say more", err)
		}
	}
	if s.AVM < 14 {
		return nil
	}
	return n.fits(s.URL("algod"))
}

// image finds the node of the definition.
var image = regexp.MustCompile(`(?m)^    image: (algorand/algod:\S+)$`)

// fits stops if the node is too old for AVM 14. That can only be one of a network
// with a name, whose definition the user can change.
func (n *Network) fits(url string) error {
	c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client, err := algod.MakeClient(url, Token)
	if err != nil {
		return err
	}
	sender, err := devnode.Richest(c, client)
	if err == nil {
		err = devnode.Check(c, client, sender)
	}
	if old := (*devnode.TooOld)(nil); errors.As(err, &old) {
		return fmt.Errorf("the node of %s is %w.\nGet the right one: write the image %s into %s, then tealgokit localnet reset. With --avm 13 the old one will do",
			n.Project, old, image.FindSubmatch(definition)[1], n.file("docker-compose.yml"))
	}
	return err
}

// Down removes the containers of this network and what they stored.
func (n *Network) Down() error {
	if err := n.Compose("down", "--volumes", "--remove-orphans").Run(); err != nil {
		return fmt.Errorf("%s compose down: %w", n.Program, err)
	}
	return nil
}

func wait(c context.Context, url string) error {
	c, cancel := context.WithTimeout(c, time.Minute)
	defer cancel()
	for {
		_, err := Get(c, url)
		if err == nil {
			return nil
		}
		select {
		case <-c.Done():
			return err
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// Get reads from algod or the indexer.
func Get(c context.Context, url string) ([]byte, error) {
	c, cancel := context.WithTimeout(c, 5*time.Second)
	defer cancel()
	r, err := http.NewRequestWithContext(c, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	r.Header.Set("X-Algo-API-Token", Token)
	answer, err := http.DefaultClient.Do(r)
	if err != nil {
		return nil, err
	}
	defer answer.Body.Close()
	text, err := io.ReadAll(answer.Body)
	if err == nil && answer.StatusCode != http.StatusOK {
		err = fmt.Errorf("%s: %s", url, answer.Status)
	}
	return text, err
}
