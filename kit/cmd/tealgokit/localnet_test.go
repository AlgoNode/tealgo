package main

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AlgoNode/tealgo/kit/internal/localnet"
	"github.com/AlgoNode/tealgo/tealtest/devnode/devnodetest"
)

type fake struct {
	*bench
	home string
}

func newFake(t *testing.T) fake {
	b := newBench(t, map[string]string{"fake/version": "2.40.3\n", "fake/networks": "", "fake/owner": "", "fake/rest": ""})
	b.put("../bin/docker")
	// These would lead Compose to other containers.
	b.env = append(b.env, "FAKE="+filepath.Join(b.dir, "fake"), "COMPOSE_FILE=/other.yml", "COMPOSE_PROJECT_NAME=other")
	return fake{b, filepath.Join(b.home, "config", "tealgokit")}
}

// calls returns those of Compose since the last time, without the part that
// each one must have.
func (f fake) calls(project, dir string) (all []string) {
	f.Helper()
	text, _ := os.ReadFile(filepath.Join(f.dir, "fake/calls"))
	os.Remove(filepath.Join(f.dir, "fake/calls"))
	want := fmt.Sprintf("compose --project-name %s --project-directory %s --env-file %s --file %s ", project, dir, filepath.Join(dir, ".env"), filepath.Join(dir, "docker-compose.yml"))
	for line := range strings.Lines(string(text)) {
		line = strings.TrimSpace(line)
		if line == "compose version --short" || strings.HasPrefix(line, "ps ") {
			continue
		}
		if rest, ok := strings.CutPrefix(line, want); ok {
			all = append(all, rest)
		} else {
			f.Errorf("a call that is not for %s in %s: %s", project, dir, line)
		}
	}
	return all
}

func (f fake) expect(project, dir string, want ...string) {
	f.Helper()
	if got := f.calls(project, dir); !slices.Equal(got, want) {
		f.Errorf("calls %q, want %q", got, want)
	}
}

func (f fake) read(file string) string {
	f.Helper()
	text, err := os.ReadFile(file)
	if err != nil {
		f.Fatal(err)
	}
	return string(text)
}

// network is what docker ps says of the node.
func network(project, dir, state string) string {
	return project + "|" + dir + "|" + project + "_algod|" + state + "|" + project + "\n"
}

const up = "up --detach --wait --quiet-pull"

func TestLocalnetCommandLine(t *testing.T) {
	f := newFake(t)
	for _, args := range [][]string{
		{"localnet", "nope"}, {"localnet", "start", "x"}, {"localnet", "start", "--nope"}, {"localnet", "start", "--avm", "12"}, {"localnet", "start", "--avm", "x"},
		{"localnet", "start", "--port-offset", "60000"}, {"localnet", "start", "--port-offset", "-4001"},
		{"localnet", "start", "--name", "../x"}, {"localnet", "stop", "x"}, {"localnet", "config", "lxc"}, {"explore", "nope"}, {"goal", "--nope"},
	} {
		f.want(2, nil, []string{"Error: "}, args...)
	}
	f.expect("", "")
	f.want(0, []string{"goal [GOAL_ARGS]...", "--console"}, nil, "goal", "-h")
	f.want(1, nil, []string{"needs a terminal"}, "localnet", "console")
	for _, args := range [][]string{{"status"}, {"logs"}} {
		f.want(1, nil, []string{"there is no network, tealgokit localnet start makes one"}, append([]string{"localnet"}, args...)...)
	}
	f.want(0, nil, []string{"No network of tealgokit runs"}, "localnet", "stop")

	f.write(map[string]string{"fake/version": "2.20.0\n"})
	f.want(1, nil, []string{"needs docker compose v2.23.1 or later, this is 2.20.0"}, "localnet", "start")
	f.want(0, []string{"Container engine set to `podman`"}, nil, "localnet", "config", "podman")
	if _, err := exec.LookPath("podman"); err != nil {
		f.want(1, nil, []string{"podman is not installed"}, "localnet", "start")
	}
	f.expect("", "")
}

