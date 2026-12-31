package compiler

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The records behind docs/TealGo.md, "What stays": what the compiler of a
// release did. Each directory of testdata/promise is named by its release and
// never edited after it. If a later compiler does something else, this test
// fails, so that no change happens unnoticed. A change that is meant gets a row
// in changes.tsv, which names the text for users in the changelog, and an entry
// of the same name in the directory of the new version. The comment there has
// the steps.
//
// TEALGO_PROMISE=record fills in what a new entry leaves out and prints the row
// of its directory for releases.tsv. The numbers there show that no entry is left
// out silently. TEALGO_PROMISE=again writes down everything as it is now, which
// is only right for a directory that is not released.
//
// The directory avm14 has the forms that AVM 13 lacks. Until a public network
// runs AVM 14 it can be recorded again. Then its entries go to the directory of
// the next release.
type release struct {
	dir, avms      string
	entries, calls int
	digest         string
}

const releasesFile = "testdata/promise/releases.tsv"

// releases reads the rows of releases.tsv, the oldest release first.
func releases(t *testing.T) (all []release) {
	text, err := os.ReadFile(releasesFile)
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(text)) {
		if strings.HasPrefix(line, "#") {
			continue
		}
		var r release
		f := strings.Split(strings.TrimSpace(line), "\t")
		if len(f) == 5 {
			r = release{dir: f[0], avms: f[1], digest: f[4]}
			r.entries, _ = strconv.Atoi(f[2])
			r.calls, _ = strconv.Atoi(f[3])
		}
		if r.entries == 0 || r.calls == 0 {
			t.Fatalf("%s: %q", releasesFile, line)
		}
		all = append(all, r)
	}
	sources, err := filepath.Glob("testdata/promise/*/*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range sources {
		dir := filepath.Base(filepath.Dir(source))
		if !slices.ContainsFunc(all, func(r release) bool { return r.dir == dir }) {
			t.Fatalf("testdata/promise/%s has no row in %s, so nothing looks at it. Add %q and record it", dir, releasesFile, dir+"\t14,13\t1\t1\tnew")
		}
	}
	return all
}

const changesFile = "testdata/promise/changes.tsv"

// changes reads the rows of changes.tsv: what an entry of an earlier release
// records and a later one does differently.
func changes(t *testing.T) map[string]bool {
	rows, err := os.ReadFile(changesFile)
	if err != nil {
		t.Fatal(err)
	}
	log, err := os.ReadFile("../release/public/tree/CHANGELOG.md")
	if err != nil { // the public repository has it at the top
		log, err = os.ReadFile("../CHANGELOG.md")
	}
	if err != nil {
		t.Fatal(err)
	}
	all, err := told(string(rows), string(log))
	if err != nil {
		t.Fatal(err)
	}
	return all
}

// parts are what the changelog says about each change.
var parts = []string{"**What changes.**", "**How you notice it.**", "**What to do.**"}

// told takes only rows with a heading of the changelog that has all parts.
func told(rows, log string) (map[string]bool, error) {
	all := map[string]bool{}
	for line := range strings.Lines(rows) {
		if strings.HasPrefix(line, "#") {
			continue
		}
		what, heading, _ := strings.Cut(strings.TrimSpace(line), "\t")
		_, text, found := strings.Cut(log, "\n### "+heading+"\n")
		if what == "" || heading == "" || !found {
			return nil, fmt.Errorf("%s: %q needs a tab and the text of a ### heading in CHANGELOG.md", changesFile, line)
		}
		if end := strings.Index(text, "\n#"); end >= 0 {
			text = text[:end]
		}
		for _, part := range parts {
			_, after, _ := strings.Cut(text, "- "+part+" ")
			if after, _, _ = strings.Cut(after, "\n- "); len(strings.Fields(after)) < 3 {
				return nil, fmt.Errorf("CHANGELOG.md: %q does not say %s", heading, part)
			}
		}
		if all[what] {
			return nil, fmt.Errorf("%s: %q is there twice", changesFile, what)
		}
		all[what] = true
	}
	return all, nil
}

