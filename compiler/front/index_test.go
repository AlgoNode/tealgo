package front

import (
	"maps"
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestIndexMatchesDocument(t *testing.T) {
	doc, err := os.ReadFile("../../docs/INTRINSICS.md")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, _ := strings.Cut(string(doc), "## Signatures\n")
	table, _, ok := strings.Cut(rest, "\n## ")
	if !ok {
		t.Fatal("missing section")
	}
	seen := map[string]bool{}
	for _, row := range regexp.MustCompile("(?m)^\\| `([^`]+)` \\|").FindAllStringSubmatch(table, -1) {
		for _, name := range strings.Fields(row[1]) {
			if seen[name] || !builtinIndex[name] {
				t.Errorf("%s is duplicated or not in the index", name)
			}
			seen[name] = true
		}
	}
	if len(seen) != len(builtinIndex) || len(seen) != 190 {
		t.Fatalf("%d documented, %d indexed", len(seen), len(builtinIndex))
	}
}

// The page lists every name that no source can declare, and no other.
func TestReservedNamesMatchDocument(t *testing.T) {
	page, err := os.ReadFile("../../docs/TealGo.md")
	if err != nil {
		t.Fatal(err)
	}
	_, line, _ := strings.Cut(string(page), "- These names cannot be declared: ")
	line, _, _ = strings.Cut(line, ". A field of a record")
	listed := map[string]bool{}
	for i, part := range strings.Split(line, "`") {
		for _, name := range strings.Fields(part) {
			if i%2 == 1 {
				listed[name] = true
			}
		}
	}
	all := maps.Clone(closed)
	maps.Copy(all, typeNames)
	if len(all) != 41 || !maps.Equal(all, listed) {
		t.Errorf("%d names are reserved, the page lists %d:\n%v\n%v", len(all), len(listed), all, listed)
	}
}
