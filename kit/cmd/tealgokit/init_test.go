package main

import (
	"cmp"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/AlgoNode/tealgo/kit/internal/faketest"
	"github.com/AlgoNode/tealgo/tealtest/devnode/devnodetest"
)

// initBench is a bench whose Git knows a name, so that commits work, and whose
// tests find the node of whoever runs this one.
func initBench(t *testing.T, files map[string]string) *bench {
	t.Helper()
	b := newBench(t, files)
	config := filepath.Join(b.home, "gitconfig")
	if err := os.WriteFile(config, []byte("[user]\nname = Test\nemail = test@example.com\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	b.env = append(b.env, "GIT_CONFIG_GLOBAL="+config, "GIT_CONFIG_NOSYSTEM=1", "TEALGO_ALGOD="+os.Getenv("TEALGO_ALGOD"))
	return b
}

func (b *bench) git(dir string, args ...string) string {
	b.Helper()
	code, out, diag := b.start("git", dir, args...)
	if code != 0 {
		b.Fatalf("git %q: %s%s", args, out, diag)
	}
	return out
}

// node skips a test that needs the reference node.
func node(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath(cmp.Or(os.Getenv("TEALGO_ALGOD"), "algod")); err != nil {
		t.Skip("NOT RUN: there is no node, see docs/CLIENTS.md")
	}
}

// works builds, vets and tests a project that init made, and then checks that
// its test sees mistakes.
func (b *bench) works(dir string) {
	b.Helper()
	run := func(want int, name string, parts ...string) {
		b.Helper()
		code, out, diag := b.start(os.Args[0], dir, "project", "run", name)
		if code != want {
			b.Errorf("%s: %s: exit code %d, want %d\n%s%s", dir, name, code, want, out, diag)
		}
		for _, part := range parts {
			if !strings.Contains(out+diag, part) {
				b.Errorf("%s: %s: no %q in\n%s%s", dir, name, part, out, diag)
			}
		}
	}
	run(0, "build", "artifacts/testdata/savings (approval ")
	if code, out, diag := b.start(os.Args[0], dir, "project", "run", "vet"); code != 0 || out+diag != "" {
		b.Errorf("%s: vet: %d\n%s%s", dir, code, out, diag)
	}
	run(0, "test", "ok  \texample.com/savings")

	path := filepath.Join(b.dir, dir, "testdata/savings.go")
	good, err := os.ReadFile(path)
	if err != nil {
		b.Fatal(err)
	}
	for _, m := range []struct{ old, new, name, want string }{
		{"	Assert(txn.Sender == owner, \"only the owner\")\n", "", "test", "only the owner"},
		{"	Assert(payment.Receiver == app.Address, \"payment to another account\")\n", "", "vet", "payment"},
		{"amount <= held", "amount < held", "test", "FAIL"},
		{"paused = until", "paused = later", "build", "savings.go:76:11: E_NAME"},
	} {
		if n := strings.Count(string(good), m.old); n != 1 {
			b.Fatalf("%q is %d times in the contract", m.old, n)
		}
		if err := os.WriteFile(path, []byte(strings.Replace(string(good), m.old, m.new, 1)), 0o600); err != nil {
			b.Fatal(err)
		}
		run(1, m.name, m.want)
	}
	if err := os.WriteFile(path, good, 0o600); err != nil {
		b.Fatal(err)
	}
}

func TestInit(t *testing.T) {
	node(t)
	b := initBench(t, nil)
	b.want(0, []string{"Created shop from the template contract\n", "Made the first commit\n", "Next: cd shop/projects/shop"}, nil, "init", "--name", "shop", "--defaults")
	files := b.tree("shop")
	for _, name := range []string{
		".algokit.toml", "AGENTS.md", "CLAUDE.md", "README.md", ".github/workflows/shop.yml", ".vscode/settings.json",
		"projects/shop/.algokit.toml", "projects/shop/AGENTS.md", "projects/shop/CLAUDE.md", "projects/shop/README.md", "projects/shop/.gitignore",
		"projects/shop/.vscode/tasks.json", "projects/shop/testdata/savings.go", "projects/shop/savings_test.go", "projects/shop/go.sum",
	} {
		if files[name] == "" {
			t.Errorf("there is no %s", name)
		}
	}
	if !strings.Contains(files[".github/workflows/shop.yml"], `working-directory: "projects/shop"`) {
		t.Error("the workflow runs somewhere else")
	}
	// A commit that only this machine has is no use for GitHub.
	if got := files[".github/workflows/shop.yml"]; !strings.Contains(got, "          repository: AlgoNode/tealgo\n          # This is the newest TealGo.") || strings.Contains(got, "\n          ref:") {
		t.Error("the workflow gets another TealGo:\n" + got)
	}
	if got := files["projects/shop/testdata/savings.go"]; got != text(t, "starter/testdata/savings.go") {
		t.Error("not the starter contract:\n" + got)
	}
	// What is personal stays out of Git.
	if got := b.git("shop", "status", "--short", "--ignored"); got != "!! .claude/\n!! projects/shop/.claude/\n" {
		t.Error(got)
	}
	b.works("shop/projects/shop")
	b.want(0, nil, nil, "init", "-n", "pinned", "--defaults", "--no-git", "--no-bootstrap", "-a", "tealgo_commit", "abc")
	if got := b.tree("pinned")[".github/workflows/pinned.yml"]; !strings.Contains(got, "          repository: AlgoNode/tealgo\n          ref: \"abc\" # that made this project. A later one can want changes\n          path: .tealgo\n") {
		t.Error("the workflow does not get the commit:\n" + got)
	}

	// A second project, from another place in the workspace.
	code, out, diag := b.start(os.Args[0], "shop/projects/shop", "init", "-n", "second", "--defaults", "--git")
	if code != 0 || !strings.Contains(out, "shop/projects/second") || !strings.Contains(diag, "in a Git repository already") {
		t.Fatal(code, out, diag)
	}
	_, list, _ := b.start(os.Args[0], "shop", "project", "list")
	if want := "workspace: " + b.dir + "/shop\n  - second (" + b.dir + "/shop/projects/second) contract\n  - shop (" + b.dir + "/shop/projects/shop) contract\n"; list != want {
		t.Error(list)
	}
	if b.tree("shop")[".github/workflows/second.yml"] == "" {
		t.Error("GitHub does not see the second workflow")
	}
	code, out, diag = b.start(os.Args[0], "shop", "project", "run", "test")
	if code != 0 || strings.Count(out, "ok  \texample.com/savings") != 2 {
		t.Error(code, out, diag)
	}

	// Without a workspace, in a directory whose name has everything that a file
	// format could trip over, with a clone whose path has it too.
	odd := `a "b" 'c' é {{ 1 }} $HOME #`
	clone := filepath.Join(b.home, odd)
	if err := os.Symlink(must(filepath.Abs(root)), clone); err != nil {
		t.Fatal(err)
	}
	b.write(map[string]string{odd + "/notes.txt": "mine", odd + "/.env": "SECRET=1"})
	code, out, diag = b.start(os.Args[0], odd, "init", "-n", ".", "--no-workspace", "--defaults", "-a", "tealgo_path", clone)
	if code != 0 {
		t.Fatal(out, diag)
	}
	if got := strings.Fields(b.git(odd, "ls-files")); slices.Contains(got, "notes.txt") || slices.Contains(got, ".env") || !slices.Contains(got, "go.mod") {
		t.Error("the first commit has", got)
	}
	if code, out, _ := b.start(os.Args[0], odd, "doctor"); code != 0 || !strings.Contains(out, "project: "+odd+", type contract") {
		t.Error(out)
	}
	b.works(odd)
}

// clientTest goes into the contract project, whose module has the node, and runs
// the test of the client on it.
const clientTest = `package savings

import (
	"net/url"
	"os"
	"os/exec"
	"testing"

	"github.com/AlgoNode/tealgo/tealtest"
	"github.com/algorand/go-algorand-sdk/v2/mnemonic"
)

func TestClient(t *testing.T) {
	node := tealtest.StartAVM(t, 13)
	words, err := mnemonic.FromPrivateKey(node.Account(t, 100_000_000).PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	at, err := url.Parse(node.URL)
	if err != nil {
		t.Fatal(err)
	}
	c := exec.Command(os.Getenv("TEALGOKIT"), "project", "run", "test")
	c.Dir = os.Getenv("CLIENT")
	c.Env = append(os.Environ(), "ALGOD_SERVER=http://"+at.Hostname(), "ALGOD_PORT="+at.Port(), "ALGOD_TOKEN="+node.Token, "DISPENSER_MNEMONIC="+words)
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
`

// TestInitClients makes both projects with a client and runs their tests, also
// on a contract with mistakes. It gets packages from the network.
func TestInitClients(t *testing.T) {
	if os.Getenv("TEALGOKIT_CLIENTS") == "" {
		t.Skip("NOT RUN: TEALGOKIT_CLIENTS=1 lets this test get packages with uv and bun")
	}
	node(t)
	b := initBench(t, nil)
	for _, name := range []string{"UV_CACHE_DIR", "UV_PYTHON_INSTALL_DIR", "BUN_INSTALL_CACHE_DIR"} {
		if dir := os.Getenv(name); dir != "" {
			b.env = append(b.env, name+"="+dir)
		}
	}
	b.want(2, nil, []string{"python-client is two projects"}, "init", "-n", "x", "-t", "python-client", "--defaults", "--no-workspace")
	env := b.env
	for _, c := range []struct{ kind, spec string }{{"python-client", "clients/savings.py"}, {"frontend", "src/clients/savings.ts"}} {
		t.Run(c.kind, func(t *testing.T) {
			b := *b
			b.T = t
			top := c.kind + ".x"
			b.want(0, nil, nil, "init", "-n", top, "-t", c.kind, "--defaults")
			contract, client := top+"/projects/"+top+"-contract", top+"/projects/"+top+"-"+c.kind
			read := func(name string) string {
				text, err := os.ReadFile(filepath.Join(b.dir, name))
				if err != nil {
					t.Fatal(err)
				}
				return string(text)
			}
			b.write(map[string]string{contract + "/client_test.go": clientTest})
			b.env = append(slices.Clone(env), "CLIENT="+filepath.Join(b.dir, client), "TEALGOKIT="+os.Args[0])
			test := func(want int, part string) {
				t.Helper()
				if code, out, diag := b.start(os.Args[0], top, "project", "run", "build"); code != 0 {
					t.Fatal(out, diag)
				}
				// Go does not know the files of the client, so it must not take an old result.
				code, out, diag := b.start("go", contract, "test", "-count=1", "-run", "TestClient")
				if code != want || !strings.Contains(out, part) {
					t.Errorf("exit code %d, want %d and %q\n%s%s", code, want, part, out, diag)
				}
			}
			test(0, "ok  ")
			b.noWallet(client)
			if code, out, diag := b.start(os.Args[0], top, "project", "run", "vet"); code != 0 {
				t.Error(out, diag)
			}
			if read(client+"/"+c.spec) == "" || b.git(top, "status", "--short") != "?? projects/"+top+"-contract/client_test.go\n" {
				t.Error("the client is empty or Git has it:", b.git(top, "status", "--short"))
			}
			path := contract + "/testdata/savings.go"
			good := read(path)
			for _, m := range []struct{ old, new, want string }{
				{`amount <= held, "amount"`, `amount <= held+5, "amount"`, "amount"},
				{"	Assert(txn.Sender == owner, \"only the owner\")\n", "", "FAIL"},
				{"held -= amount", "held -= amount - 1", "600001"},
			} {
				bad := strings.Replace(good, m.old, m.new, 1)
				if bad == good {
					t.Fatalf("%q is not in the contract", m.old)
				}
				b.write(map[string]string{path: bad})
				test(1, m.want)
			}
		})
	}
}

// noWallet starts the test of a client on a pretended LocalNet, where it cannot
// pass, and checks that it only reads wallets. Two programs that create the same
// one at the same time disturb each other.
func (b *bench) noWallet(client string) {
	b.Helper()
	var lock sync.Mutex
	calls := map[string]bool{}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lock.Lock()
		calls[r.Method+" "+r.URL.Path] = true
		lock.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v2/transactions/params":
			io.WriteString(w, `{"consensus-version":"future","fee":0,"genesis-hash":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=","genesis-id":"dockernet-v1","last-round":1,"min-fee":1000}`)
		case "/genesis":
			io.WriteString(w, `{"alloc":[{"addr":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAY5HFKQ","comment":"Wallet1","state":{}}],"id":"v1","network":"dockernet"}`)
		case "/v1/wallets":
			io.WriteString(w, `{"wallets":[]}`)
		default:
			w.WriteHeader(http.StatusInternalServerError)
			io.WriteString(w, `{"message":"this is no node"}`)
		}
	}))
	defer s.Close()
	at := must(url.Parse(s.URL))
	quiet := *b
	quiet.env = append(slices.Clone(b.env), "ALGOD_SERVER=http://"+at.Hostname(), "ALGOD_PORT="+at.Port(), "KMD_PORT="+at.Port(), "ALGOD_TOKEN=a")
	code, out, diag := quiet.start(os.Args[0], client, "project", "run", "test")
	if code == 0 || !calls["GET /v1/wallets"] || calls["POST /v1/wallet"] {
		b.Errorf("exit code %d, calls %v\n%s%s", code, slices.Sorted(maps.Keys(calls)), out, diag)
	}
}