// TestPromiseChanges refuses a change that is not explained.
func TestPromiseChanges(t *testing.T) {
	const good = "# Changelog\n\n### Texts\n\n- **What changes.** A text is longer.\n- **How you notice it.** The build fails with E_X.\n- **What to do.** Write it shorter.\n\n### Next\n"
	for _, c := range []struct{ rows, log, want string }{
		{"# a comment\n0.9/forms\tTexts\n0.9/keys.txt: file x\tTexts\n", good, ""},
		{"0.9/forms\tOther\n", good, "needs a tab and the text"},
		{"0.9/forms\n", good, "needs a tab and the text"},
		{"0.9/forms\tNext\n", good, "does not say **What changes.**"},
		{"0.9/forms\tTexts\n", strings.Replace(good, "The build fails with E_X.", "", 1), "does not say **How you notice it.**"},
		{"0.9/forms\tTexts\n", strings.Replace(good, "- **What to do.** Write it shorter.\n", "", 1), "does not say **What to do.**"},
		{"0.9/forms\tTexts\n0.9/forms\tTexts\n", good, "is there twice"},
	} {
		got, err := told(c.rows, c.log)
		if c.want == "" && (err != nil || len(got) != 2) || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%q: %v, %v instead of %q", c.rows, got, err, c.want)
		}
	}
}

const early = "avm14"

const unpromised = `
This form exists for AVM 14 only, which no public network runs yet, so TealGo does not promise it.
If the change is meant, record the entry again with TEALGO_PROMISE=again and say in CHANGELOG.md what changed.`

const broken = `
TealGo %s did this and later compilers do not change it silently, see "What stays" in docs/TealGo.md.
- Is this change not meant? Then repair the compiler.
- Is it meant? Then follow the steps at the start of compiler/testdata/promise/changes.tsv: a text
  in CHANGELOG.md, a row there, and an entry of the same name in the directory of the new version.
- Do not edit or delete an entry of a release.`

type entry struct {
	Node      string            `json:"node,omitempty"`      // why only the reference node plays the calls, see TestPromisedCalls in tealtest
	AVM       int               `json:"avm,omitempty"`       // the only version that has the forms, else both
	Templates map[string]string `json:"templates,omitempty"` // values
	Later     map[string]string `json:"later,omitempty"`     // values that the node test fills in after the build
	Peers     []string          `json:"peers,omitempty"`     // contracts that are there before the calls, for the node
	Interface json.RawMessage   `json:"interface,omitempty"`
	Manifest  json.RawMessage   `json:"manifest,omitempty"` // without what the page lets change
	Calls     []call            `json:"calls"`              // one after the other on one application
}

// call is one call with all that it does. Bytes are in hex behind 0x.
type call struct {
	Action  string              `json:"action,omitempty"` // create, sign, an action or group for its transactions alone, NoOp if empty
	App     string              `json:"app,omitempty"`    // another application than the one of the entry
	Method  string              `json:"method,omitempty"`
	Args    []string            `json:"args,omitempty"` // as they arrive, without the selector
	Fields  map[string]string   `json:"fields,omitempty"`
	Group   []map[string]string `json:"group,omitempty"` // the transactions before it
	Refs    []string            `json:"refs,omitempty"`  // what the node has to be told that it uses
	Outcome string              `json:"outcome"`         // approve, refuse or fail
	Said    string              `json:"said,omitempty"`  // the text of a logged error, if it failed with one
	Logs    []string            `json:"logs,omitempty"`
	Sent    []string            `json:"sent,omitempty"`  // inner transactions
	State   *stored             `json:"state,omitempty"` // afterwards, if the call changed it
}

type stored struct {
	Global map[string]string            `json:"global,omitempty"`
	Local  map[string]map[string]string `json:"local,omitempty"`
	Boxes  map[string]string            `json:"boxes,omitempty"`
}

var errorLog = regexp.MustCompile(`^ERR:`)

func again() bool { return os.Getenv("TEALGO_PROMISE") == "again" }

func shown(v any) string {
	if n, ok := v.(uint64); ok {
		return strconv.FormatUint(n, 10)
	}
	return "0x" + hex.EncodeToString([]byte(v.(string)))
}

func values[V any](from map[string]V) map[string]string {
	to := map[string]string{}
	for key, v := range from {
		to[shown(key)] = shown(v)
	}
	return to
}

func (s state) stored() *stored {
	all := &stored{Global: values(s.global), Boxes: values(s.boxes), Local: map[string]map[string]string{}}
	for who, of := range s.local {
		all.Local[shown(who)] = values(of)
	}
	return all
}

var onCompletions = map[string]uint64{"": 0, "create": 0, "NoOp": 0, "OptIn": 1, "CloseOut": 2, "UpdateApplication": 4, "DeleteApplication": 5}

