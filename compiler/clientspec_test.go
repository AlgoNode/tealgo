package compiler

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestClientSpec(t *testing.T) {
	build := func(name string) map[string][]byte {
		t.Helper()
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		out, err := Build(name, src)
		if err != nil {
			t.Fatal(err)
		}
		return out.Files
	}
	files := build("../examples/testdata/stations.go")
	text, err := ClientSpec(files)
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		ByteCode   struct{ Approval, Clear []byte }
		SourceInfo struct {
			Approval, Clear struct {
				PCOffsetMethod string
				SourceInfo     []struct {
					PC           []int
					Teal         int
					ErrorMessage string
				}
			}
		}
	}
	if err := json.Unmarshal(text, &spec); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(spec.ByteCode.Approval, files["approval.bin"]) || !bytes.Equal(spec.ByteCode.Clear, files["clear.bin"]) {
		t.Error("other programs")
	}
	// Every message sits on the instruction of its program counter, an assert or
	// the err of a panic.
	listing := strings.Split(string(files["approval.teal"]), "\n")
	info := spec.SourceInfo.Approval
	if len(info.SourceInfo) < 25 || info.PCOffsetMethod != "none" || spec.SourceInfo.Clear.SourceInfo == nil {
		t.Error("source information", info.PCOffsetMethod, len(info.SourceInfo))
	}
	for _, row := range info.SourceInfo {
		op := map[string]byte{"assert": 0x44, "err": 0x00}
		if want, ok := op[listing[row.Teal-1]]; len(row.PC) != 1 || !ok || spec.ByteCode.Approval[row.PC[0]] != want || row.ErrorMessage == "" {
			t.Errorf("%+v", row)
		}
	}
	// Nothing else differs from contract.arc56.json.
	var got, want map[string]any
	if json.Unmarshal(text, &got) != nil || json.Unmarshal(files["contract.arc56.json"], &want) != nil {
		t.Fatal("not JSON")
	}
	delete(got, "byteCode")
	delete(got, "sourceInfo")
	if !reflect.DeepEqual(got, want) {
		t.Error("the interface changed")
	}

	mixed, short := maps.Clone(files), maps.Clone(files)
	mixed["approval.bin"] = build("../m1/testdata/counter.go")["approval.bin"]
	delete(short, "clear.map.json")
	for _, tc := range []struct {
		files map[string][]byte
		want  string
	}{
		{mixed, "approval.bin does not belong to this build"},
		{short, "the build has no clear.map.json"},
		{build("../m1/testdata/timestamp.go"), "the build has no contract.arc56.json"},
	} {
		if _, err := ClientSpec(tc.files); err == nil || err.Error() != tc.want {
			t.Errorf("want %q, got %v", tc.want, err)
		}
	}
}

// The map keeps the message of an assertion that the optimizer removed, without
// a program counter. Clients get only those that can fail.
func TestClientSpecWithoutCode(t *testing.T) {
	src := []byte(head + "//tealgo:method\nfunc Check(x uint64) {\n\tAssert(x < 10, \"first\")\n\tAssert(x < 10, \"again\")\n}\n" + tail)
	for plain, want := range map[bool][]string{false: {"first"}, true: {"first", "again"}} {
		a, err := BuildWith("c.go", src, Options{Plain: plain})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(a.Files["approval.map.json"]), `"message":"again"`) {
			t.Fatal("the map lost a message")
		}
		text, err := ClientSpec(a.Files)
		if err != nil {
			t.Fatal(err)
		}
		var spec struct {
			ByteCode   struct{ Approval []byte }
			SourceInfo struct {
				Approval struct {
					SourceInfo []struct {
						PC           []int
						Teal         int
						ErrorMessage string
					}
				}
			}
		}
		if err := json.Unmarshal(text, &spec); err != nil {
			t.Fatal(err)
		}
		listing := strings.Split(string(a.Files["approval.teal"]), "\n")
		var got []string
		for _, row := range spec.SourceInfo.Approval.SourceInfo {
			got = append(got, row.ErrorMessage)
			if len(row.PC) != 1 || spec.ByteCode.Approval[row.PC[0]] != 0x44 || row.Teal == 0 || listing[row.Teal-1] != "assert" {
				t.Errorf("plain %v: %+v", plain, row)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("plain %v: messages %q", plain, got)
		}
	}
}
