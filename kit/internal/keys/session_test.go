package keys_test

import (
	"fmt"
	"strings"
	"syscall"
	"testing"

	"github.com/zalando/go-keyring"

	"github.com/AlgoNode/tealgo/kit/internal/keys"
)

// TestSession has the errors of a key store. Only that of a session without one
// says what to do about it, and it is told by its number.
func TestSession(t *testing.T) {
	defer keyring.MockRestore()
	const over = "not over SSH (error 1312)"
	for number, want := range map[syscall.Errno]bool{1312: true, 1313: false} {
		keyring.MockInitWithError(fmt.Errorf("write: %w", number))
		if err := keys.System.Set("a", "b"); err == nil || strings.Contains(err.Error(), over) != want {
			t.Errorf("%d: %v", number, err)
		}
	}
}