// TestLocalnetFiles looks at the files and the calls of Compose.
func TestLocalnetFiles(t *testing.T) {
	f := newFake(t)
	offset := localnet.Offset()
	shift := fmt.Sprint("--port-offset=", offset)
	const name = "tealgokit_localnet"
	dir := filepath.Join(f.home, "localnet")
	env, file := filepath.Join(dir, ".env"), filepath.Join(dir, "docker-compose.yml")
	list := func(project, dir, state string) {
		f.write(map[string]string{"fake/networks": network(project, dir, state)})
	}

	f.want(1, nil, []string{"compose up: exit status 1"}, "localnet", "start", shift)
	f.expect(name, dir, up)
	first, compose := f.read(env), f.read(file)
	for _, part := range []string{`TEALGOKIT_CONSENSUS="future"`, "TEALGOKIT_AVM=14", `TEALGOKIT_DEV_MODE="true"`, fmt.Sprint("TEALGOKIT_ALGOD_PORT=", 4001+offset), fmt.Sprint("TEALGOKIT_POSTGRES_PORT=", 5443+offset)} {
		if !strings.Contains(first, part+"\n") {
			t.Errorf("no %s in\n%s", part, first)
		}
	}
	images := regexp.MustCompile(`(?m)^    image: (.*)$`).FindAllStringSubmatch(compose, -1)
	for _, i := range images {
		if !regexp.MustCompile(`^[a-z/-]+:[0-9a-z.-]+@sha256:[0-9a-f]{64}$`).MatchString(i[1]) {
			t.Error("no tag or no digest:", i[1])
		}
	}
	if len(images) != 4 {
		t.Errorf("%d images", len(images))
	}

	// A network that exists goes on as it is.
	list(name, dir, "exited")
	f.want(1, nil, nil, "localnet", "start")
	f.expect(name, dir, up)
	// Other settings, or files of another version of tealgokit, need a new one.
	for _, args := range [][]string{{"--avm", "13"}, {"--dev", "--no-dev"}, {"--port-offset", fmt.Sprint(offset + 1)}} {
		args = append([]string{"localnet", "start"}, args...)
		f.want(1, nil, []string{"Nothing was changed. Say --force to go on"}, args...)
		f.expect(name, dir)
		if f.read(env) != first {
			t.Errorf("%q changed the settings", args)
		}
	}
	f.want(1, nil, nil, "localnet", "start", "--avm", "13", "--no-dev", "--force")
	f.expect(name, dir, "down --volumes --remove-orphans", up)
	if text := f.read(env); !strings.Contains(text, "specs/tree/73c43b4a9699390884c51e2a9598d49e28373d10\"\n") || !strings.Contains(text, `DEV_MODE="false"`) {
		t.Error(text)
	}
	if err := os.WriteFile(file, []byte("older, with tealgokit.localnet"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.want(1, nil, []string{"made with other settings"}, "localnet", "start")
	f.expect(name, dir)
	f.want(1, nil, nil, "localnet", "reset", "--update")
	f.expect(name, dir, "down --volumes --remove-orphans", up)
	if f.read(file) != compose || !strings.Contains(f.read(env), "TEALGOKIT_AVM=13\n") {
		t.Error("reset must renew the definition and keep the settings")
	}
}

// TestLocalnetNamed has the default network running beside one with a name.
func TestLocalnetNamed(t *testing.T) {
	f := newFake(t)
	shift := fmt.Sprint("--port-offset=", localnet.Offset())
	own, dir := filepath.Join(f.dir, "conf/tealgokit/localnet_mine"), filepath.Join(f.home, "localnet")
	f.want(1, nil, nil, "localnet", "start", "--name", "mine", "-P", "conf", shift)
	f.expect("tealgokit_localnet_mine", own, up)
	if err := os.WriteFile(filepath.Join(own, "docker-compose.yml"), []byte("mine, with tealgokit.localnet"), 0o644); err != nil {
		t.Fatal(err)
	}
	mine := func(state string) string { return network("tealgokit_localnet_mine", own, state) }
	f.write(map[string]string{"fake/networks": mine("exited")})
	f.want(1, nil, nil, "localnet", "start", "--name", "mine")
	f.expect("tealgokit_localnet_mine", own, up)
	if out, _ := f.want(1, nil, []string{"Starting tealgokit_localnet_mine"}, "goal", "node", "status"); out != "" {
		t.Error("not from goal:", out)
	}
	f.expect("tealgokit_localnet_mine", own, up)
	f.want(1, nil, nil, "localnet", "start", "--name", "mine", "--avm", "13", "--force")
	f.expect("tealgokit_localnet_mine", own, "down --volumes --remove-orphans", up)
	if text := f.read(filepath.Join(own, "docker-compose.yml")); text != "mine, with tealgokit.localnet" {
		t.Error("the definition of a network with a name was replaced")
	}

	// Commands without a name mean the one that runs.
	f.write(map[string]string{"fake/networks": network("tealgokit_localnet", dir, "exited") + mine("running")})
	f.want(0, []string{"tealgokit_localnet_mine is stopped"}, nil, "localnet", "stop")
	f.expect("tealgokit_localnet_mine", own, "stop")
	f.want(0, nil, nil, "localnet", "logs", "-f", "--tail", "2")
	f.expect("tealgokit_localnet_mine", own, "logs --tail 2 --follow")

	// Its own ports are no obstacle when it runs, and Compose finds its files even
	// if somebody removed them.
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", fmt.Sprint(":", 4001+localnet.Offset()))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	f.want(1, nil, nil, "localnet", "start", "--name", "mine")
	f.expect("tealgokit_localnet_mine", own, up)
	if f.read(filepath.Join(dir, ".env")) == "" {
		t.Error("no files")
	}

	// Another one does not stop it without a question.
	f.want(1, nil, []string{"This stops the running network tealgokit_localnet_mine. Nothing was changed"}, "localnet", "start", shift)
	f.expect("", "")
}

// TestLocalnetStrangers has containers with the labels of tealgokit that it did
// not make. Any image can have them.
func TestLocalnetStrangers(t *testing.T) {
	f := newFake(t)
	const secret = "PASSWORD=x\n"
	f.write(map[string]string{"shop/.env": secret, "tealgokit/localnet/docker-compose.yml": "services: {}\n", "tealgokit/localnet_b/.env": secret})
	at := func(dir string) string { return filepath.Join(f.dir, dir) }
	before := f.tree("")
	const name = "tealgokit_localnet"
	for _, line := range []string{
		"shop_production|" + at("shop") + "|x|exited|shop_production\n",
		network(name, at("shop"), "exited"),
		network(name, at("tealgokit/localnet"), "exited"),                                // the files of somebody else
		network(name+"_b", at("tealgokit/localnet_b"), "running"),                        // without a definition
		network(name+"_b", at("tealgokit/localnet"), "exited"),                           // of another network
		network(name+"_", at("tealgokit/localnet_"), "exited"),                           // no name
		network(name+"_../x", at("tealgokit/localnet_../x"), "exited"),                   // no name
		network(name, "tealgokit/localnet", "exited"),                                    // from here
		network(name, at("new/localnet"), "exited"),                                      // of another program
		name + "|" + at("new/tealgokit/localnet") + "|other|running|" + name + "\n",      // another container
		name + "|" + at("new/tealgokit/localnet") + "|" + name + "_algod|running|shop\n", // of another project
		"||||\n", "|\n", name + "|a|b|c|d|e\n",
	} {
		f.write(map[string]string{"fake/networks": line})
		for _, args := range []string{"status", "logs", "stop"} {
			code := 1
			if args == "stop" { // there is nothing to stop
				code = 0
			}
			f.want(code, nil, []string{"it is left alone"}, "localnet", args)
		}
		f.expect("", "")
	}
	after := f.tree("")
	delete(after, "fake/networks")
	delete(before, "fake/networks")
	if !maps.Equal(before, after) {
		t.Errorf("files changed: %q", slices.Sorted(maps.Keys(after)))
	}
	// One of them does not keep the others from work.
	dir := at("new/tealgokit/localnet")
	f.write(map[string]string{"fake/networks": "||||\n" + network(name, dir, "exited")})
	f.want(1, nil, nil, "localnet", "reset", "-P", "x")
	f.expect(name, dir, "down --volumes --remove-orphans", up)
}

// TestLocalnetRest has a network whose node stopped by itself, while its database
// still has a port. It is no stranger to itself.
func TestLocalnetRest(t *testing.T) {
	f := newFake(t)
	offset := localnet.Offset()
	const name = "tealgokit_localnet"
	dir := filepath.Join(f.home, "localnet")
	f.want(1, nil, nil, "localnet", "start", fmt.Sprint("--port-offset=", offset))
	f.expect(name, dir, up)
	l, err := net.Listen("tcp", fmt.Sprint("127.0.0.1:", 5443+offset))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	f.write(map[string]string{"fake/networks": network(name, dir, "exited")})
	f.want(1, nil, []string{fmt.Sprintf("port %d is taken by another program", 5443+offset)}, "localnet", "start")
	f.want(0, nil, []string{"No network of tealgokit runs"}, "localnet", "stop")
	f.expect(name, dir)
	f.write(map[string]string{"fake/rest": "4ab2\n"})
	f.want(1, nil, []string{"compose up: exit status 1"}, "localnet", "start")
	f.expect(name, dir, up)
	f.want(1, nil, []string{"compose up: exit status 1"}, "localnet", "reset")
	f.expect(name, dir, "down --volumes --remove-orphans", up)
	f.want(0, []string{name + " is stopped"}, nil, "localnet", "stop")
	f.expect(name, dir, "stop")
}

// TestLocalnetWaits has a node and an indexer that answer late. The second node
// is too old for AVM 14, as one can be whose image the user named.
func TestLocalnetWaits(t *testing.T) {
	f := newFake(t)
	s := localnet.Settings{Offset: localnet.Offset()}
	dir := filepath.Join(f.home, "localnet")
	f.want(1, nil, nil, "localnet", "start", fmt.Sprint("--port-offset=", s.Offset))
	f.expect("tealgokit_localnet", dir, up)
	f.write(map[string]string{"fake/works": "", "fake/networks": network("tealgokit_localnet", dir, "exited")})
	node := &devnodetest.Node{Units: devnodetest.Right}
	ready := make(chan bool)
	go func() {
		defer close(ready)
		for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			if text, _ := os.ReadFile(filepath.Join(f.dir, "fake/calls")); strings.Contains(string(text), " up ") {
				break
			}
		}
		for _, service := range []string{"algod", "indexer"} {
			time.Sleep(200 * time.Millisecond)
			l, err := net.Listen("tcp", strings.TrimPrefix(s.URL(service), "http://"))
			if err != nil {
				t.Error(err)
				return
			}
			t.Cleanup(func() { l.Close() })
			var answers http.Handler = http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
			if service == "algod" {
				answers = node
			}
			go http.Serve(l, answers)
		}
	}()
	if out, _ := f.want(0, nil, []string{"tealgokit_localnet runs with AVM 14 and a block for each group.\n"}, "goal", "node", "status"); out != "" {
		t.Error("not from goal:", out)
	}
	<-ready
	node.Units = devnodetest.Old
	f.write(map[string]string{"fake/networks": network("tealgokit_localnet", dir, "running")})
	_, diag := f.want(1, nil, []string{"the node of tealgokit_localnet is algod 5.1.0, which is too old for AVM 14: five hashes cost 355 units there, not 56.",
		"write the image algorand/algod:ea4fb39", "into " + filepath.Join(dir, "docker-compose.yml")}, "localnet", "start")
	if strings.Contains(diag, " runs with ") {
		t.Error(diag)
	}
	f.want(0, []string{" runs with AVM 13 "}, nil, "localnet", "start", "--avm", "13", "--force")
}

// TestLocalnetPorts has somebody else on a port.
func TestLocalnetPorts(t *testing.T) {
	f := newFake(t)
	offset := localnet.Offset()
	l, err := net.Listen("tcp", fmt.Sprintf(":%d", 8980+offset)) // all addresses, as Docker does
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	taken := fmt.Sprintf("port %d is taken by ", 8980+offset)
	args := []string{"localnet", "start", "--force", fmt.Sprint("--port-offset=", offset)}
	_, diag := f.want(1, nil, []string{taken + "another program\nFree them, or take other ports: tealgokit localnet start --port-offset "}, args...)
	if strings.Contains(diag, "AlgoKit") {
		t.Error(diag)
	}
	f.write(map[string]string{"fake/owner": "algokit_sandbox_indexer\n"})
	f.want(1, nil, []string{taken + "algokit_sandbox_indexer\nAlgoKit LocalNet runs and stays as it is. Use that one, or stop it with algokit localnet stop, or take other ports: "}, args...)
	f.expect("", "")
	if _, err := os.Stat(filepath.Join(f.home, "localnet")); err == nil {
		t.Error("files were written")
	}
}

func TestExplore(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("only Linux: elsewhere this would open the browser of whoever runs the test")
	}
	b := newBench(t, nil)
	bin := filepath.Join(filepath.Dir(b.home), "bin", "xdg-open")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho \"$1\" >>\"$HOME/opened\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	b.want(0, []string{"https://lora.algokit.io/localnet\n"}, nil, "explore")
	b.want(0, []string{"https://lora.algokit.io/localnet\n"}, nil, "localnet", "explore")
	b.want(0, []string{"https://lora.algokit.io/testnet\n"}, nil, "explore", "testnet")
	text, err := os.ReadFile(filepath.Join(b.home, "opened"))
	if want := "https://lora.algokit.io/localnet\nhttps://lora.algokit.io/localnet\nhttps://lora.algokit.io/testnet\n"; err != nil || string(text) != want {
		t.Errorf("opened %s: %v", text, err)
	}
}

