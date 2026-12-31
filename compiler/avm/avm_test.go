package avm

import (
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The hand-reviewed instruction appendix and the generated table must agree.
func TestTableMatchesAppendix(t *testing.T) {
	doc, err := os.ReadFile("../../docs/AVM14.md")
	if err != nil {
		t.Fatal(err)
	}
	_, table, ok := strings.Cut(string(doc), "## Instruction disposition\n")
	if !ok {
		t.Fatal("missing section")
	}
	seen := map[string]bool{}
	for _, row := range regexp.MustCompile("(?m)^\\| `([^`]+)` \\|").FindAllStringSubmatch(table, -1) {
		for _, name := range strings.Fields(strings.ReplaceAll(row[1], `\|`, "|")) {
			if seen[name] {
				t.Errorf("%s is listed twice", name)
			}
			seen[name] = true
			if V14.Ops[name] == nil {
				t.Errorf("%s is not in the generated table", name)
			}
		}
	}
	if len(seen) != 200 || len(V14.Ops) != 200 {
		t.Fatalf("%d documented, %d generated", len(seen), len(V14.Ops))
	}
}

func parse(src string) []Ins {
	var code []Ins
	for _, line := range strings.Split(src, ";") {
		f := strings.Fields(line)
		if name, ok := strings.CutSuffix(f[0], ":"); ok {
			code = append(code, Ins{Label: name})
			continue
		}
		code = append(code, Ins{Op: f[0], Imm: f[1:]})
	}
	return code
}

func TestCheck(t *testing.T) {
	subs := map[string]Signature{"f": {In: []Kind{Word}, Out: []Kind{Bytes}}}
	for _, tc := range []struct{ src, err string }{
		{"pushint 1; return", ""},
		{"pushint 1; bz a; pushint 2; b c; a:; pushint 3; c:; return", ""},
		{"pushint 1; callsub f; log; pushint 1; return; f:; itob; retsub", ""},
		{"pushbytess 0x01 0x02; txna ApplicationArgs 0; match a a; err; a:; pushint 1; return", ""},
		{"txn Sender; log; pushint 1; return", ""},
		{"a:; b a", ""},
		{"load 0; itob; log; pushint 1; return", ""}, // unknown kinds are accepted
		{"pushint 1; pushbytes 0x01; dig 1; itob; log; log; return", ""},
		{"pushbytes 0x01; pushint 1; uncover 1; log; return", ""},
		{"pushint 0; switch a a; pushint 1; return; a:; err", ""},
		{"pushint 1", "runs past"},
		{"pushint 1; pushbytes 0x01; dig 0; return", "want u, got b"},
		{"pushbytes 0x01; pushint 1; uncover 1; return", "want u, got b"},
		{"pushint 1; dig 1; err", "depth"},
		{"pushint 1; uncover 1; err", "depth"},
		{"pushint 1; pushbytes 0x01; cover 1; return", ""},
		{"pushbytes 0x01; pushint 1; pushint 2; cover 2; pop; log; return", ""},
		{"pushbytes 0x01; pushint 1; cover 0; return", ""},
		{"pushbytes 0x01; pushint 1; cover 1; return", "want u, got b"},
		{"pushint 1; cover 1; err", "depth"},
		{"cover 0; err", "depth"},
		{"pushint 1; pushint 2; cover 255; err", "depth"},
		{"pushbytes 0x01; dupn 2; log; log; log; pushint 1; return", ""},
		{"pushint 1; dupn 2; pop; pop; pop; pop; err", "empty stack"},
		{"dupn 0; err", "empty stack"},
		{"pushint 1; pushbytes 0x01; dup; popn 2; return", ""},
		{"pushint 1; popn 2; err", "depth"},
		{"pushint 1; frame_dig 0; return", "not checked"},
		{"pushbytes 0x01; switch a; a:; err", "want u, got b"},
		{"itob; return", "empty stack"},
		{"pushbytes 0x01; return", "want u, got b"},
		{"pushint 1; log; err", "want b, got u"},
		{"txn Fee; log; err", "want b, got u"},
		{"txn Nope; err", "unknown field"},
		{"txn; err", "missing field"},
		{"pushbytes 0x01; itxn_field Note; pushint 1; itxn_field Amount; gitxna 0 Logs 1; btoi; return", ""},
		{"pushbytes 0x01; itxn_field Amount; err", "want u, got b"},
		{"pushint 1; itxn_field Note; err", "want b, got u"},
		{"pushint 1; itxn_field Lease; err", "unknown field"},
		{"gitxn 0 Fee; log; err", "want b, got u"},
		{"arg 0; err", "not available"},
		{"nope", "not available"},
		{"b a", "missing target"},
		{"a:; err; a:; err", "duplicate label"},
		{"pushint 1; bz a; pushint 2; a:; pushint 3; return", "joins"},
		{"a:; pushint 1; b a", "joins"},
		{"pushint 1; callsub f; return; f:; itob; retsub", "want u, got b"},
		{"pushint 1; callsub f; err; f:; retsub", "result 0"},
		{"pushint 1; callsub f; err; f:; itob; dup; retsub", "wrong result count"},
		{"pushint 1; retsub", "wrong result count"},
		{"pushint 1; callsub g; err; g:; retsub", "unknown subroutine"},
		{"pushbytes 0x00; pushint 1; match a; err; a:; err", "want u, got b"},
		{"pushint 1; pushint 2; bury 2; return", "depth"},
		{strings.Repeat("pushint 1; ", 257) + "match" + strings.Repeat(" a", 256) + "; a:; err", "labels"},
		{strings.Repeat("pushint 1; ", 1001) + "return", "stack entries"},
	} {
		err := Check(parse(tc.src), subs)
		if tc.err == "" && err != nil || tc.err != "" && (err == nil || !strings.Contains(err.Error(), tc.err)) {
			t.Errorf("%.60s: %v, want %q", tc.src, err, tc.err)
		}
	}
}

func TestCheckMode(t *testing.T) {
	for _, tc := range []struct {
		src     string
		app, ok bool // allowed for an application and for a signature
	}{
		{"arg 0; pop; err", false, true},
		{"arg_1; pop; err", false, true},
		{"pushbytes 0x00; log; err", true, false},
		{"global Round; pop; err", true, false},
		{"global GroupSize; pop; err", true, true},
		{"txn LastLog; pop; err", true, false},
		{"txn RekeyTo; pop; err", true, true},
	} {
		if app, sig := CheckMode(AppMode, parse(tc.src), nil), CheckMode(SignatureMode, parse(tc.src), nil); (app == nil) != tc.app || (sig == nil) != tc.ok {
			t.Errorf("%s: %v, %v", tc.src, app, sig)
		}
	}
}

// The optimizer may drop, move and repeat what this list names.
func TestPure(t *testing.T) {
	for name, fields := range pure {
		op := Ops[name]
		if op == nil || !op.Allows(AppMode, nil) || len(op.Out) == 0 {
			t.Fatal("no such operation", name)
		}
		for _, f := range strings.Fields(fields) {
			if _, ok := op.Fields[f]; !ok || !op.Allows(AppMode, []string{f}) || !Pure(name, []string{f}) {
				t.Error("no such field", name, f)
			}
		}
	}
	for _, in := range parse("global OpcodeBudget; +; btoi; txna Accounts 0; app_global_get; txn CreatedAssetID; txn Logs; load 1; balance") {
		if Pure(in.Op, in.Imm) {
			t.Error("can fail or observe a change:", in.Op, in.Imm)
		}
	}
}

// Programs for both targets share one table of kinds, modes and encodings, so
// the tables may differ only in prices, limits and three missing instructions.
func TestTargets(t *testing.T) {
	var missing, limited []string
	for name, now := range V14.Ops {
		old := V13().Ops[name]
		if old == nil {
			missing = append(missing, name)
			continue
		}
		if old.Limit > 0 {
			limited = append(limited, name)
		}
		same := old.Code == now.Code && slices.Equal(old.Imm, now.Imm) && slices.Equal(old.In, now.In) && old.modes == now.modes &&
			slices.Equal(old.Out, now.Out) && maps.Equal(old.Codes, now.Codes) && maps.Equal(old.Types, now.Types) && maps.Equal(old.limits, now.limits)
		if same == (name == "falcon_verify") || V13().Has(name, now.Imm[:0]) != same {
			t.Errorf("%s: %+v in 13, %+v in 14", name, old, now)
		}
		if now.Limit > 0 {
			t.Errorf("%s has a limit", name)
		}
	}
	slices.Sort(missing)
	slices.Sort(limited)
	if got := strings.Join(missing, " "); got != "bmodexp mldsa_verify sumhash512" {
		t.Error(got)
	}
	if got := strings.Join(limited, " "); got != "b!= b% b* b+ b- b/ b< b<= b== b> b>= bsqrt" {
		t.Error(got)
	}
	// Version 13 has one key size and no byte for it.
	code := parse("falcon_verify FalconDet1024")
	old, _, err := V13().Encode(code)
	now, _, other := V14.Encode(code)
	if err != nil || other != nil || string(old) != "\x0d\x85" || string(now) != "\x0e\x85\x00" {
		t.Errorf("%x %v, %x %v", old, err, now, other)
	}
	back, _, err := V13().Decode(old)
	if err != nil || len(back) != 1 || strings.Join(back[0].Imm, " ") != "FalconDet1024" || !strings.HasSuffix(V13().Text(code), "\nfalcon_verify\n") {
		t.Error(back, err)
	}
	if !V13().Has("falcon_verify", []string{"FalconDet1024"}) || V13().Has("falcon_verify", []string{"FalconDet512"}) || !V14.Has("falcon_verify", []string{"FalconDet512"}) {
		t.Error("wrong key sizes")
	}
	if _, _, err := V13().Encode(parse("falcon_verify FalconDet512")); err == nil {
		t.Error("encoded a key size that version 13 lacks")
	}
	if len(V13().Ops) != 197 || !V13().Limited || V14.Limited || For(12) != nil {
		t.Error("wrong targets")
	}
}
