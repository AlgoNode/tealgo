//go:build goavm_m0

package logic

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	avm "github.com/algorand/go-algorand/data/transactions/logic"
)

// Loading a build compares both programs with the pinned assembler.
func TestM1Binaries(t *testing.T) {
	dirs, e := os.ReadDir(os.Getenv("M1_BUILD"))
	check(t, e)
	size, count := 0, 0
	for _, d := range dirs {
		if !d.IsDir() { // a note that this version refuses the source
			continue
		}
		if _, e := os.Stat(filepath.Join(os.Getenv("M1_BUILD"), d.Name(), "approval.bin")); e != nil {
			size, count = size+len(signed(t, d.Name()).pair.approval), count+1
			continue
		}
		count += 2
		c := built(t, d.Name())
		size += len(c.pair.approval) + len(c.clear)
	}
	t.Logf("%d programs, %d bytes equal to the pinned assembler", count, size)
}

// The corpus must reach every instruction and field that the node defines.
func TestM1Corpus(t *testing.T) {
	var list []struct {
		Name, Teal string
		Bin        []byte
	}
	data, e := os.ReadFile(filepath.Join(os.Getenv("M1_BUILD"), "..", fmt.Sprintf("corpus%d.json", version)))
	check(t, e)
	check(t, json.Unmarshal(data, &list))
	seen := map[string]bool{}
	size := 0
	for _, p := range list {
		// The programs are not meant to run, so their operand types are wrong.
		ops, e := avm.AssembleString(strings.Replace(p.Teal, "\n", "\n#pragma typetrack false\n", 1))
		if e != nil {
			t.Fatalf("%s: %v: %v", p.Name, e, ops.Errors)
		}
		if !bytes.Equal(ops.Program, p.Bin) {
			at := 0
			for at < min(len(p.Bin), len(ops.Program)) && p.Bin[at] == ops.Program[at] {
				at++
			}
			t.Errorf("%s: %d bytes, want %d, first difference at pc %d", p.Name, len(p.Bin), len(ops.Program), at)
		}
		size += len(p.Bin)
		for _, line := range strings.Split(p.Teal, "\n") {
			words := strings.Fields(line)
			for i := range words {
				seen[words[0]+" "+words[i]] = true
			}
		}
	}
	fields := 0
	for name, spec := range avm.OpsByName[version] {
		if !seen[name+" "+name] {
			t.Errorf("no program uses %s", name)
		}
		for _, imm := range spec.Immediates {
			group := imm.Group
			if name == "itxn_field" {
				group = &avm.ItxnSettableFields
			}
			if group == nil {
				continue
			}
			for _, f := range group.Names {
				if fs, ok := group.SpecByName(f); ok && fs.Version() <= uint64(version) {
					fields++
					if !seen[name+" "+f] {
						t.Errorf("no program uses %s %s", name, f)
					}
				}
			}
		}
	}
	t.Logf("%d programs, %d instructions with %d fields, %d bytes equal to the pinned assembler", len(list), len(avm.OpsByName[version]), fields, size)
}