// TestLocalnetAlgoKit compares exit codes with AlgoKit, for command lines that
// start nothing. Left out are localnet config without -f, where AlgoKit asks, and
// localnet explore with an argument, where it stops with an internal error.
func TestLocalnetAlgoKit(t *testing.T) {
	algokit := os.Getenv("ALGOKIT")
	if algokit == "" {
		t.Skip("ALGOKIT is not set")
	}
	f := newFake(t)
	for _, args := range [][]string{
		{"localnet"}, {"localnet", "nope"}, {"localnet", "-h"}, {"localnet", "start", "-h"}, {"localnet", "start", "x"}, {"localnet", "start", "--nope"}, {"localnet", "start", "-n"},
		{"localnet", "stop", "x"}, {"localnet", "stop", "--force"}, {"localnet", "reset", "x"}, {"localnet", "reset", "--force"}, {"localnet", "status", "x"}, {"localnet", "status", "--nope"},
		{"localnet", "logs", "x"}, {"localnet", "logs", "--tail"}, {"localnet", "console", "x"}, {"localnet", "config", "lxc"}, {"localnet", "config"}, {"localnet", "config", "docker", "-f"},
		{"localnet", "codespace", "-h"}, {"localnet", "codespace", "x"}, {"localnet", "codespace", "--nope"}, {"localnet", "codespace", "-m", "nope"},
		{"localnet", "codespace", "-a", "x"}, {"localnet", "codespace", "-t", "x"}, {"localnet", "codespace", "-n"},
		{"goal", "-h"}, {"explore", "nope"}, {"explore", "localnet", "x"},
	} {
		want, _, _ := f.start(algokit, "", append([]string{"--skip-version-check"}, args...)...)
		if got, out, diag := f.kit(args...); got != want {
			t.Errorf("%q: exit code %d, AlgoKit has %d\n%s%s", args, got, want, out, diag)
		}
	}
}