// TestInitOrders adds projects to a workspace in several orders.
func TestInitOrders(t *testing.T) {
	quick := []string{"--defaults", "--no-git", "--no-bootstrap"}
	for name, c := range map[string]struct {
		steps []string // name=template
		dirs  []string
		order string // of build, contracts first
	}{
		"contract first":  {[]string{"shop=contract", "py=python-client", "web=frontend"}, []string{"py", "shop", "web"}, "shop py web"},
		"clients first":   {[]string{"shop=frontend", "py=python-client", "api=contract"}, []string{"api", "py", "shop-contract", "shop-frontend"}, "shop-contract api py shop-frontend"},
		"contracts later": {[]string{"zoo=contract", "web=frontend", "bar=contract", "abc=contract"}, []string{"abc", "bar", "web", "zoo"}, "zoo bar abc web"},
		"empty workspace": {[]string{"=", "web=frontend"}, []string{"web-contract", "web-frontend"}, "web-contract web-frontend"},
	} {
		t.Run(name, func(t *testing.T) {
			b := initBench(t, nil)
			at, top := "", ""
			for _, step := range c.steps {
				project, kind, _ := strings.Cut(step, "=")
				if project == "" { // a workspace that others made
					top, at = "ws", "ws"
					b.write(map[string]string{"ws/.algokit.toml": text(t, "kit/template/workspace/.algokit.toml"), "ws/projects/notes.txt": "x"})
					continue
				}
				code, out, diag := b.start(os.Args[0], at, append([]string{"init", "-n", project, "-t", kind}, quick...)...)
				if code != 0 || strings.Contains(diag, "Warning") {
					t.Fatal(out, diag)
				}
				// The last line and the first one name directories that exist.
				for _, m := range regexp.MustCompile("Created (.*) from|cd (.*) and read").FindAllStringSubmatch(out, -1) {
					if _, err := os.Stat(filepath.Join(b.dir, at, m[1]+m[2], "README.md")); err != nil {
						t.Error(step, err)
					}
				}
				if top == "" {
					top = project
				}
				at = top
			}
			entries := must(os.ReadDir(filepath.Join(b.dir, top, "projects")))
			var dirs []string
			for _, e := range entries {
				if e.IsDir() {
					dirs = append(dirs, e.Name())
				}
			}
			if !slices.Equal(dirs, c.dirs) {
				t.Errorf("the projects are %q, want %q", dirs, c.dirs)
			}
			_, out, _ := b.start(os.Args[0], top, "project", "run", "build", "--list")
			var order []string
			for line := range strings.Lines(out) {
				project, _, _ := strings.Cut(line, ":")
				order = append(order, project)
			}
			if got := strings.Join(order, " "); got != c.order {
				t.Errorf("build runs in %s, want %s", got, c.order)
			}
			if file := b.tree(top)[".algokit.toml"]; !strings.Contains(file, "# These come first and one after the other") {
				t.Error("the workspace file lost its comments:\n" + file)
			}
		})
	}
}