// play makes the calls and returns them with what they did.
func (e *entry) play(t *testing.T, a *Artifact) (done []call) {
	name := "approval"
	if a.App.Signature != nil {
		name = "program"
	}
	program := listed(t, a.Files[name+".teal"])
	clear := program
	if a.App.Signature == nil {
		clear = listed(t, a.Files["clear.teal"])
	}
	now := state{map[string]any{}, map[string]map[string]any{}, map[string]string{}}
	for _, c := range e.Calls {
		if c.Action == "group" { // it prepares the ledger of the node
			c.Outcome = "approve"
			done = append(done, c)
			continue
		}
		m := program
		id := uint64(5)
		switch c.Action {
		case "create":
			id = 0
		case "ClearState":
			m = clear
		}
		m.state, m.sent, m.group, m.fields = now.clone(), nil, nil, map[string]any{"ApplicationID": id, "OnCompletion": onCompletions[c.Action]}
		for field, v := range c.Fields {
			m.fields[field] = m.literal(v)
		}
		for _, fields := range c.Group {
			tx := map[string]any{}
			for field, v := range fields {
				tx[field] = m.literal(v)
			}
			m.group = append(m.group, tx)
		}
		if c.Action == "OptIn" {
			m.local[caller] = map[string]any{}
		}
		var args []string
		if c.Method != "" {
			args = append(args, selectorOf(c.Method))
		}
		for _, arg := range c.Args {
			args = append(args, m.literal(arg).(string))
		}
		logs, ok := m.call(args...)
		out := c
		out.Outcome, out.Said, out.Logs, out.Sent, out.State = "approve", "", nil, nil, nil
		after := m.state
		if !ok {
			out.Outcome = "refuse"
			if m.failed {
				out.Outcome = "fail"
			}
			// Simulations show it, the rest of a failed call leaves no trace.
			if n := len(m.logs); n > 0 && errorLog.MatchString(m.logs[n-1]) {
				out.Said = m.logs[n-1]
			}
			m.sent = nil
			after = now
		}
		if c.Action == "ClearState" { // the account leaves, whatever the program says
			after = after.clone()
			delete(after.local, caller)
		}
		for _, log := range logs {
			out.Logs = append(out.Logs, shown(log))
		}
		out.Sent = m.sent
		if !reflect.DeepEqual(after.stored(), now.stored()) {
			out.State = after.stored()
		}
		now = after
		done = append(done, out)
	}
	return done
}

// lasting is a manifest without the bytes, the cost and the build itself.
func lasting(t *testing.T, a *Artifact) json.RawMessage {
	var m map[string]any
	if err := json.Unmarshal(a.Files["manifest.json"], &m); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"avm", "bytes", "compiler", "files", "input", "language", "resources", "table", "target", "optimize", "pages", "imports", "embeds", "salt", "salted", "address", "check"} {
		delete(m, key)
	}
	later, _ := m["later"].([]any)
	for _, r := range later {
		delete(r.(map[string]any), "at")
	}
	routes, _ := m["routes"].([]any)
	for _, r := range routes {
		delete(r.(map[string]any), "resources")
		delete(r.(map[string]any), "uncheckedCaller")
	}
	text, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

// lost names the first value of an old text that a new one lacks. New keys can
// come. New elements of a list cannot, but for the declared errors.
func lost(at string, old, now any) string {
	switch old := old.(type) {
	case map[string]any:
		now, ok := now.(map[string]any)
		if !ok {
			return at
		}
		for _, key := range slices.Sorted(maps.Keys(old)) {
			v, ok := now[key]
			if !ok {
				return at + "." + key
			}
			if where := lost(at+"."+key, old[key], v); where != "" {
				return where
			}
		}
		return ""
	case []any:
		now, ok := now.([]any)
		if ok && at == "manifest.json.errors" {
			// All errors that a package declares, used or not. A new one is an addition.
			for i := range old {
				if !slices.ContainsFunc(now, func(v any) bool { return lost(at, old[i], v) == "" }) {
					return fmt.Sprintf("%s: no %v", at, old[i])
				}
			}
			return ""
		}
		if !ok || len(now) != len(old) {
			return at
		}
		for i := range old {
			if where := lost(fmt.Sprintf("%s[%d]", at, i), old[i], now[i]); where != "" {
				return where
			}
		}
		return ""
	}
	if !reflect.DeepEqual(old, now) {
		return fmt.Sprintf("%s: %v instead of %v", at, now, old)
	}
	return ""
}

