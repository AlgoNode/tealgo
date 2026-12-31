package tealtest

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
)

// download is the variable that says off if a test must not get a node.
const download = "TEALGO_DOWNLOAD"

//go:embed node.sh
var nodeScript string

// fetch gets the pinned node with node.sh, which checks its digest, into the
// directory where devnode.Find looks. Of several test programs one gets it and
// the others wait.
func fetch() (program string, err error) {
	if os.Getenv(download) == "off" {
		return "", errors.New(download + " is off")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, ".cache", "tealgo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	unlock, err := lock(filepath.Join(dir, "lock"))
	if err != nil {
		return "", err
	}
	defer unlock()
	var log bytes.Buffer
	cmd := exec.Command("bash", "-c", nodeScript, "node.sh", dir)
	cmd.Stderr = io.MultiWriter(os.Stderr, &log)
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("node.sh: %w\n%s", err, log.String())
	}
	return filepath.Join(dir, "algod"), nil
}
