package tealtest

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/algorand/go-algorand-sdk/v2/client/v2/common/models"
	"github.com/algorand/go-algorand-sdk/v2/encoding/msgpack"
	"github.com/algorand/go-algorand-sdk/v2/types"
)

// Two variables turn on traces for the AVM debugger. Each names the folder that
// is open in the editor, by an absolute path. TEALGO_TRACE keeps the traces of
// tests that fail, TEALGO_TRACE_ALL those of every test that runs.
const (
	traceFailed = "TEALGO_TRACE"
	traceAll    = "TEALGO_TRACE_ALL"
)

// The debugger looks at these places below the folder by itself.
const (
	traceFiles  = "debug_traces"
	sourceFiles = ".algokit/sources"
	registry    = "sources.avm.json"
)

func tracing() (dir string, all bool) {
	if dir = os.Getenv(traceAll); dir != "" {
		return dir, true
	}
	return os.Getenv(traceFailed), false
}

// debugged has the files that the debugger needs for one build, and the place
// for them below sourceFiles.
type debugged struct {
	*compiler.Debug
	dir  string
	once sync.Once
	err  error // of save
}

// programs has the build of each program made here by its hash.
var programs sync.Map

// debug prepares the files for the traces that will need them.
func (c *Contract) debug(options compiler.Options) error {
	root, _ := tracing()
	if root == "" {
		return nil
	}
	if !filepath.IsAbs(root) {
		return fmt.Errorf("%s and %s need an absolute path, not %q", traceFailed, traceAll, root)
	}
	// Other options or template values give another manifest.
	name := strings.TrimSuffix(filepath.Base(c.path), ".go")
	d := &debugged{dir: fmt.Sprintf("tealgo/%s.%.4x/", name, sha256.Sum256(c.Files["manifest.json"]))}
	var err error
	if d.Debug, err = c.DebugFiles(filepath.Join(root, sourceFiles, d.dir), c.path, options.Module); err != nil {
		return err
	}
	for hash := range d.Maps {
		programs.Store(hash, d)
	}
	return nil
}

// tracer runs each group in a simulation just before the node gets it, and
// writes the trace. It works below the SDK, so it sees every group of a test.
type tracer struct {
	t      testing.TB
	folder string
	name   string // of the files, up to their number

	mu    sync.Mutex
	count int
	last  string   // the newest trace
	files []string // all that go if the test passes
}

// trace returns nil if no traces are wanted.
func trace(t testing.TB) *tracer {
	folder, all := tracing()
	if folder == "" {
		return nil
	}
	here, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	r := &tracer{t: t, folder: folder}
	r.name = regexp.MustCompile(`[^\w-]+`).ReplaceAllString(filepath.Base(here)+"-"+t.Name(), "_")
	old, _ := filepath.Glob(filepath.Join(folder, traceFiles, r.name+".*.avm.json"))
	for _, file := range old {
		os.Remove(file)
	}
	t.Cleanup(func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.count == 0 {
			return
		}
		if t.Failed() || all {
			t.Logf("%d traces, the last one is %s", r.count, r.last)
			return
		}
		for _, file := range r.files {
			os.Remove(file)
		}
	})
	return r
}

func (r *tracer) RoundTrip(q *http.Request) (*http.Response, error) {
	if q.Method == http.MethodPost && q.URL.Path == "/v2/transactions" && q.Body != nil {
		body, err := io.ReadAll(q.Body)
		q.Body.Close()
		if err != nil {
			return nil, err
		}
		if err := r.record(q, body); err != nil {
			r.t.Errorf("no trace for the debugger: %v", err)
		}
		q = q.Clone(q.Context())
		q.Body = io.NopCloser(bytes.NewReader(body))
	}
	return http.DefaultTransport.RoundTrip(q)
}

func (r *tracer) record(q *http.Request, body []byte) error {
	var group models.SimulateRequestTransactionGroup
	for d := msgpack.NewDecoder(bytes.NewReader(body)); ; {
		var tx types.SignedTxn
		if err := d.Decode(&tx); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return err
		}
		group.Txns = append(group.Txns, tx)
	}
	request := models.SimulateRequest{TxnGroups: []models.SimulateRequestTransactionGroup{group},
		ExecTraceConfig: models.SimulateTraceConfig{Enable: true, StackChange: true, ScratchChange: true, StateChange: true}}
	// The debugger reads the answer of the node as it is.
	to := *q.URL
	to.Path, to.RawQuery = "/v2/transactions/simulate", "format=json"
	ask, err := http.NewRequestWithContext(q.Context(), http.MethodPost, to.String(), bytes.NewReader(msgpack.Encode(&request)))
	if err != nil {
		return err
	}
	ask.Header = q.Header.Clone()
	answer, err := http.DefaultTransport.RoundTrip(ask)
	if err != nil {
		return err
	}
	defer answer.Body.Close()
	text, err := io.ReadAll(answer.Body)
	if err != nil {
		return err
	}
	if answer.StatusCode != http.StatusOK {
		return fmt.Errorf("the simulation answers %s: %s", answer.Status, text)
	}
	if !bytes.Contains(text, []byte(`-program-trace"`)) && !bytes.Contains(text, []byte(`"logic-sig-trace"`)) {
		return nil // no program ran
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	kind := ""
	if bytes.Contains(text, []byte(`"failure-message"`)) {
		kind = "-refused"
	}
	file := filepath.Join(r.folder, traceFiles, fmt.Sprintf("%s.%03d%s.trace.avm.json", r.name, r.count+1, kind))
	r.count, r.last = r.count+1, file
	if err := r.write(file, text); err != nil {
		return err
	}
	var run struct {
		Groups []struct {
			Results []struct {
				Trace execution `json:"exec-trace"`
			} `json:"txn-results"`
		} `json:"txn-groups"`
	}
	if err := json.Unmarshal(text, &run); err != nil {
		return err
	}
	counters := map[string][]int{}
	for _, g := range run.Groups {
		for _, x := range g.Results {
			x.Trace.collect(counters)
		}
	}
	return r.sources(file, counters)
}

