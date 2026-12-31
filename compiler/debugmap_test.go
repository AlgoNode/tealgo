package compiler

import (
	"bytes"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// debugged is a map as the debugger reads it.
type debugged struct {
	Version  int
	Sources  []string
	Mappings string
	Offset   *int `json:"op_pc_offset"`
	Events   map[string]struct {
		Op, Callsub string
		Retsub      *bool
	} `json:"pc_events"`
	places map[int][3]int // source, line and column by program counter, all from zero
}

// readDebugMap decodes the format of source maps, version 3, on its own.
func readDebugMap(t *testing.T, text []byte) (m debugged) {
	t.Helper()
	if err := json.Unmarshal(text, &m); err != nil {
		t.Fatal(err)
	}
	m.places = map[int][3]int{}
	var at [3]int
	for pc, group := range strings.Split(m.Mappings, ";") {
		var numbers []int
		n, shift := 0, 0
		for _, c := range group {
			digit := strings.IndexRune("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/", c)
			if digit < 0 {
				t.Fatalf("%q", group)
			}
			n |= digit % 32 << shift
			if shift += 5; digit < 32 {
				if n%2 == 1 {
					n = -n
				}
				numbers, n, shift = append(numbers, n/2), 0, 0
			}
		}
		if len(numbers) == 0 {
			continue
		}
		if len(numbers) != 4 || numbers[0] != 0 {
			t.Fatal(pc, numbers)
		}
		for i := range at {
			at[i] += numbers[i+1]
		}
		m.places[pc] = at
	}
	return m
}

// tally counts what a comparison has seen.
type tally struct{ all, none, synthetic, afterCall, argument int }

// checkDebugMap compares the map of one program with our own map, its listing
// and the files on disk, instruction by instruction.
func checkDebugMap(t *testing.T, a *Artifact, part, dir string, text []byte) (seen tally) {
	t.Helper()
	m := readDebugMap(t, text)
	var own struct {
		Instructions []struct {
			PC               []int
			Line, Start, End int
			Synthetic        string
			Argument         []int
			Places           [][2]int
		}
	}
	if err := json.Unmarshal(a.Files[part+".map.json"], &own); err != nil {
		t.Fatal(err)
	}
	listing := strings.Split(string(a.Files[part+".teal"]), "\n")
	if m.Version != 3 || m.Offset == nil || *m.Offset != 0 || strings.Count(m.Mappings, ";") != len(a.Files[part+".bin"])-1 {
		t.Fatal(part, m.Version, m.Offset, len(m.places))
	}
	files := make([][]byte, len(m.Sources))
	for i, name := range m.Sources {
		var err error
		if files[i], err = os.ReadFile(filepath.Join(dir, filepath.FromSlash(name))); err != nil || !bytes.Equal(files[i], a.App.Sources[i].Text) {
			t.Fatalf("%s is not %s: %v", name, a.App.Sources[i].Name, err)
		}
	}
	// The code that reads a parameter belongs to the parameter.
	for i := range own.Instructions {
		if row := &own.Instructions[i]; len(row.Argument) == 2 {
			row.Start, row.End = row.Argument[0], row.Argument[1]
			seen.argument++
		}
	}
	calls := 0
	for i, row := range own.Instructions {
		if row.PC == nil {
			continue
		}
		seen.all++
		pc := row.PC[0]
		event, ok := m.Events[fmt.Sprint(pc)]
		op := strings.Fields(listing[row.Line-1])[0]
		if !ok || strings.Fields(event.Op)[0] != op || (op == "callsub") != (event.Callsub != "") || (op == "retsub") != (event.Retsub != nil) {
			t.Fatalf("%s pc %d: %q has the event %+v", part, pc, listing[row.Line-1], event)
		}
		place, ok := m.places[pc]
		delete(m.places, pc)
		if op == "callsub" {
			calls++
			label := strings.Fields(listing[row.Line-1])[1]
			want := strings.TrimPrefix(label, "f_")
			for _, first := range own.Instructions {
				if first.PC != nil && listing[first.Line-2] == label+":" && !slices.Contains([]string{"", "parameters"}, first.Synthetic) {
					want = first.Synthetic
				}
			}
			if event.Callsub != want {
				t.Errorf("%s pc %d: the frame is %q, want %q", part, pc, event.Callsub, want)
			}
		}
		if row.Synthetic != "" {
			seen.synthetic++
		}
		if !ok {
			seen.none++
			if row.Start != row.End && row.Places == nil && slices.Contains([]string{"", "dispatch", "constants", "salt"}, row.Synthetic) {
				t.Errorf("%s pc %d: %+v has no place", part, pc, row)
			}
			continue
		}
		s := a.App.Source(row.Start)
		before := string(s.Text[:row.Start-s.Start])
		line := strings.Split(string(s.Text), "\n")[strings.Count(before, "\n")]
		if a.App.Sources[place[0]].Name != s.Name || place[1] != strings.Count(before, "\n") {
			t.Errorf("%s pc %d: at %v, want %s:%d", part, pc, place, s.Name, strings.Count(before, "\n"))
		}
		if first := len(line) - len(strings.TrimLeft(line, "\t ")); place[2] != first {
			// Only behind a call on the same line.
			back := own.Instructions[:i]
			at := len(back) - 1
			for at >= 0 && !strings.HasPrefix(listing[back[at].Line-1], "callsub ") {
				at--
			}
			if at < 0 || !strings.Contains(line, string(firstLine(a, back[at].Start))) || place[2] != len([]rune(line)) {
				t.Errorf("%s pc %d: column %d of %q", part, pc, place[2], line)
			}
			seen.afterCall++
		}
	}
	if len(m.places) > 0 || calls != strings.Count("\n"+string(a.Files[part+".teal"]), "\ncallsub ") {
		t.Errorf("%s: places inside of instructions %v, %d calls", part, m.places, calls)
	}
	return seen
}

func firstLine(a *Artifact, start int) []byte {
	s := a.App.Source(start)
	line, _, _ := bytes.Cut(s.Text[start-s.Start:], []byte("\n"))
	return line
}

// The programs have helpers, inlined and shared routines, packages of the module
// and of the compiler, embedded programs, a manual router and logged errors.
var withMaps = []string{
	"../m1/testdata/vault.go", "../m1/testdata/board.go", "../m1/testdata/logged.go", "../m1/testdata/factory.go", "../m1/testdata/escrow.go",
	"../examples/testdata/stations.go", "../examples/testdata/exchange.go",
	"../m1/testdata/loops.go", "../m1/testdata/dispatch.go",
	"../docs/examples/testdata/oracle.go",
}

func TestDebugMaps(t *testing.T) {
	var total tally
	for _, name := range withMaps {
		for _, options := range []Options{{AVM: 14}, {AVM: 14, Plain: true}, {AVM: 13}, {AVM: 13, Plain: true}} {
			options.Module = ModuleOf(name)
			src, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			a, err := BuildWith(name, src, options)
			if err != nil {
				if strings.Contains(err.Error(), "E_TARGET") && options.AVM == 13 {
					continue
				}
				t.Fatal(name, err)
			}
			dir := t.TempDir()
			d, err := a.DebugFiles(dir, name, options.Module)
			if err != nil {
				t.Fatal(err)
			}
			for file, text := range d.Files {
				if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, file)), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, file), text, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			var builds []*Artifact
			for _, e := range a.embeds {
				builds = append(builds, e.Artifact)
			}
			builds = append(builds, a)
			type program struct {
				*Artifact
				part string
			}
			programs := map[string]program{} // equal ones of several files have one map, that of the last
			for _, b := range builds {
				for part := range b.Size {
					sum := sha512.Sum512_256(b.Files[part+".bin"])
					programs[base64.StdEncoding.EncodeToString(sum[:])] = program{b, part}
				}
			}
			if len(d.Maps) != len(programs) {
				t.Fatal(name, d.Maps, len(programs))
			}
			for hash, p := range programs {
				t.Run(fmt.Sprintf("%s %d %v %s", filepath.Base(name), options.AVM, options.Plain, d.Maps[hash]), func(t *testing.T) {
					seen := checkDebugMap(t, p.Artifact, p.part, dir, d.Files[d.Maps[hash]])
					total.all += seen.all
					total.none += seen.none
					total.synthetic += seen.synthetic
					total.afterCall += seen.afterCall
					total.argument += seen.argument
				})
			}
		}
	}
	t.Logf("%+v", total)
	if total.all < 10_000 || total.none*10 > total.all || total.afterCall == 0 || total.argument == 0 {
		t.Errorf("the comparison saw %+v", total)
	}
}