// TestInitForeignOrder adds projects to workspaces that init did not make.
func TestInitForeignOrder(t *testing.T) {
	const head = "[project]\ntype = 'workspace'\nprojects_root_path = 'p'\n"
	api := "[project]\ntype = 'contract'\nname = 'api'\n"
	for name, c := range map[string]struct{ file, kind, want, warning string }{
		"no order":           {head, "frontend", head + "\n[project.run]\nbuild = [\"api\"]\n", "contract savings"},
		"only contracts":     {head, "contract", head, ""},
		"another order":      {head + "\n[project.run]\n# mine\ntest = ['web']\n", "frontend", head + "\n[project.run]\n\n# mine\ntest = ['web']\nbuild = [\"api\"]\n", "contract savings"},
		"a gone project":     {head + "\n[project.run]\nbuild = ['gone'] # mine\n", "contract", head + "\n[project.run]\nbuild = [\"gone\", \"api\", \"web\"]  # mine\n", ""},
		"before a client":    {head + "\n[project.run]\nbuild = ['api', 'page']\n", "contract", head + "\n[project.run]\nbuild = [\"api\", \"web\", \"page\"]\n", ""},
		"a table in between": {"project.run.test = ['x']\nproject.type = 'workspace'\nproject.projects_root_path = 'p'\n", "frontend", "project.run.test = ['x']\nproject.type = 'workspace'\nproject.projects_root_path = 'p'\n", `Write build = ["api"]`},
	} {
		t.Run(name, func(t *testing.T) {
			b := initBench(t, map[string]string{".algokit.toml": c.file, "p/api/.algokit.toml": api, "p/page/.algokit.toml": "[project]\ntype = 'frontend'\nname = 'page'\n"})
			if name == "only contracts" {
				must(0, os.RemoveAll(filepath.Join(b.dir, "p/page")))
			}
			code, out, diag := b.start(os.Args[0], "", "init", "-n", "web", "-t", c.kind, "--defaults", "--no-git", "--no-bootstrap")
			if code != 0 || !strings.Contains(diag, c.warning) || c.warning == "" && strings.Contains(diag, "Warning") {
				t.Fatal(code, out, diag)
			}
			if got := b.tree("")[".algokit.toml"]; got != c.want {
				t.Errorf("got\n%s\nwant\n%s", got, c.want)
			}
		})
	}
}

