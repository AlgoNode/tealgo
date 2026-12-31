package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
)

func TestOfflineTypography(t *testing.T) {
	css := []byte(style + themeStyle)
	if bytes.Contains(css, []byte("@import")) || bytes.Contains(css, []byte("url(")) {
		t.Fatal("the offline stylesheet must be self-contained")
	}
	for _, rule := range regexp.MustCompile(`\bfont(?:-size|-family)?:[^;}]+`).FindAll(css, -1) {
		if !bytes.Contains(rule, []byte("var(--")) && !strings.HasSuffix(strings.TrimSpace(string(rule)), ": inherit") {
			t.Errorf("use the shared type scale and fonts: %s", rule)
		}
	}
}

func TestSourceHighlight(t *testing.T) {
	test := func(source string) {
		t.Helper()
		var text strings.Builder
		for _, part := range highlight(source) {
			text.WriteString(part.Text)
		}
		if text.String() != source {
			t.Fatal("highlighting changed the source")
		}
	}
	examples, err := catalog()
	if err != nil {
		t.Fatal(err)
	}
	for _, ex := range examples {
		test(ex.Source)
	}
	test("//tealgo:app\npackage test\nfunc Broken(\t// <b>π</b>\n\n")
	test("/* a\r\nmultiline comment */\nvar α = `x\r\ny`")
	test("func F(){ return \"unfinished")
	if parts := highlight("//tealgo:app"); len(parts) != 1 || parts[0].Kind != "directive" {
		t.Fatal("missing directive color")
	}
}

// Compare the playground's in-memory module against a build from disk, including
// the factory's embedded program. A new measured method must be visible too.
func TestGoldenPlayground(t *testing.T) {
	examples, err := catalog()
	if err != nil || len(examples) != 18 {
		t.Fatalf("want 18 examples, got %d: %v", len(examples), err)
	}
	total := 0
	for id, ex := range examples {
		total += len(ex.Profile)
		t.Run(id, func(t *testing.T) {
			file := filepath.Join("../..", prefix, "testdata", id+".go")
			source, err := os.ReadFile(file)
			if err != nil || string(source) != ex.Source {
				t.Fatalf("source mismatch: %v", err)
			}
			want, err := compiler.BuildWith(file, source, compiler.Options{AVM: 14, Module: compiler.ModuleOf(file)})
			if err != nil {
				t.Fatal(err)
			}
			got := compile(id, ex.Source)
			if got.Error != "" {
				t.Fatal(got.Error)
			}
			if got.Approval != string(want.Files["approval.teal"]) || got.Clear != string(want.Files["clear.teal"]) || !bytes.Equal(got.Manifest, want.Files["manifest.json"]) {
				t.Fatal("playground disagrees with native build")
			}
			var manifest struct {
				Routes []struct {
					Signature string
					Resources struct{ Cost json.RawMessage }
				}
			}
			if err := json.Unmarshal(got.Manifest, &manifest); err != nil {
				t.Fatal(err)
			}
			if len(manifest.Routes) != len(ex.Profile) {
				t.Fatal("missing method or measurement")
			}
			seen := map[string]bool{}
			for _, route := range manifest.Routes {
				method, _, _ := strings.Cut(route.Signature, "(")
				m := ex.Profile[method]
				if seen[method] || m.Units <= 0 || m.Budget < m.Units || m.Fee <= 0 || len(route.Resources.Cost) == 0 {
					t.Errorf("missing or ambiguous cost for %s: %+v", method, m)
				}
				seen[method] = true
			}
		})
	}
	if total != 52 {
		t.Errorf("want 52 signed measurements, got %d", total)
	}
}

func TestEdit(t *testing.T) {
	const id = "beginner/counter"
	examples, err := catalog()
	if err != nil {
		t.Fatal(err)
	}
	src := examples[id].Source
	original := compile(id, src)
	if original.Error != "" {
		t.Fatal(original.Error)
	}
	m := examples[id].Profile["increment"]
	if m.Units != 49 || m.Budget != 700 || m.Fee != 1000 {
		t.Fatal(m)
	}
	changed := compile(id, strings.Replace(src, "count++", "count += expected", 1))
	if changed.Error != "" || original.Approval == changed.Approval || original.Clear != changed.Clear {
		t.Fatalf("expected a change to approval only: %s", changed.Error)
	}
	cost := func(r result) int {
		var manifest struct {
			Routes []struct {
				Signature string
				Resources struct{ Cost int }
			}
		}
		if err := json.Unmarshal(r.Manifest, &manifest); err != nil {
			t.Fatal(err)
		}
		for _, route := range manifest.Routes {
			if strings.HasPrefix(route.Signature, "increment(") {
				return route.Resources.Cost
			}
		}
		t.Fatal("missing increment")
		return 0
	}
	if a, b := cost(original), cost(changed); a != 49 || b != 50 {
		t.Errorf("update counter exercise: got %d -> %d", a, b)
	}
	bad := compile(id, src+"\nfunc broken(")
	if !strings.Contains(bad.Error, "counter.go:") || bad.Approval != "" || bad.Clear != "" || bad.Manifest != nil {
		t.Fatal("an invalid edit should give a diagnostic alone")
	}
}
