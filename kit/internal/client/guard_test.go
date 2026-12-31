package client

import (
	"encoding/json"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

const (
	arc56File = `{"name":"App","desc":"text */ more","arcs":[4,56],"networks":{"wGHE2Pwdvd7S12BL5FaOP20EGYesN73ktiC1qzkAit8=":{"appID":5}},"structs":{"a.Rec":[{"name":"f","type":"uint64"},{"name":"g","type":[{"name":"h","type":"(uint8,bool[3])[]"}]}]},
	"methods":[{"name":"pay","desc":"d","args":[{"type":"uint64","name":"a","desc":"d"},{"type":"(uint64)","struct":"a.Rec","name":"r","defaultValue":{"source":"literal","data":"AAA=","type":"uint64"}}],"returns":{"type":"void","desc":"d"},"actions":{"create":["NoOp"],"call":["OptIn"]},"readonly":false,"events":[{"name":"Ev","args":[{"type":"ufixed64x2","name":"x"}]}]}],
	"state":{"schema":{"global":{"ints":1,"bytes":0}},"keys":{"global":{"a/b: c":{"keyType":"AVMString","valueType":"AVMUint64","key":"Yw==","desc":"d"}},"local":{},"box":{}},"maps":{"box":{"mp":{"keyType":"uint64","valueType":"a.Rec","prefix":"cA=="}}}},
	"bareActions":{"create":[],"call":["DeleteApplication"]},"templateVariables":{"FEE_1":{"type":"uint64","value":"AAA="}},"source":{"approval":"I3By","clear":"I3By"},
	"sourceInfo":{"approval":{"pcOffsetMethod":"none","sourceInfo":[{"pc":[1],"errorMessage":"it's (bad); \"x\""}]}}}`
	arc32File = `{"hints":{"add(uint64,(bool,string)[])uint64":{"call_config":{"no_op":"CALL"},"structs":{"r":{"name":"Rec","elements":[["f","uint64"],["g","byte[32]"]]}},"default_arguments":{"a":{"source":"constant","data":5}}}},
	"source":{"approval":"I3By","clear":"I3By"},"state":{"global":{"num_byte_slices":0,"num_uints":1}},"schema":{"global":{"declared":{"cnt":{"type":"uint64","key":"c","descr":"text */ more"}},"reserved":{}}},
	"contract":{"name":"App","methods":[{"name":"add","args":[{"type":"uint64","name":"a"},{"type":"(bool,string)[]","name":"b"}],"returns":{"type":"uint64"},"desc":"d"}],"networks":{}},"bare_call_config":{"no_op":"CREATE"}}`
)

// inert are the members that the generators only copy as JSON, or as the text
// of a comment.
var inert = map[string]bool{"approval": true, "clear": true, "data": true, "key": true, "prefix": true, "value": true, "errorMessage": true, "pcOffsetMethod": true, "desc": true, "descr": true}

// TestGuard puts hostile text in each place of an interface file, as a value and
// as the name of a member. A generator must only see it where it does no harm.
func TestGuard(t *testing.T) {
	bad := []string{"*/\nrun();\n/*", "\"\"\"\nrun()\n\"\"\"", "x';\nrun();\n'", "x\nrun()", "`+run()+`", "run()", "a[run()]", "x = 1", "import os #", "x;y", "a\u2028b", "a\x00", "a\\", "${a}", "a\r", "a,b", "NoOp\"]", "{", "<a>", "@a"}
	for name, text := range map[string]string{"ARC-56": arc56File, "ARC-32": arc32File} {
		out, err := guard([]byte(text))
		if err != nil || strings.Contains(string(out), "*/") || !strings.Contains(string(out), "text * / more") {
			t.Fatalf("%s: %v\n%s", name, err, out)
		}
		again, err := guard(out)
		if err != nil || string(again) != string(out) {
			t.Fatalf("%s changes twice: %v", name, err)
		}
		// edit counts the strings and changes number n of them.
		var edit func(v any, member string, n *int, to string) (any, string)
		edit = func(v any, member string, n *int, to string) (any, string) {
			hit := ""
			switch v := v.(type) {
			case string:
				if *n--; *n == 0 {
					return to, member
				}
			case []any:
				for i := range v {
					if v[i], hit = edit(v[i], member, n, to); hit != "" {
						return v, hit
					}
				}
			case map[string]any:
				for _, key := range slices.Sorted(maps.Keys(v)) {
					if member != "networks" {
						if *n--; *n == 0 {
							v[to] = v[key]
							delete(v, key)
							return v, "a key of " + member
						}
					}
					if v[key], hit = edit(v[key], key, n, to); hit != "" {
						return v, hit
					}
				}
			}
			return v, hit
		}
		places := 0
		for at := 1; ; at++ {
			hit := ""
			for _, b := range bad {
				var file any
				if err := json.Unmarshal([]byte(text), &file); err != nil {
					t.Fatal(err)
				}
				n := at
				if file, hit = edit(file, "", &n, b); hit == "" {
					break
				}
				raw, err := json.Marshal(file)
				if err != nil {
					t.Fatal(err)
				}
				out, err := guard(raw)
				switch {
				case inert[hit] && err != nil:
					t.Errorf("%s: %q as %s: %v", name, b, hit, err)
				case hit == "a key of hints" && b == "run()": // is a signature
				case !inert[hit] && err == nil:
					t.Errorf("%s: %q as %s was accepted", name, b, hit)
				case strings.HasPrefix(hit, "desc") && strings.Contains(string(out), "*/"):
					t.Errorf("%s: %s keeps the end of a comment", name, hit)
				}
			}
			if hit == "" {
				break
			}
			places++
		}
		if places < 50 {
			t.Errorf("%s: only %d places", name, places)
		}
	}
	r := rand.New(rand.NewPCG(1, 1))
	for range 2000 { // the ends of comments that a change could make
		text := ""
		for range 8 {
			text += string("*/ "[r.IntN(3)])
		}
		raw, _ := json.Marshal(map[string]string{"desc": text})
		if out, err := guard(raw); err != nil || strings.Contains(string(out), "*/") {
			t.Fatalf("%q: %s %v", text, out, err)
		}
	}
}