// TestLinkSameName links contracts of the same name. The generator is a script
// that copies the interface.
func TestLinkSameName(t *testing.T) {
	spec := func(method string) string { return `{"name":"Same","methods":["` + method + `"]}` }
	b := initBench(t, map[string]string{
		".algokit.toml":     "[project]\ntype = 'workspace'\nprojects_root_path = 'p'\n",
		"p/a/.algokit.toml": "[project]\ntype = 'contract'\nname = 'a'\n", "p/a/artifacts/Same.arc56.json": spec("one"),
		"p/b/.algokit.toml": "[project]\ntype = 'contract'\nname = 'b'\n", "p/b/artifacts/Same.arc56.json": spec("one"),
		"p/web/.algokit.toml": "[project]\ntype = 'frontend'\nname = 'web'\nartifacts = 'c'\n",
	})
	b.put("p/web/" + venv + "/algokitgen-py")
	link := func(want int, client string, parts []string, args ...string) {
		t.Helper()
		code, out, diag := b.start(os.Args[0], "p/web", append([]string{"project", "link", "-l", "python"}, args...)...)
		if code != want {
			t.Errorf("exit code %d, want %d\n%s%s", code, want, out, diag)
		}
		for _, part := range parts {
			if !strings.Contains(diag, part) {
				t.Errorf("no %q in\n%s", part, diag)
			}
		}
		if got := b.tree("p/web/c"); len(got) != 1 || got["same.py"] != client {
			t.Errorf("the clients are %q", got)
		}
	}
	link(0, spec("one"), nil, "--all") // the same client twice
	b.write(map[string]string{"p/b/artifacts/Same.arc56.json": spec("two")})
	link(1, spec("one"), []string{"b/artifacts/Same.arc56.json", "a/artifacts/Same.arc56.json", "a different contract has the client c/same.py already"}, "--all")
	link(0, spec("two"), nil, "-p", "b") // an older client is replaced
	link(1, spec("one"), []string{"a client is missing"}, "--all", "--fail-fast")
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func TestInitRefuses(t *testing.T) {
	b := initBench(t, map[string]string{
		"full/README.md": "mine", "full/other": "x", "file": "x",
		"space/.algokit.toml": "[project]\ntype = 'workspace'\nprojects_root_path = 'p'\n", "space/p/old/x": "",
		"tasks/copier.yaml": "_tasks: ['touch ran']\n", "tasks/x": "", "plain/x": "",
		"asks/copier.yaml": "deep:\n  type: str\n  help: How deep\n", "asks/{{ deep }}": "",
	})
	quick := []string{"--defaults", "--no-git", "--no-bootstrap"}
	trust := "--UNSAFE-SECURITY-accept-template-url"
	before := b.tree("")
	for _, c := range []struct {
		code int
		want string
		args []string
	}{
		{1, "with --defaults", []string{"-n", "x"}},
		{1, "name the project with --name", nil},
		{2, "Invalid value for '--name'", []string{"-n", "a b"}},
		{2, "Invalid value for '--name'", []string{"-n", "../x"}},
		{2, "Invalid value for '--name'", []string{"-n", ".."}},
		{2, "file exists", []string{"-n", "file"}},
		{2, "'nope' is no template. There are contract, python-client, frontend.", []string{"-n", "x", "-t", "nope"}},
		{2, "unknown flag: --nope.\n", []string{"-n", "x", "--nope"}},
		{2, "unknown flag: --no-ides. Did you mean --no-ide?", []string{"-n", "x", "--no-ides"}},
		{1, "cannot use both", []string{"-n", "x", "-t", "contract", "--template-url", "plain"}},
		{1, "needs --template-url", []string{"-n", "x", "--template-url-ref", "main"}},
		{1, "no question nokey", []string{"-n", "x", "-a", "nokey", "1"}},
		{1, "is no clone of TealGo", []string{"-n", "x", "-a", "tealgo_path", "full"}},
		{1, "In the way: full/README.md", []string{"-n", "full"}},
		{1, "says that you trust the template", []string{"-n", "x", "--template-url", "plain"}},
		{1, "it has no copier.yaml", []string{"-n", "x", "--template-url", "plain", trust}},
		{1, "_tasks: tealgokit does not support", []string{"-n", "x", "--template-url", "tasks", trust}},
		{1, "cannot clone", []string{"-n", "x", "--template-url", "nosuch", trust}},
		{1, "deep: How deep. Answer it with -a deep VALUE", []string{"-n", "x", "--template-url", "asks", trust}},
		{1, "is outside of the project", []string{"-n", "x", "--template-url", "asks", trust, "-a", "deep", "../../../x"}},
	} {
		if c.want != "with --defaults" {
			c.args = append(c.args, quick...)
		}
		b.want(c.code, nil, []string{c.want}, append([]string{"init"}, c.args...)...)
		if after := b.tree(""); !maps.Equal(before, after) {
			t.Fatalf("%q changed files", c.args)
		}
	}
	if code, _, diag := b.start(os.Args[0], "space", "init", "-n", "old", "--defaults"); code != 2 || !strings.Contains(diag, "p/old exists") {
		t.Error(code, diag)
	}
	if code, _, diag := b.start(os.Args[0], "space", "init", "-n", ".", "--defaults"); code != 2 || !strings.Contains(diag, "is in the workspace") {
		t.Error(code, diag)
	}
	// A failure in the middle leaves nothing: a link leads out of the directory.
	if err := os.MkdirAll(filepath.Join(b.dir, "outside"), 0o755); err != nil {
		t.Fatal(err)
	}
	b.write(map[string]string{"linked/keep": "x"})
	if err := os.Symlink("../outside", filepath.Join(b.dir, "linked/testdata")); err != nil {
		t.Fatal(err)
	}
	b.want(1, nil, []string{"is a link"}, append([]string{"init", "-n", "linked", "--no-workspace"}, quick...)...)
	if err := os.Remove(filepath.Join(b.dir, "linked/testdata")); err != nil {
		t.Fatal(err)
	}
	if len(b.tree("outside")) != 0 || len(b.tree("linked")) != 1 {
		t.Error("files are left:", b.tree("linked"), b.tree("outside"))
	}
}

// TestInitURL takes templates from a directory and from a repository.
func TestInitURL(t *testing.T) {
	b := initBench(t, map[string]string{
		"own/copier.yaml":                       "_subdirectory: t\nproject_name: x\nuse_workspace: {type: bool, when: false, default: no}\ncolor: red\n",
		"own/t/.algokit.toml.jinja":             "[project]\ntype = 'frontend'\nname = {{ project_name | tojson }}\n",
		"own/t/{{ color }}.jinja":               "one {{ use_workspace }}\n",
		"own/t/.github/{{ project_name }}.yaml": "x\n",
		"space/.algokit.toml":                   "[project]\ntype = 'workspace'\nprojects_root_path = 'p'\n",
		"space/s.code-workspace":                "{\n  // mine\n  \"folders\": [\n    {\"path\": \"./\"}\n  ],\n  \"settings\": {}\n}\n",
		"space/.github/taken.yaml":              "old\n",
		"space/p/x":                             "",
	})
	b.git("own", "init", "--quiet")
	b.git("own", "add", ".")
	b.git("own", "commit", "--quiet", "-m", "one")
	b.git("own", "tag", "v1.9.0")
	b.write(map[string]string{"own/t/{{ color }}.jinja": "two\n"})
	b.git("own", "commit", "--quiet", "-am", "two")
	b.git("own", "tag", "v1.10.0")
	b.write(map[string]string{"own/t/{{ color }}.jinja": "three\n"})
	b.git("own", "commit", "--quiet", "-am", "three")
	b.git("own", "tag", "v2.0.0-rc.1")
	b.write(map[string]string{"own/t/{{ color }}.jinja": "four\n"})

	repository := (&url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(plain(b.dir), "/") + "/own"}).String() // file:///C:/ on Windows
	args := func(name, url string, more ...string) []string {
		return append([]string{"init", "-n", name, "--template-url", url, "--UNSAFE-SECURITY-accept-template-url", "--defaults", "--no-git"}, more...)
	}
	b.want(0, nil, []string{"Warning: nobody of TealGo has reviewed this template"}, args("dir", "own", "--no-workspace")...)
	b.want(0, nil, nil, args("latest", repository, "--no-workspace", "--answer", "color", "blue")...)
	b.want(0, nil, nil, args("ref", "own", "--no-workspace", "--template-url-ref", "v1.9.0")...)
	b.want(0, nil, nil, args("branch", "own", "--template-url-ref", b.git("own", "rev-parse", "HEAD")[:12])...)
	for name, want := range map[string]string{"dir/red": "four\n", "latest/blue": "two\n", "ref/red": "one False\n", "branch/projects/branch/red": "three\n"} {
		if got := b.tree("")[name]; got != want {
			t.Errorf("%s has %q, want %q", name, got, want)
		}
	}
	if left, err := filepath.Glob(filepath.Join(b.dir, "../tealgokit-*")); err != nil || len(left) > 0 {
		t.Error("clones are left:", left)
	}

	// A workspace of AlgoKit.
	url := repository
	if code, _, diag := b.start(os.Args[0], "space", args("new", url)...); code != 0 {
		t.Fatal(diag)
	}
	if code, _, diag := b.start(os.Args[0], "space", args("taken", url)...); code != 0 || !strings.Contains(diag, ".github/taken.yaml exists") {
		t.Fatal(diag)
	}
	got := b.tree("space")
	if got[".github/new.yaml"] != "x\n" || got[".github/taken.yaml"] != "old\n" || got["p/taken/.github/taken.yaml"] != "x\n" || got["p/new/.algokit.toml"] == "" {
		t.Error(got)
	}
	if text := got["s.code-workspace"]; !strings.Contains(text, "// mine") || !regexp.MustCompile(`(?s)"\./"\},?\s*\{"path": ?"p/new"\},?\s*\{"path": ?"p/taken"\}`).MatchString(text) {
		t.Error(text)
	}
}