// TestPromiseAdditions says what a later compiler may add to a manifest.
func TestPromiseAdditions(t *testing.T) {
	const old = `{"errors": [{"name": "a", "log": "ERR:A"}, {"name": "c", "log": "ERR:C"}], "slots": [{"name": "s"}]}`
	for _, c := range []struct{ now, want string }{
		{`{"errors": [{"name": "a", "log": "ERR:A"}, {"name": "b", "log": "ERR:B"}, {"name": "c", "log": "ERR:C", "new": 1}], "slots": [{"name": "s"}], "new": 1}`, ""},
		{`{"errors": [{"name": "a", "log": "ERR:A"}, {"name": "b", "log": "ERR:C"}], "slots": [{"name": "s"}]}`, "manifest.json.errors: no map[log:ERR:C name:c]"},
		{`{"errors": [{"name": "a", "log": "ERR:A"}, {"name": "c", "log": "ERR:D"}], "slots": [{"name": "s"}]}`, "manifest.json.errors: no map[log:ERR:C name:c]"},
		{`{"slots": [{"name": "s"}]}`, "manifest.json.errors"},
		{`{"errors": [{"name": "a", "log": "ERR:A"}, {"name": "c", "log": "ERR:C"}], "slots": [{"name": "s"}, {"name": "t"}]}`, "manifest.json.slots"},
	} {
		if got := missing(t, "manifest.json", []byte(old), []byte(c.now)); got != c.want {
			t.Errorf("%s:\n\t%q instead of %q", c.now, got, c.want)
		}
	}
}

func missing(t *testing.T, at string, old, now []byte) string {
	var x, y any
	if err := json.Unmarshal(old, &x); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(now, &y); err != nil {
		return at + ": " + err.Error()
	}
	return lost(at, x, y)
}

// pathsOf collects the names of all keys below a value.
func pathsOf(at string, v any, into map[string]bool) {
	switch v := v.(type) {
	case map[string]any:
		for key, inner := range v {
			into[at+"."+key] = true
			pathsOf(at+"."+key, inner, into)
		}
	case []any:
		for _, inner := range v {
			pathsOf(at+"[]", inner, into)
		}
	}
}

