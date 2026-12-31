package golden_test

import (
	"bytes"
	"flag"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
)

type measurement struct {
	Approval, Clear    int
	Units, Budget, Fee uint64
}

var record = flag.String("golden-profile", "", "write measurements from a complete run to a fresh file for review")

const header = "example\tmethod\tapproval_bytes\tclear_bytes\tunits\tbudget\tgroup_fee_microalgos\n"

func checkProfile(t *testing.T, results map[string]measurement, ran int) {
	t.Helper()
	if *record != "" {
		if ran != 18 {
			t.Fatal("record all 18 examples together")
		}
		var buf bytes.Buffer
		buf.WriteString(header)
		for _, key := range slices.Sorted(maps.Keys(results)) {
			m := results[key]
			fmt.Fprintf(&buf, "%s\t%d\t%d\t%d\t%d\t%d\n", key, m.Approval, m.Clear, m.Units, m.Budget, m.Fee)
		}
		f := must[*os.File](t)(os.OpenFile(*record, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644))
		_, err := buf.WriteTo(f)
		if closeErr := f.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	data := string(must[[]byte](t)(os.ReadFile(sources + "../profile.tsv")))
	rows, ok := strings.CutPrefix(data, header)
	if !ok {
		t.Fatal("malformed profile header")
	}
	caps := map[string]measurement{}
	for _, row := range strings.Split(strings.TrimSuffix(rows, "\n"), "\n") {
		var example, method string
		var m measurement
		if n, err := fmt.Sscan(row, &example, &method, &m.Approval, &m.Clear, &m.Units, &m.Budget, &m.Fee); err != nil || n != 7 || strings.Count(row, "\t") != 6 {
			t.Fatalf("bad profile row %q", row)
		}
		key := example + "\t" + method
		if _, dup := caps[key]; dup {
			t.Fatalf("duplicate profile row %q", key)
		}
		caps[key] = m
	}
	if ran == 18 && len(results) != len(caps) {
		t.Fatalf("profile covers %d methods, exercised %d", len(caps), len(results))
	}
	for key, m := range results {
		cap, ok := caps[key]
		if !ok || m.Approval > cap.Approval || m.Clear > cap.Clear || m.Units > cap.Units || m.Budget > cap.Budget || m.Fee > cap.Fee {
			t.Errorf("%s exceeds reviewed profile: got %+v, limit %+v", key, m, cap)
		}
	}
}
