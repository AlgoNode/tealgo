package command

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

// TestNoNode is about Windows, where the script of tealtest has no node to get.
func TestNoNode(t *testing.T) {
	for system, want := range map[string]string{"linux": "", "darwin": "", "windows": "TEALGO_LOCALNET=http://localhost:4001"} {
		if got := noNode(system); !strings.Contains(got, want) || want == "" && got != "" {
			t.Errorf("%s: %q", system, got)
		}
	}
}

// TestNodeScript compares the script in the program with the one of tealtest.
func TestNodeScript(t *testing.T) {
	const from = "../../../tealtest/node.sh"
	text, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	if *update {
		if err := os.WriteFile("node.sh", text, 0o600); err != nil {
			t.Fatal(err)
		}
	} else if !bytes.Equal(text, nodeScript) {
		t.Errorf("node.sh differs from %s. Copy it with -update", from)
	}
}
