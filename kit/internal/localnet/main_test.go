package localnet

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/AlgoNode/tealgo/kit/internal/faketest"
)

// TestMain makes the test program the gh of testHub. It writes down the second
// word of each call, and the files in FAKE have its answers: that of the word, or
// the error of the others.
func TestMain(m *testing.M) {
	faketest.Programs["gh"] = func(args []string) int {
		file := func(name string) string { return filepath.Join(os.Getenv("FAKE"), name) }
		calls, err := os.OpenFile(file("calls"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err == nil {
			_, err = fmt.Fprintln(calls, args[1])
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		defer calls.Close()
		if text, err := os.ReadFile(file(args[1])); err == nil {
			os.Stdout.Write(text)
			return 0
		}
		text, err := os.ReadFile(file("error"))
		if err != nil {
			return 0
		}
		os.Stderr.Write(text)
		return 1
	}
	faketest.Main()
	os.Exit(m.Run())
}
