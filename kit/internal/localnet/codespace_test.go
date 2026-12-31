package localnet

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/AlgoNode/tealgo/kit/internal/faketest"
)

// testHub has the fake gh of TestMain, with these answers, and no long pauses.
func testHub(t *testing.T, answers map[string]string) (*Hub, *bytes.Buffer) {
	dir := t.TempDir()
	faketest.Put(t, filepath.Join(dir, "gh"))
	for name, text := range answers {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	t.Setenv("FAKE", dir)
	diag := &bytes.Buffer{}
	return &Hub{Err: diag, Debug: func(string, ...any) {}, Every: time.Millisecond, Patience: patience}, diag
}

// patience is longer on Windows, where a program starts slowly.
var patience = map[bool]time.Duration{true: 2 * time.Second, false: 200 * time.Millisecond}[runtime.GOOS == "windows"]

func TestCodespacePatience(t *testing.T) {
	h, diag := testHub(t, map[string]string{"create": "x-7", "list": `[{"name": "x-7", "displayName": "x", "state": "Provisioning"}]`})
	id, err := h.Create(t.Context(), "x", "o/r", Machines[0], time.Hour)
	if id != "x-7" || err == nil || !strings.Contains(err.Error(), "x-7 is not ready after "+patience.String()+", its state is Provisioning") {
		t.Error(id, err)
	}
	if n := strings.Count(diag.String(), "is not ready yet"); n != 1 {
		t.Errorf("a state is told %d times: %s", n, diag)
	}
}

func TestCodespaceConnections(t *testing.T) {
	h, _ := testHub(t, map[string]string{"list": `[{"name": "x-7", "state": "Available"}]`, "error": "broken"})
	calls := func(what string) int {
		text, err := os.ReadFile(filepath.Join(os.Getenv("FAKE"), "calls"))
		if err != nil {
			t.Fatal(err)
		}
		return strings.Count(string(text), what)
	}
	err := h.Forward(t.Context(), "x-7", []int{1, 2, 3}, func() { t.Error("it was never ready") })
	if err == nil || !strings.Contains(err.Error(), "the connection to the ports of x-7 broke 6 times") || calls("ports") != repairs {
		t.Error(calls("ports"), err)
	}
	if err := h.Up(t.Context(), "x-7"); err == nil || !strings.Contains(err.Error(), "no connection to the Codespace x-7") || calls("ssh") != attempts {
		t.Error(calls("ssh"), err)
	}
	if _, err := h.Create(t.Context(), "y", "o/r", Machines[0], time.Hour); err == nil || err.Error() != "gh codespace create: broken" {
		t.Error(err)
	}
}

func TestCodespaceUnknown(t *testing.T) {
	h, _ := testHub(t, map[string]string{"error": "offline"})
	if _, err := h.Create(t.Context(), "y", "o/r", Machines[0], time.Hour); err == nil || !strings.Contains(err.Error(), "It is not known if there is a Codespace y now") {
		t.Error(err)
	}
}