// execution is what a trace says about one transaction.
type execution struct {
	Approval      []step      `json:"approval-program-trace"`
	ApprovalHash  string      `json:"approval-program-hash"`
	Clear         []step      `json:"clear-state-program-trace"`
	ClearHash     string      `json:"clear-state-program-hash"`
	Signature     []step      `json:"logic-sig-trace"`
	SignatureHash string      `json:"logic-sig-hash"`
	Inner         []execution `json:"inner-trace"`
}

type step struct {
	PC int `json:"pc"`
}

// collect adds the program counters of each program by its hash.
func (x *execution) collect(counters map[string][]int) {
	for hash, steps := range map[string][]step{x.SignatureHash: x.Signature, x.ApprovalHash: x.Approval, x.ClearHash: x.Clear} {
		for _, s := range steps {
			counters[hash] = append(counters[hash], s.PC)
		}
	}
	for _, inner := range x.Inner {
		inner.collect(counters)
	}
}

// sources saves the maps that a trace needs. A trace that ends in code of
// several places gets a map and a registry of its own, X.sources.avm.json for
// X.trace.avm.json, because only the trace tells which place it was.
func (r *tracer) sources(trace string, counters map[string][]int) error {
	const up = "../" + sourceFiles + "/"
	root, name := filepath.Join(r.folder, sourceFiles), strings.TrimSuffix(filepath.Base(trace), ".trace.avm.json")
	special := map[string]string{}
	for hash, steps := range counters {
		known, ok := programs.Load(hash)
		if !ok {
			continue
		}
		d := known.(*debugged)
		if d.once.Do(func() { d.err = d.save(root) }); d.err != nil {
			return d.err
		}
		text, err := d.Refused(hash, steps)
		if err != nil {
			return err
		}
		if text != nil {
			file := d.dir + name + ".tealgo.map"
			if err := r.write(filepath.Join(root, file), text); err != nil {
				return err
			}
			special[hash] = up + file
		}
	}
	if len(special) == 0 {
		return nil
	}
	common, err := os.ReadFile(filepath.Join(root, registry))
	if err != nil {
		return err
	}
	own, err := (&compiler.Debug{Maps: special}).Registry()
	if err == nil {
		common, err = compiler.JoinRegistry(nil, common, up)
	}
	if err == nil {
		common, err = compiler.JoinRegistry(common, own, "")
	}
	if err != nil {
		return err
	}
	return r.write(filepath.Join(r.folder, traceFiles, name+"."+registry), common)
}

// write is for the files that go when the test passes.
func (r *tracer) write(file string, text []byte) error {
	r.files = append(r.files, file)
	return write(file, text)
}

// save writes the files of a build with a registry of their own, and joins the
// registries of all builds into the one that the debugger reads.
//
// Tests of several packages do so at the same time, and AlgoKit has its own
// entries there. Whoever replaces the file looks again afterwards, so the last
// one finds what it has overwritten.
func (d *debugged) save(root string) error {
	own, err := d.Registry()
	if err != nil {
		return err
	}
	for name, text := range d.Files {
		if err := write(filepath.Join(root, d.dir, name), text); err != nil {
			return err
		}
	}
	if err := write(filepath.Join(root, d.dir, registry), own); err != nil {
		return err
	}
	for {
		old, err := os.ReadFile(filepath.Join(root, registry))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		text, err := joined(root, old)
		if err != nil || bytes.Equal(text, old) {
			return err
		}
		if err := write(filepath.Join(root, registry), text); err != nil {
			return err
		}
	}
}

// joined adds all builds below root to the text of a registry. Two builds can
// have the same program, for example after a change of a comment. Then the one
// of the last run counts.
func joined(root string, text []byte) ([]byte, error) {
	files, err := filepath.Glob(filepath.Join(root, "tealgo", "*", registry))
	age := map[string]time.Time{}
	for _, file := range files {
		if info, err := os.Stat(file); err == nil {
			age[file] = info.ModTime()
		}
	}
	slices.SortStableFunc(files, func(a, b string) int { return age[a].Compare(age[b]) })
	for _, file := range files {
		var own []byte
		if own, err = os.ReadFile(file); err == nil {
			text, err = compiler.JoinRegistry(text, own, "tealgo/"+filepath.Base(filepath.Dir(file))+"/")
		}
		if err != nil {
			return nil, err
		}
	}
	return text, err
}

// write replaces a file at once, because another process can read it.
func write(file string, text []byte) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	stage, err := os.CreateTemp(filepath.Dir(file), ".next-*")
	if err != nil {
		return err
	}
	_, err = stage.Write(text)
	if err = errors.Join(err, stage.Chmod(0o644), stage.Close()); err == nil {
		err = os.Rename(stage.Name(), file)
	}
	if err != nil {
		os.Remove(stage.Name())
	}
	return err
}