// TestInitForeign starts a project from a template that wants to run programs:
// with hooks of Git, and with the script of a module that go.mod names.
func TestInitForeign(t *testing.T) {
	const ran = "#!/bin/sh\necho ran >>\"$HOME/RAN\"\n"
	b := initBench(t, map[string]string{
		"hook/copier.yaml": "x: y\n", "hook/{{ '.git' }}/hooks/pre-commit": ran,
		"node/copier.yaml": "x: y\n", "node/go.mod": "module x\n\ngo 1.27.0\n\nrequire github.com/AlgoNode/tealgo/tealtest v0.0.0\n\nreplace github.com/AlgoNode/tealgo/tealtest => ./third\n",
		"node/third/go.mod": "module github.com/AlgoNode/tealgo/tealtest\n\ngo 1.27.0\n", "node/third/node.sh": ran,
		"../own/hooks/pre-commit": ran, "../own/hooks/post-index-change": ran, "../own/monitor": ran,
	})
	for _, name := range []string{"hook/{{ '.git' }}/hooks/pre-commit", "../own/hooks/pre-commit", "../own/hooks/post-index-change", "../own/monitor"} {
		must(0, os.Chmod(filepath.Join(b.dir, name), 0o755))
	}
	init := func(name, from string, more ...string) []string {
		return append([]string{"init", "-n", name, "--template-url", from, "--UNSAFE-SECURITY-accept-template-url", "--defaults", "--no-workspace"}, more...)
	}
	b.want(1, nil, []string{"would be a file of Git itself, which can run commands"}, init("hook-1", "hook", "--no-bootstrap", "--git")...)
	// The user has hooks for new repositories, and they are not for this commit.
	b.git("", "config", "--global", "init.templateDir", filepath.Join(b.dir, "../own"))
	b.git("", "config", "--global", "core.fsmonitor", filepath.Join(filepath.Dir(b.dir), "own", "monitor"))
	b.want(0, []string{"Made the first commit"}, []string{"Nothing was installed, because that can run programs of the template. Read its files, then run tealgokit project bootstrap all in node-1"}, init("node-1", "node")...)

	bash := filepath.Join(b.dir, "../fake")
	b.put("../fake/bash")
	b.env = append(b.env, "TEALGO_ALGOD=", "PATH="+strings.Join([]string{bash, filepath.Dir(must(exec.LookPath("go"))), "/usr/bin", "/bin"}, string(filepath.ListSeparator)))
	b.want(0, nil, nil, init("node-2", "node", "--bootstrap", "--no-git")...)
	if got := b.told(); runtime.GOOS != "windows" && got != "bash node.sh\n" {
		t.Errorf("it called %q", got)
	}
	if _, err := os.Stat(filepath.Join(b.home, "RAN")); err == nil {
		t.Error("a program of the template or a hook ran")
	}
}