// A shared routine has no place, because its rows have that of the first use.
// One with a single use keeps it. The levels put the code at other places.
func TestDebugMapOfSharedCode(t *testing.T) {
	const once, twice = "\tfirst.Must()\n", "\tfirst.Must()\n\tsecond.Must()\n"
	for _, plain := range []bool{false, true} {
		for body, want := range map[string]bool{once: true, twice: false} {
			src := head + "type Leg struct { N uint64; Tag string }\nvar first = Box[Leg](\"a\")\nvar second = Box[Leg](\"b\")\n//tealgo:method\nfunc Run() {\n" +
				strings.ReplaceAll(body, "\t", "\t_ = ") + "}" + tail
			a, err := BuildWith("contract.go", []byte(src), Options{Plain: plain})
			if err != nil {
				t.Fatal(err)
			}
			d, err := a.DebugFiles(".", "contract.go", nil)
			if err != nil {
				t.Fatal(err)
			}
			m := readDebugMap(t, d.Files["approval.tealgo.map"])
			var own struct {
				Instructions []struct {
					PC        []int
					Synthetic string
				}
			}
			if err := json.Unmarshal(a.Files["approval.map.json"], &own); err != nil {
				t.Fatal(err)
			}
			n := 0
			for _, row := range own.Instructions {
				if row.Synthetic == "decode" {
					n++
					if _, ok := m.places[row.PC[0]]; ok != want {
						t.Errorf("plain %v, %q: pc %d has a place: %v", plain, body, row.PC[0], ok)
					}
				}
			}
			if n == 0 {
				t.Error("no routine", src)
			}
		}
	}
}