// covers compares a recorded list with the lines of today.
func covers(t *testing.T, dir, name, broken string, now, changed map[string]bool, record bool) {
	file := filepath.Join(dir, name)
	if record {
		if _, err := os.Stat(file); err != nil || again() {
			if err := os.WriteFile(file, []byte(strings.Join(slices.Sorted(maps.Keys(now)), "\n")+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(text)) {
		if line = strings.TrimSpace(line); !now[line] && !changed[filepath.Base(dir)+"/"+name+": "+line] {
			t.Errorf("%s: gone or changed: %s%s", file, line, broken)
		}
	}
}

// promisedBuilds has every way to build that the promise covers.
var promisedBuilds = append(slices.Clone(levels), Options{AVM: 13, Lookup: "cheap"}, Options{AVM: 13, Lookup: "match"}, Options{AVM: 14, Lookup: "match"})

func TestPromise(t *testing.T) {
	record := os.Getenv("TEALGO_PROMISE") != ""
	all, changed := releases(t), changes(t)
	for i, want := range all {
		release, dir := want.dir, filepath.Join("testdata/promise", want.dir)
		broken := fmt.Sprintf(broken, want.dir)
		sources, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil || len(sources) == 0 {
			t.Fatal("no entries in ", dir, err)
		}
		keys, entries, calls := map[string]bool{}, 0, 0
		for _, source := range sources {
			name := strings.TrimSuffix(filepath.Base(source), ".go")
			t.Run(release+"/"+name, func(t *testing.T) {
				entries++
				if changed[release+"/"+name] && !again() {
					calls += replaced(t, source)
					return
				}
				for _, later := range all[i+1:] {
					if _, err := os.Stat(filepath.Join("testdata/promise", later.dir, name+".go")); err == nil {
						t.Errorf("%s has an entry of this name too, so %s needs a row for %s/%s", later.dir, changesFile, release, name)
					}
				}
				calls += promise(t, source, broken, keys, record, nil)
			})
		}
		if release != early {
			covers(t, dir, "keys.txt", broken, keys, changed, record)
			covers(t, dir, "stdlib.txt", broken, offered(t), changed, record)
		}
		if sum := sumOf(t, dir); record {
			fmt.Printf("%s\t%s\t%d\t%d\t%s\n", release, want.avms, entries, calls, sum)
		} else if sum != want.digest && release == early {
			t.Errorf("%s: the record changed, its row in %s has another digest: %q", dir, releasesFile, sum)
		} else if sum != want.digest {
			t.Errorf("%s: an entry was edited, removed or added. After its release this directory stays as it is: bring it back with git, and add new entries for the next release in a directory of their own%s", dir, broken)
		} else if (entries != want.entries || calls != want.calls) && !t.Failed() {
			t.Errorf("%s: compared %d entries with %d calls instead of %d with %d", dir, entries, calls, want.entries, want.calls)
		}
	}
}

// promise compares one entry in all builds and returns how many calls it made in
// each of them. A difference is an error, or goes to differs.
func promise(t *testing.T, source, broken string, keys map[string]bool, record bool, differs func()) (made int) {
	file := strings.TrimSuffix(source, ".go") + ".json"
	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var e entry
	if err := json.Unmarshal(text, &e); err != nil {
		t.Fatal(file, err)
	}
	if (e.AVM == 14) != (filepath.Base(filepath.Dir(source)) == early) || e.AVM != 0 && e.AVM != 14 {
		t.Fatalf("%s is not in its directory", source)
	}
	src, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	wrong := func(o Options, what, text string) {
		t.Helper()
		if differs != nil {
			differs()
			return
		}
		rule := broken
		if e.AVM == 14 {
			rule = unpromised
		}
		t.Errorf("%s, AVM %d, optimizer %v, lookup %q, %s: %s%s", source, o.AVM, !o.Plain, o.Lookup, what, text, rule)
	}
	for i, o := range promisedBuilds {
		o.Module, o.Templates = ModuleOf(source), e.Templates
		a, err := BuildWith(source, src, o)
		if e.AVM > o.AVM {
			if err == nil || !strings.Contains(err.Error(), "E_TARGET") {
				t.Errorf("%s builds for AVM %d too or has another mistake, so it does not belong to %s: %v", source, o.AVM, early, err)
			}
			continue
		}
		if err != nil {
			wrong(o, "build", "it built and is refused now: "+err.Error())
			continue
		}
		if source == "testdata/promise/0.9/counter.go" { // Go skips this mark in front of a source
			if marked, err := BuildWith(source, append([]byte("\ufeff"), src...), o); err != nil {
				wrong(o, "byte order mark", err.Error())
			} else if !bytes.Equal(marked.Files["approval.bin"], a.Files["approval.bin"]) {
				wrong(o, "byte order mark", "it changes the program")
			}
		}
		for name, data := range a.Files {
			var v any
			if filepath.Ext(name) == ".json" && name != "contract.arc56.json" {
				if err := json.Unmarshal(data, &v); err != nil {
					t.Fatal(err)
				}
				pathsOf(strings.TrimPrefix(strings.TrimPrefix(name, "approval."), "program."), v, keys)
			}
			keys["file "+name] = true
		}
		if i == 0 {
			for _, name := range uncalled(t, a, e.Calls) {
				t.Errorf("%s has no call of %s, so nothing holds what it does", source, name)
			}
		}
		done := e.Calls
		if e.Node == "" {
			done = e.play(t, a)
		}
		if len(done) == 0 || made > 0 && len(done) != made {
			t.Fatal("no calls, or another number of them")
		}
		made = len(done)
		if record && i == 0 {
			if e.Interface == nil || again() {
				e.Interface = bytes.TrimSpace(a.Files["contract.arc56.json"])
			}
			if e.Manifest == nil || again() {
				e.Manifest = lasting(t, a)
			}
			for i, c := range e.Calls {
				if c.Outcome == "" || again() {
					e.Calls[i] = done[i]
				} else if c.State == nil { // the generator does not know it
					e.Calls[i].State = done[i].State
				}
			}
			var out bytes.Buffer
			enc := json.NewEncoder(&out)
			enc.SetEscapeHTML(false)
			enc.SetIndent("", " ")
			if err := enc.Encode(e); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, out.Bytes(), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if e.Interface != nil {
			if where := missing(t, "contract.arc56.json", e.Interface, a.Files["contract.arc56.json"]); where != "" {
				wrong(o, "interface", where)
			}
		}
		if where := missing(t, "manifest.json", e.Manifest, lasting(t, a)); where != "" {
			wrong(o, "manifest", where)
		}
		for i, c := range e.Calls {
			want, _ := json.Marshal(c)
			if got, _ := json.Marshal(done[i]); !bytes.Equal(got, want) {
				wrong(o, fmt.Sprintf("call %d", i+1), fmt.Sprintf("does\n%s\nand did\n%s", got, want))
			}
		}
	}
	return made
}

// TestPromisedCopies builds a contract with packages of another repository: the
// directory _tealgo, the lines of tealgo.sum and the digests in them stay. Such a
// package means the same as one of the own module, which the entries have.
func TestPromisedCopies(t *testing.T) {
	source := filepath.Join("testdata/promise", releases(t)[0].dir, "copied/shop.go")
	src, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range promisedBuilds {
		o.Module = ModuleOf(source)
		a, err := BuildWith(source, src, o)
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Imports []struct{ Package, Module, Version string }
		}
		if err := json.Unmarshal(a.Files["manifest.json"], &doc); err != nil {
			t.Fatal(err)
		}
		if got, want := fmt.Sprint(doc.Imports), "[{example.org/kit/sum example.org/kit v0.1.0} {example.org/kit/half example.org/kit v0.1.0}]"; got != want {
			t.Errorf("AVM %d: %s instead of %s", o.AVM, got, want)
		}
	}
}

// replaced takes an entry that a later version changed. It is history now and only
// has to be different indeed. The node alone knows that of its own entries.
func replaced(t *testing.T, source string) int {
	text, err := os.ReadFile(strings.TrimSuffix(source, ".go") + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var e entry
	if err := json.Unmarshal(text, &e); err != nil {
		t.Fatal(err)
	}
	found := 0
	promise(t, source, "", map[string]bool{}, false, func() { found++ })
	if found == 0 && e.Node == "" {
		t.Errorf("%s does what it did, so its row in %s has to go", source, changesFile)
	}
	return len(e.Calls)
}

// uncalled names the methods of a contract that no call of its entry uses. Those
// of a manual router are only what it says about itself.
func uncalled(t *testing.T, a *Artifact, calls []call) (names []string) {
	var doc struct{ Methods []struct{ Name string } }
	if a.App.Signature != nil || a.App.Manual {
		return nil
	}
	if err := json.Unmarshal(a.Files["contract.arc56.json"], &doc); err != nil {
		t.Fatal(err)
	}
	for _, m := range doc.Methods {
		if !slices.ContainsFunc(calls, func(c call) bool { return c.App == "" && strings.HasPrefix(c.Method, m.Name+"(") }) {
			names = append(names, m.Name)
		}
	}
	return names
}

// sumOf covers the names and contents of all files below a directory.
func sumOf(t *testing.T, dir string) string {
	h := sha256.New()
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		name, _ := filepath.Rel(dir, path)
		fmt.Fprintf(h, "%s %x\n", filepath.ToSlash(name), sha256.Sum256(data))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// offered lists what the packages below tealgo/ offer.
func offered(t *testing.T) map[string]bool {
	all := map[string]bool{}
	files, err := filepath.Glob("../stdlib/_src/*.go")
	if err != nil || len(files) == 0 {
		t.Fatal(err)
	}
	for _, file := range files {
		tree := token.NewFileSet()
		parsed, err := parser.ParseFile(tree, file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		add := func(node any) {
			var out strings.Builder
			if err := printer.Fprint(&out, tree, node); err != nil {
				t.Fatal(err)
			}
			all[strings.TrimSuffix(filepath.Base(file), ".go")+": "+strings.Join(strings.Fields(out.String()), " ")] = true
		}
		for _, d := range parsed.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Body = nil; d.Name.IsExported() {
					add(d)
				}
			case *ast.GenDecl:
				for _, s := range d.Specs {
					switch s := s.(type) {
					case *ast.TypeSpec:
						if s.Name.IsExported() {
							add(s)
						}
					case *ast.ValueSpec:
						if s.Names[0].IsExported() || storage(s) {
							add(s)
						}
					}
				}
			}
		}
	}
	return all
}

// storage tells whether a variable names what an application stores.
func storage(s *ast.ValueSpec) (found bool) {
	for _, v := range s.Values {
		ast.Inspect(v, func(n ast.Node) bool {
			id, ok := n.(*ast.Ident)
			found = found || ok && slices.Contains([]string{"Global", "GlobalMap", "Local", "LocalMap", "Box", "BoxMap"}, id.Name)
			return true
		})
	}
	return found
}