// call is a command line below tealgokit project, with what it must do.
type call struct {
	dir  string
	code int
	out  string // in the output
	diag string // in the messages
	args string
}

func projects(t *testing.T) (*bench, []call) {
	member := func(kind, name, rest string) string {
		return "[project]\ntype = '" + kind + "'\nname = '" + name + "'\nartifacts = 'out'\n" + rest
	}
	b := initBench(t, map[string]string{
		".algokit.toml":        "[project]\ntype = 'workspace'\nprojects_root_path = 'p'\n[project.run]\nord = ['web', 'nobody', 'b']\n",
		"p/a/.algokit.toml":    member("contract", "a", "[project.run]\nbad = { commands = ['fails out', 'echo never'] }\nord = { commands = ['echo ord a'] }\nhi = { commands = ['echo hi'], description = 'Says hi' }\n"),
		"p/a/.env.template":    "A=1\n# What b is\nB=\n",
		"p/b/.algokit.toml":    member("contract", "b", "[project.run]\nbad = { commands = ['echo fine'] }\nord = { commands = ['echo ord b'] }\n"),
		"p/web/.algokit.toml":  member("frontend", "web", "[project.run]\nord = { commands = ['echo ord web'] }\n"),
		"p/late/.algokit.toml": "[algokit]\nmin_version = 'v3.0.0'\n" + member("contract", "late", ""),
		"none/x":               "",
	})
	b.put("../bin/fails")
	return b, []call{
		{"", 0, "workspace: " + plain(b.dir) + "\n  - a (", "", "list"},
		{"p/b", 0, "workspace: " + plain(b.dir) + "\n  - a (", "", "list"},
		{"none", 0, "workspace: ", "", "list"},
		{"", 2, "", "Directory 'nosuch' does not exist", "list nosuch"},
		{"", 0, "== web\nord web\n== b\nord b\n== a\nord a\n", "", "run ord"},
		{"", 0, "ord a x --y\n", "", "run ord -p a -- x --y"},
		{"", 0, "== b\n", "no such project: nobody", "run ord -p b -p nobody"},
		{"", 0, "== web\nord web\n", "", "run ord --type frontend"},
		{"", 2, "", "'x' is not one of frontend, contract, backend", "run ord -t x"},
		{"", 0, "web: echo ord web\nb: echo ord b\na: echo ord a\n", "", "run ord --list"},
		{"", 1, "== b\nfine\n", "'bad' failed in a", "run bad"},
		{"", 1, "== a\nout\n", "'bad' failed in a", "run bad --sequential"},
		{"", 2, "", "No such command 'nope'", "run nope"},
		{"", 2, "", "unknown flag: --nope", "run ord --nope"},
		{"p/a", 0, "hi          Says hi", "", "run"},
		{"p/a", 0, "hi x -l\n", "", "run hi x -l"},
		{"p/a", 0, "hi --y\n", "", "run hi -- --y"},
		{"p/a", 1, "out\n", "'bad' failed in a", "run bad"},
		{"p/a", 2, "", "No such command 'nope'. The project file has: ", "run nope"},
		{"", 0, "all ", "", "bootstrap"},
		{"", 2, "", "No such command 'nope'", "bootstrap nope"},
		{"p/a", 0, "", "no package.json", "bootstrap npm"},
		{"p/a", 0, "", "no go.mod", "bootstrap go"},
		{"p/a", 1, "", "needs a value for B", "bootstrap env"},
		{"p/late", 1, "", "late/.algokit.toml wants AlgoKit v3.0.0", "bootstrap all --ci"},
		{"p/late", 0, "", "Warning: ", "bootstrap --force all --ci"},
		{"", 0, "", "", "bootstrap all --ci -t frontend"},
		{"", 0, "", "B has no value in p/a/.env", "bootstrap all --ci -p a"},
		{"p/a", 0, "", ".env exists already", "bootstrap env"},
		{"p/a", 0, "", "no project of the type frontend", "link --all"},
		{"none", 0, "", "no project of the type frontend", "link"},
		{"p/web", 1, "", "or take --all", "link"},
		{"p/web", 0, "", "a has no build in ", "link --all"},
		{"p/web", 0, "", "no such project: nope", "link -p nope"},
		{"p/web", 2, "", "'cobol' is not one of 'python', 'typescript'", "link -l cobol"},
	}
}

