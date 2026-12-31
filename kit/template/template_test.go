package template

import (
	"bytes"
	"flag"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const repo = "../../"

var update = flag.Bool("update", false, "write the copies")

func read(t *testing.T, names ...string) string {
	t.Helper()
	for _, name := range names {
		if data, err := os.ReadFile(repo + name); err == nil {
			return string(data)
		}
	}
	t.Fatalf("there is no %q", names)
	return ""
}

func cut(t *testing.T, text, from, to string) string {
	t.Helper()
	_, text, ok := strings.Cut(text, from)
	if to != "" {
		at := strings.Index(text, to)
		if ok = ok && at >= 0; ok {
			text = text[:at]
		}
	}
	if !ok {
		t.Fatalf("no text from %q to %q", from, to)
	}
	return from + text
}

// copies makes the files of the templates that have their source elsewhere.
func copies(t *testing.T) map[string]string {
	made := map[string]string{
		"contract/testdata/savings.go":   read(t, "starter/testdata/savings.go"),
		"contract/savings_test.go.jinja": read(t, "starter/savings_test.go"),
		"contract/go.sum":                read(t, "starter/go.sum"),
	}
	// VS Code and Claude Code read only the settings of the directory that is open.
	for _, name := range []string{".vscode/settings.json", ".vscode/extensions.json", ".claude/settings.local.json.jinja"} {
		made["workspace/"+name] = read(t, "kit/template/contract/"+name)
	}
	// The only place with the path of the clone that the project needs.
	module := read(t, "starter/go.mod")
	replaced := cut(t, module, "replace (", "")
	module = strings.TrimSuffix(module, replaced)
	for name, dir := range map[string]string{"tealgo": "tealgo_path", "tealgo/tealtest": `(tealgo_path ~ "/tealtest")`} {
		line := regexp.MustCompile(`(github\.com/AlgoNode/` + name + `) => .*`)
		if !line.MatchString(replaced) {
			t.Fatalf("starter/go.mod does not replace %s", name)
		}
		replaced = line.ReplaceAllString(replaced, "$1 => {{ "+dir+" | tojson }}")
	}
	made["contract/go.mod.jinja"] = module + "// Your clone of TealGo. For a fixed version see \"The module\" in its docs/CLIENTS.md.\n" + replaced

	// The rules for coding agents, with links that lead into the clone.
	page := read(t, "release/public/tree/AGENTS.md", "AGENTS.md")
	loop := strings.ReplaceAll(cut(t, page, "1. **Build.**", "\n## A complete contract"), "`-avm 13`", "`--target-avm-version 13`")
	rules := loop + cut(t, page, "\n## Not as in Go", "")
	// Code comes first, so that Narrow[uint8](x) is no link.
	rules = regexp.MustCompile("`[^`]*`"+`|\[([^\]]+)\]\(([^)#][^)]*)\)`).ReplaceAllStringFunc(rules, func(m string) string {
		if m[0] == '`' {
			return m
		}
		label, to, _ := strings.Cut(m[1:len(m)-1], "](")
		name, _, _ := strings.Cut(to, "#")
		if _, err := os.Stat(repo + name); err != nil {
			t.Errorf("AGENTS.md: %v", err)
		}
		if label == path.Base(name) {
			return "`$REPO/" + to + "`"
		}
		return label + " (`$REPO/" + to + "`)"
	})
	head, err := os.ReadFile("agents.md")
	if err != nil {
		t.Fatal(err)
	}
	made["contract/AGENTS.md"] = string(head) + rules
	return made
}

// TestCopies compares the copies with their sources. go generate writes them.
func TestCopies(t *testing.T) {
	for name, text := range copies(t) {
		if *update {
			if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.FromSlash(name), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if data, err := os.ReadFile(name); err != nil || !bytes.Equal(data, []byte(text)) {
			t.Errorf("kit/template/%s is old. Run go generate ./template in kit (%v)", name, err)
		}
		if strings.HasSuffix(name, ".go.jinja") && regexp.MustCompile(`\{[{%#]`).MatchString(text) {
			t.Errorf("%s has code that is Jinja too", name)
		}
	}
}