// compose lets the tests find Compose, which is a plugin and can be in the home
// of the user.
func (b *bench) compose() {
	b.Helper()
	b.env = append(b.env, "DOCKER_CONFIG="+filepath.Join(b.home, "docker"))
	if home, err := os.UserHomeDir(); err == nil {
		plugins := filepath.Join(home, ".docker", "cli-plugins")
		if _, err := os.Stat(plugins); err == nil {
			if err := os.MkdirAll(filepath.Join(b.home, "docker"), 0o755); err != nil {
				b.Fatal(err)
			}
			if err := os.Symlink(plugins, filepath.Join(b.home, "docker", "cli-plugins")); err != nil {
				b.Fatal(err)
			}
		}
	}
}

// TestLocalnetDocker runs real containers under the name test, at free ports. It
// stops if another network of tealgokit runs and looks after that of AlgoKit.
func TestLocalnetDocker(t *testing.T) {
	if os.Getenv("TEALGOKIT_DOCKER") == "" {
		t.Skip("TEALGOKIT_DOCKER is not set")
	}
	docker := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("docker", args...).Output()
		if err != nil {
			t.Fatal(args, err)
		}
		return strings.TrimSpace(string(out))
	}
	theirs := func() (all []string) {
		for _, id := range strings.Fields(docker("ps", "--all", "--quiet", "--no-trunc", "--filter", "name=^algokit_")) {
			all = append(all, docker("inspect", "--format", "{{.Name}} {{.Id}} {{.State.Status}} {{.State.StartedAt}} {{.State.FinishedAt}}", id))
		}
		return all
	}
	const project = "tealgokit_localnet_test"
	if docker("ps", "--all", "--quiet", "--filter", "name=^"+project+"_") != "" {
		t.Fatal("there are containers of an earlier run, see docker ps --all")
	}
	algokit := theirs()
	t.Logf("containers of AlgoKit: %d", len(algokit))
	t.Cleanup(func() {
		exec.Command("docker", "compose", "--project-name", project, "down", "--volumes").Run()
		if now := theirs(); !slices.Equal(now, algokit) {
			t.Errorf("AlgoKit LocalNet was\n%q and is\n%q", algokit, now)
		}
	})

	b := newBench(t, map[string]string{"sub/a.teal": "#pragma version 14\nint 1\n", "bad.teal": "#pragma version 14\nnope\n"})
	b.compose()
	offset := localnet.Offset()
	settings := localnet.Settings{AVM: 14, Offset: offset}
	algod, indexer := settings.URL("algod"), settings.URL("indexer")
	get := func(url string, v any) {
		t.Helper()
		text, err := localnet.Get(t.Context(), url)
		if err == nil {
			err = json.Unmarshal(text, v)
		}
		if err != nil {
			t.Fatal(url, err)
		}
	}
	round := func() (n struct {
		Round uint64 `json:"last-round"`
	}) {
		t.Helper()
		get(algod+"/v2/status", &n)
		return n
	}
	follows := func() uint64 {
		t.Helper()
		var health struct{ Round uint64 }
		want := round().Round
		for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
			if get(indexer+"/health", &health); health.Round >= want {
				return want
			}
		}
		t.Fatalf("the indexer is at round %d, algod at %d", health.Round, want)
		return 0
	}
	contracts := func(avm string) {
		t.Helper()
		c := exec.Command("go", "test", "-count=1", "-v", "-run=^TestLocalnet$", ".")
		c.Dir = filepath.Join(root, "tealtest")
		c.Env = append(os.Environ(), "GOWORK=off", "TEALGO_LOCALNET="+algod, "TEALGO_LOCALNET_AVM="+avm)
		out, err := c.CombinedOutput()
		if err != nil || !strings.Contains(string(out), "--- PASS: TestLocalnet") {
			t.Fatalf("contracts on AVM %s: %v\n%s", avm, err, out)
		}
		t.Logf("%s", out)
		var found struct {
			Applications []struct{ ID uint64 }
		}
		follows()
		get(indexer+"/v2/applications", &found)
		if want := map[string]int{"13": 1, "14": 2}[avm]; len(found.Applications) != want {
			t.Errorf("the indexer has %d applications, want %d", len(found.Applications), want)
		}
	}

	start := time.Now()
	b.want(0, []string{project + " runs with AVM 14 and a block for each group.\n", algod + "\n", settings.URL("KMD") + "\n", indexer + "\n"}, nil,
		"localnet", "start", "--name", "test", "--port-offset", fmt.Sprint(offset))
	t.Logf("started in %v", time.Since(start).Round(100*time.Millisecond))
	b.want(0, []string{"consensus future\n", "round 0\n", "indexer   " + indexer + ", version 3.12.0"}, nil, "localnet", "status")
	contracts("14")
	at := follows()

	// goal reads and writes files here, and they belong to the user.
	b.want(0, []string{"Last consensus protocol: future"}, nil, "goal", "node", "status")
	b.want(0, []string{"sub/a.teal: "}, nil, "goal", "clerk", "compile", "sub/a.teal")
	b.want(0, nil, nil, "goal", "clerk", "compile", filepath.Join(b.dir, "sub/a.teal"), "-o", filepath.Join(b.dir, "abs.bin"))
	b.want(0, nil, nil, "goal", "clerk", "compile", "sub/a.teal", "-o", "rel.bin")
	b.want(1, nil, []string{"bad.teal: "}, "goal", "clerk", "compile", "bad.teal")
	files := b.tree("")
	for _, name := range []string{"sub/a.teal.tok", "abs.bin", "rel.bin"} {
		if !strings.HasPrefix(files[name], "\x0e\x81\x01") || len(files) != 5 {
			t.Errorf("%s in %q", name, files)
		}
	}
	if left := docker("exec", project+"_algod", "ls", "/tmp"); strings.Contains(left, "tealgokit") {
		t.Error("left in the container:", left)
	}
	logs, _ := b.want(0, nil, nil, "localnet", "logs", "--tail", "1")
	for _, name := range []string{"algod", "postgres", "conduit", "indexer"} {
		if !strings.Contains(logs, project+"_"+name) {
			t.Errorf("no log of %s:\n%s", name, logs)
		}
	}

	// It keeps its state when it stops. The numbers of its processes stay behind in
	// files, and goal would end whoever has them at the next start. Here that is
	// the script of the container, always and not only by chance.
	script := docker("exec", project+"_algod", "sh", "-c", `for p in /proc/[0-9]*; do if tr '\0' ' ' <$p/cmdline 2>/dev/null | grep -q '^bash /node/run/run.sh'; then basename $p; fi; done | head -n 1`)
	b.want(0, []string{project + " is stopped."}, nil, "localnet", "stop")
	pid := filepath.Join(b.dir, "kmd.pid")
	b.write(map[string]string{"kmd.pid": script})
	docker("cp", pid, project+"_algod:/algod/data/kmd-v0.5/kmd.pid")
	docker("cp", pid, project+"_algod:/algod/data/algod.pid")
	os.Remove(pid)
	b.want(1, nil, []string{" does not run, tealgokit localnet start starts it"}, "localnet", "status")
	b.want(0, []string{"runs with AVM 14 "}, nil, "localnet", "start", "--name", "test")
	if _, err := localnet.Get(t.Context(), settings.URL("KMD")+"/versions"); err != nil || script == "" {
		t.Errorf("KMD after a stop, with the script at %q: %v", script, err)
	}
	if out, _ := b.want(0, nil, nil, "goal", "node", "lastround"); strings.TrimSpace(out) != fmt.Sprint(at) {
		t.Errorf("round %s after a stop at %d", out, at)
	}
	follows()

	b.want(1, nil, []string{"Nothing was changed"}, "localnet", "start", "--name", "test", "--avm", "13")
	b.want(0, []string{"runs with AVM 13 "}, nil, "localnet", "start", "--name", "test", "--avm", "13", "--force")
	contracts("13")
	b.want(0, []string{"runs with AVM 13 "}, nil, "localnet", "reset")
	if n := round().Round; n != 0 {
		t.Error("round after a reset:", n)
	}

	// Without the developer mode blocks come by themselves.
	b.want(0, []string{"blocks every few seconds"}, nil, "localnet", "start", "--name", "test", "--avm", "14", "--no-dev", "--force")
	for deadline := time.Now().Add(time.Minute); round().Round < 3 && time.Now().Before(deadline); time.Sleep(time.Second) {
	}
	if n := follows(); n < 3 {
		t.Error("no blocks, round", n)
	}
	if answer, err := http.Get(algod + "/v2/status"); err != nil || answer.StatusCode != http.StatusUnauthorized {
		t.Error("algod must ask for the token", answer, err)
	} else {
		io.Copy(io.Discard, answer.Body)
		answer.Body.Close()
	}
}