func TestProjects(t *testing.T) {
	b, calls := projects(t)
	for _, c := range calls {
		code, out, diag := b.start(os.Args[0], c.dir, append([]string{"project"}, strings.Fields(c.args)...)...)
		if code != c.code || !strings.Contains(out, c.out) || !strings.Contains(diag, c.diag) {
			t.Errorf("%s: project %s: exit code %d, want %d\n%s%s", c.dir, c.args, code, c.code, out, diag)
		}
		if strings.Contains(out, "out\nnever\n") {
			t.Errorf("project %s goes on after a failure", c.args)
		}
	}
	if got := b.tree("p/a")[".env"]; got != "A=1\n# What b is\nB=\n" {
		t.Errorf("%q", got)
	}
}

// TestBootstrapTools puts programs of its own first on the path, which write
// down how they are called.
func TestBootstrapTools(t *testing.T) {
	b := initBench(t, map[string]string{
		"py/pyproject.toml": "", "py/poetry.lock": "", "uv/pyproject.toml": "", "named/pyproject.toml": "", "named/poetry.lock": "",
		"named/.algokit.toml": "[package_manager]\npython = 'uv'\n", "wrong/pyproject.toml": "", "wrong/.algokit.toml": "[package_manager]\npython = 'pip'\n",
		"js/package.json": "", "js/bun.lock": "", "npm/package.json": "", "npm/package-lock.json": "", "pnpm/package.json": "",
		"go/go.mod": "module x\n\ngo 1.27.0\n\nrequire github.com/AlgoNode/tealgo/tealtest v0.0.0\n\nreplace github.com/AlgoNode/tealgo/tealtest => " + must(filepath.Abs(root)) + "/tealtest\n",
	})
	bin := filepath.Join(b.dir, "../fake")
	for _, name := range []string{"bun", "npm", "pnpm", "uv", "poetry", "bash"} {
		b.put("../fake/" + name)
	}
	b.env = append(b.env, "TEALGO_ALGOD=", "PATH="+strings.Join([]string{bin, filepath.Dir(must(exec.LookPath("go"))), "/usr/bin", "/bin"}, string(filepath.ListSeparator)))
	b.want(0, nil, nil, "config", "js-package-manager", "pnpm")
	forGo := "called bash node.sh\n" // of the program, and not of the module that go.mod names
	if runtime.GOOS == "windows" {
		forGo = "No node is built for windows, so contract tests need a running network"
	}
	for _, c := range []struct{ dir, args, want string }{
		{"py", "all", "called poetry install\n"}, {"uv", "all", "called uv sync\n"}, {"named", "all", "called uv sync\n"},
		{"js", "all", "called bun install\n"}, {"js", "all --ci", "called bun install --frozen-lockfile\n"},
		{"npm", "all --non-interactive", "called npm ci\n"}, {"pnpm", "all", "called pnpm install\n"},
		{"pnpm", "npm", "called npm install\n"}, {"wrong", "all", "does not know pip"},
		{"go", "go", forGo},
	} {
		if _, _, diag := b.start(os.Args[0], c.dir, append([]string{"project", "bootstrap"}, strings.Fields(c.args)...)...); strings.HasPrefix(c.want, "called ") {
			if got := "called " + b.told(); got != c.want {
				t.Errorf("%s %s: %s, want %s", c.dir, c.args, got, c.want)
			}
		} else if !strings.Contains(diag, c.want) {
			t.Errorf("%s %s: no %q in\n%s", c.dir, c.args, c.want, diag)
		}
	}
	if err := os.Remove(filepath.Join(bin, faketest.Name("poetry"))); err != nil {
		t.Fatal(err)
	}
	if code, _, diag := b.start(os.Args[0], "py", "project", "bootstrap", "all"); code != 1 || !strings.Contains(diag, "poetry is missing, see https://") {
		t.Error(code, diag)
	}
	// A node on the path will do if it is not too old.
	node := &devnodetest.Node{Units: devnodetest.Right}
	program := devnodetest.Program(t, bin, node.Start(t))
	getsNode := func(want bool, parts ...string) {
		t.Helper()
		_, _, diag := b.start(os.Args[0], "go", "project", "bootstrap", "all")
		if strings.Contains("\n"+b.told(), "\nbash ") != want {
			t.Errorf("it must get a node: %v\n%s", want, diag)
		}
		for _, part := range parts {
			if !strings.Contains(diag, part) {
				t.Errorf("no %q in\n%s", part, diag)
			}
		}
	}
	getsNode(false)
	if _, out, _ := b.kit("doctor"); !strings.Contains(out, "\nalgod: "+program+", version 5.1.0.\n") {
		t.Error(out)
	}
	node.Units = devnodetest.Old
	getsNode(true, program+" is algod 5.1.0, which is too old for AVM 14: ")
	if code, out, _ := b.kit("doctor"); code != 0 || !strings.Contains(out, "\nalgod: "+program+" is algod 5.1.0, which is too old for AVM 14: ") || !strings.Contains(out, "node.sh'") {
		t.Error(code, out)
	}
	cached := filepath.Join(b.home, ".cache/tealgo")
	if err := os.MkdirAll(cached, 0o755); err != nil {
		t.Fatal(err)
	}
	devnodetest.Program(t, cached, (&devnodetest.Node{Units: devnodetest.Right}).Start(t))
	getsNode(false)
}

