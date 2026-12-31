// Package golden checks the public TealGo compatibility corpus without a node.
// The matching signed application scenarios live in tealtest/golden.
package golden

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"go/scanner"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
)

// A candidate always goes to a new directory. Running the normal test cannot
// bless a compiler change, even if a fixture was accidentally removed.
var candidate = flag.String("golden-specs", "", "write candidate interfaces into a new directory for review")

// released is the digest of the sources and interfaces of TealGo 0.9. Without it
// an edit of a source together with its interface would hide a change.
// Comments are no part of it, so that an explanation can get better.
const released = "ae3dc1a7d2e675af12feaef9af317043c0cede3520f00d7099767af4a70a497d"

// TestReleased needs the code of the 36 files as it was in the release. A later
// compiler has to pass with it. Renew the digest only for a change that the
// changelog explains, see "What stays" in docs/TealGo.md.
func TestReleased(t *testing.T) {
	var files []string
	for _, pattern := range []string{"interfaces/*.json", "testdata/*/*.go"} {
		found, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, found...)
	}
	h := sha256.New()
	for _, file := range files {
		data := read(t, file)
		if strings.HasSuffix(file, ".go") {
			data = code(t, data)
		}
		fmt.Fprintf(h, "%s %x\n", filepath.ToSlash(file), sha256.Sum256(data))
	}
	if got := fmt.Sprintf("%x", h.Sum(nil)); len(files) != 36 || got != released {
		t.Errorf("a source or interface of TealGo 0.9 was edited, added or removed, bring it back with git (%d files, digest %s)", len(files), got)
	}
}

// code returns the tokens of a source, with the directives of TealGo and without
// all other comments.
func code(t *testing.T, src []byte) []byte {
	t.Helper()
	fset := token.NewFileSet()
	var s scanner.Scanner
	s.Init(fset.AddFile("", -1, len(src)), src, func(at token.Position, msg string) { t.Fatal(at, msg) }, scanner.ScanComments)
	var out bytes.Buffer
	for {
		_, tok, text := s.Scan()
		switch {
		case tok == token.EOF:
			return out.Bytes()
		case tok == token.COMMENT && !strings.HasPrefix(text, "//tealgo:"):
		case tok == token.SEMICOLON:
			fmt.Fprintln(&out, tok) // written or at the end of a line
		default:
			fmt.Fprintln(&out, tok, strings.TrimSpace(text))
		}
	}
}

// TestCode changes a source in ways that the digest must see or leave out.
func TestCode(t *testing.T) {
	const src = "// Package p saves.\n//\n//tealgo:app global=1,0\npackage p\n\n//tealgo:method\nfunc F(n uint64) uint64 { return n + 1 } // one more\n"
	want := string(code(t, []byte(src)))
	for old, now := range map[string]string{"saves": "keeps money", "one more": "the next", "\n\n": "\n\n\n"} {
		if got := string(code(t, []byte(strings.Replace(src, old, now, 1)))); got != want {
			t.Errorf("%q in place of %q changes the code to %s", now, old, got)
		}
	}
	for old, now := range map[string]string{"global=1,0": "global=1,1", "//tealgo:method\n": "", "n + 1": "n + 2", "tealgo:method": "tealgo:readonly", "F(": "G("} {
		if string(code(t, []byte(strings.Replace(src, old, now, 1)))) == want {
			t.Errorf("%q in place of %q goes unseen", now, old)
		}
	}
}

func TestCompatibility(t *testing.T) {
	if *candidate != "" {
		if err := os.Mkdir(*candidate, 0755); err != nil {
			t.Fatal(err)
		}
	}
	files, err := filepath.Glob("testdata/*/*.go")
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, file := range files {
		level := filepath.Base(filepath.Dir(file))
		counts[level]++
		name := strings.TrimSuffix(filepath.Base(file), ".go")
		t.Run(level+"/"+name, func(t *testing.T) {
			src := read(t, file)
			a, err := compiler.BuildWith(file, src, compiler.Options{AVM: 14, Module: compiler.ModuleOf(file)})
			if err != nil {
				t.Fatal(err)
			}
			for _, part := range []string{"approval.bin", "clear.bin"} {
				if b := a.Files[part]; len(b) == 0 || b[0] != 14 {
					t.Fatalf("missing AVM 14 %s", part)
				}
			}
			got := snapshot(t, src, a.Files)
			if *candidate != "" {
				if err := os.WriteFile(filepath.Join(*candidate, name+".json"), got, 0644); err != nil {
					t.Fatal(err)
				}
				return
			}
			file := filepath.Join("interfaces", name+".json")
			want := read(t, file)
			if !bytes.Equal(got, want) {
				t.Fatalf("compatibility change relative to %s, generate -golden-specs in a new directory and review the diff", file)
			}
		})
	}
	for _, level := range []string{"beginner", "intermediate", "advanced"} {
		if counts[level] != 6 {
			t.Errorf("%s has %d contracts, want 6", level, counts[level])
		}
	}
	specs, err := filepath.Glob("interfaces/*.json")
	if err != nil || len(files) != 18 || (*candidate == "" && len(specs) != len(files)) {
		t.Fatalf("expected 18 contracts and matching interfaces, got %d and %d: %v", len(files), len(specs), err)
	}
}

func read(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// Keep the client-facing parts of ARC-56 and the raw storage layout, without the
// descriptions, which are comments of the source. Compiler versions, source maps, instruction positions and binary digests may change.
func snapshot(t *testing.T, src []byte, files map[string][]byte) []byte {
	t.Helper()
	var spec, manifest map[string]any
	for name, target := range map[string]*map[string]any{"contract.arc56.json": &spec, "manifest.json": &manifest} {
		if err := json.Unmarshal(files[name], target); err != nil {
			t.Fatal(name, err)
		}
	}
	out := map[string]any{"sourceSHA256": fmt.Sprintf("%x", sha256.Sum256(code(t, src)))}
	for _, key := range []string{"name", "bareActions", "methods", "state", "structs", "events"} {
		if _, ok := spec[key]; !ok {
			t.Fatalf("missing ARC-56 %s", key)
		}
		out[key] = spec[key]
	}
	for _, key := range []string{"slots", "extraPages"} {
		if _, ok := manifest[key]; !ok {
			t.Fatalf("missing manifest %s", key)
		}
		out[key] = manifest[key]
	}
	silent(out)
	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return append(data, '\n')
}

// silent takes the descriptions out of an interface.
func silent(v any) {
	switch v := v.(type) {
	case map[string]any:
		if _, text := v["desc"].(string); text {
			delete(v, "desc")
		}
		for _, x := range v {
			silent(x)
		}
	case []any:
		for _, x := range v {
			silent(x)
		}
	}
}
