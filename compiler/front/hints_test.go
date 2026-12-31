package front

import (
	"maps"
	"regexp"
	"slices"
	"testing"
)

// The tables only name built-in functions that exist.
func TestHintsNameFunctions(t *testing.T) {
	call := regexp.MustCompile(`(?:^|[^.\w])([A-Z]\w*)[\[(]`)
	for _, text := range slices.Concat(slices.Collect(maps.Values(instead)), slices.Collect(maps.Values(otherwise))) {
		for _, found := range call.FindAllStringSubmatch(text, -1) {
			if !builtinIndex[found[1]] {
				t.Errorf("%s does not exist: %s", found[1], text)
			}
		}
	}
	for name := range instead {
		if builtinIndex[name] {
			t.Errorf("%s exists and needs no hint", name)
		}
	}
}