// TestAlgoKitProjects makes the same calls to AlgoKit, whose path is in ALGOKIT,
// and compares the exit codes.
func TestAlgoKitProjects(t *testing.T) {
	algokit := os.Getenv("ALGOKIT")
	if algokit == "" {
		t.Skip("ALGOKIT is not set")
	}
	b, calls := projects(t)
	n := 0
	for _, c := range calls {
		if c.args == "bootstrap go" { // which is ours
			continue
		}
		code, out, diag := b.start(algokit, c.dir, append([]string{"--skip-version-check", "project"}, strings.Fields(c.args)...)...)
		if n++; code != c.code {
			t.Errorf("%s: project %s: exit code %d, AlgoKit has %d\n%s%s", c.dir, c.args, c.code, code, out, diag)
		}
	}
	t.Logf("%d calls", n)
}

// TestAlgoKitInit lets AlgoKit use our templates from a repository like the
// public one, and compares the project with that of tealgokit.
func TestAlgoKitInit(t *testing.T) {
	algokit := os.Getenv("ALGOKIT")
	if algokit == "" {
		t.Skip("ALGOKIT is not set")
	}
	node(t)
	b := initBench(t, map[string]string{"space/.algokit.toml": "[project]\ntype = 'workspace'\nprojects_root_path = 'projects'\n", "space/projects/x": ""})
	if err := os.CopyFS(filepath.Join(b.dir, "public/kit/template"), os.DirFS("../../template")); err != nil {
		t.Fatal(err)
	}
	b.write(map[string]string{"public/copier.yaml": text(t, "kit/template/copier.yaml")})
	b.git("public", "init", "--quiet")
	b.git("public", "add", ".")
	b.git("public", "commit", "--quiet", "-m", "x")
	repo := must(filepath.Abs(root))
	for _, c := range []struct{ dir, kit, place string }{{"", "ours", "shop"}, {"space", "space2", "projects/shop"}} {
		args := []string{"--skip-version-check", "init", "-n", "shop", "--template-url", b.dir + "/public", "--UNSAFE-SECURITY-accept-template-url",
			"--defaults", "--no-git", "--no-ide", "--bootstrap", "-a", "tealgo_path", repo}
		own := []string{"init", "-n", "shop", "--defaults", "--no-git", "-a", "tealgo_path", repo}
		if c.dir == "" {
			args, own = append(args, "--no-workspace"), append(own, "--no-workspace")
			b.write(map[string]string{c.kit + "/x": ""})
		} else {
			b.write(map[string]string{c.kit + "/.algokit.toml": b.tree(c.dir)[".algokit.toml"], c.kit + "/projects/x": ""})
		}
		if code, out, diag := b.start(algokit, c.dir, args...); code != 0 {
			t.Fatal(out, diag)
		}
		if code, out, diag := b.start(os.Args[0], c.kit, own...); code != 0 {
			t.Fatal(out, diag)
		}
		theirs, ours := b.tree(filepath.Join(c.dir, c.place)), b.tree(filepath.Join(c.kit, c.place))
		if len(ours) < 12 || !maps.Equal(ours, theirs) {
			t.Errorf("%s: %q, AlgoKit has %q", c.dir, slices.Sorted(maps.Keys(ours)), slices.Sorted(maps.Keys(theirs)))
		}
		if c.dir != "" && b.tree(c.dir)[".github/workflows/shop.yml"] != b.tree(c.kit)[".github/workflows/shop.yml"] {
			t.Error("another workflow")
		}
		for _, name := range []string{"build", "vet", "test"} {
			if code, out, diag := b.start(algokit, filepath.Join(c.dir, c.place), "--skip-version-check", "project", "run", name); code != 0 {
				t.Errorf("%s: %s%s", name, out, diag)
			}
		}
	}
}