// Two assertions share the block of an error. The counters of a run tell which
// one it was.
func TestDebugMapOfRefusal(t *testing.T) {
	src := head + "var Low = errors.Logged(\"LOW\", \"too low\")\n//tealgo:method\nfunc Run(a uint64, b uint64) {\n\tAssert(a > 1, Low)\n\tAssert(b > 1, Low)\n}" + tail
	a := mustBuild(t, src)
	d, err := a.DebugFiles(".", "contract.go", nil)
	if err != nil {
		t.Fatal(err)
	}
	hash := ""
	for h, name := range d.Maps {
		if name == "approval.tealgo.map" {
			hash = h
		}
	}
	m := readDebugMap(t, d.Files["approval.tealgo.map"])
	lines := strings.Split(src, "\n")
	var jumps, block []int
	for pc := range len(a.Files["approval.bin"]) {
		e, ok := m.Events[fmt.Sprint(pc)]
		if !ok {
			continue
		}
		if at, ok := m.places[pc]; !ok {
			block = append(block, pc)
			if (e.Op[:3] == "log" || e.Op == "err") && !strings.Contains(e.Op, "// too low, from contract.go:6, from contract.go:7") {
				t.Errorf("pc %d: %q", pc, e.Op)
			}
		} else if strings.Contains(lines[at[1]], ", Low)") && regexp.MustCompile(`^bn?z `).MatchString(e.Op) {
			jumps = append(jumps, pc)
		}
	}
	if len(jumps) != 2 || len(block) < 2 {
		t.Fatal(jumps, block, string(a.Files["approval.teal"]))
	}
	for i, want := range []string{"Assert(a > 1, Low)", "Assert(b > 1, Low)"} {
		text, err := d.Refused(hash, append(slices.Clone(jumps[:i+1]), block...))
		if err != nil || text == nil {
			t.Fatal(string(text), err)
		}
		own := readDebugMap(t, text)
		for _, pc := range block {
			if at, ok := own.places[pc]; !ok || strings.TrimSpace(lines[at[1]]) != want {
				t.Errorf("pc %d at %v, want %s", pc, at, want)
			}
		}
		for pc, at := range m.places {
			if own.places[pc] != at {
				t.Errorf("pc %d moved from %v to %v", pc, at, own.places[pc])
			}
		}
	}
	for _, steps := range [][]int{nil, jumps, block} {
		if text, err := d.Refused(hash, steps); text != nil || err != nil {
			t.Errorf("%v: %s %v", steps, text, err)
		}
	}
	if text, err := d.Refused("another program", block); text != nil || err != nil {
		t.Error(string(text), err)
	}
}

func TestDebugRegistry(t *testing.T) {
	d := Debug{Maps: map[string]string{"h1": "a.map", "h2": "b.map"}}
	own, err := d.Registry()
	if err != nil {
		t.Fatal(err)
	}
	const old = `{"txn-group-sources":[{"sourcemap-location":"puya/x.puya.map","hash":"h0"},{"sourcemap-location":null,"hash":"h2"}]}`
	text := []byte(old)
	for range 2 { // the second time changes nothing
		if text, err = JoinRegistry(text, own, "tealgo/x/"); err != nil {
			t.Fatal(err)
		}
		var flat bytes.Buffer
		if err := json.Compact(&flat, text); err != nil {
			t.Fatal(err)
		}
		const want = `{"txn-group-sources":[{"sourcemap-location":"puya/x.puya.map","hash":"h0"},{"sourcemap-location":"tealgo/x/b.map","hash":"h2"},{"sourcemap-location":"tealgo/x/a.map","hash":"h1"}]}`
		if flat.String() != want {
			t.Fatal(flat.String())
		}
	}
	if _, err := JoinRegistry([]byte("{"), own, ""); err == nil {
		t.Error("a broken registry is taken")
	}
}
