package front

import (
	"testing"

	"golang.org/x/mod/semver"
)

// TestReleased compares the form of a version with golang.org/x/mod.
func TestReleased(t *testing.T) {
	for _, v := range []string{"v0.0.0", "v1.2.3", "v10.20.30", "v1.2.3-rc.1", "v1.2.3-0", "v1.2.3-0a.x-y.10", "v1.2.3--", "v0.0.0-20261231235959-0123456789ab",
		"", "v", "1.2.3", "v1", "v1.2", "v1.2.3.4", "v01.2.3", "v1.02.3", "v1.2.03", "v1.2.3-", "v1.2.3-01", "v1.2.3-a..b", "v1.2.3-rc.01", "v1.2.3-ä", "v1.2.3+x", "v1.2.3-rc+x", "v1.2.3+incompatible", "v1.2.3\n", "latest", "--upload-pack"} {
		if want := semver.Canonical(v) == v && v != "" && semver.Build(v) == ""; released.MatchString(v) != want {
			t.Errorf("%q: %v, not %v", v, !want, want)
		}
	}
}
