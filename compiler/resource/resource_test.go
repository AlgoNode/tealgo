package resource

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler/avm"
)

// listing reads instructions separated by semicolons. A label may say how many
// turns its loop has, as in top*3: or u if nobody knows. An n behind that means
// that the first test holds the limit of an index, as in top*un8: with steps of
// 8, and a - that a word counts them down.
func listing(s string) (code []avm.Ins) {
	for i, line := range strings.Split(s, ";") {
		f := strings.Fields(line)
		in := avm.Ins{Span: avm.Span{Start: i, End: i + 1}}
		if name, ok := strings.CutSuffix(f[0], ":"); ok {
			label, turns, _ := strings.Cut(name, "*")
			in.Label = label
			turns, by, limited := strings.Cut(turns, "n")
			if limited {
				in.Counts = 1
			}
			if by != "" {
				in.Counts, _ = strconv.ParseUint(by, 10, 64)
			}
			turns, in.Falls = strings.CutSuffix(turns, "-")
			if in.Turns, _ = strconv.ParseUint(turns, 10, 64); turns == "u" {
				in.Turns, in.Span = avm.Unbounded, avm.Span{}
			}
		} else {
			in.Op, in.Imm = f[0], f[1:]
		}
		code = append(code, in)
	}
	return code
}

func describe(t *testing.T, code []avm.Ins, calls ...Call) string {
	t.Helper()
	got, err := json.Marshal(Analyze(avm.V14, code, calls, avm.AppMode, func(a [32]byte) string { return "account " + string(a[:1]) }))
	if err != nil {
		t.Fatal(err)
	}
	return string(got)
}

// Every number here was worked out by hand.
func TestBounds(t *testing.T) {
	plain := func(cost, calls, stack, scratch int) string {
		return fmt.Sprintf(`{"calls":%d,"cost":%d,"scratch":%d,"stack":%d}`, calls, cost, scratch, stack)
	}
	unknown := func(at, scratch int) string {
		why := fmt.Sprintf(`{"at":[%d,%d],"unknown":"a loop without a known bound"}`, at, at+1)
		return fmt.Sprintf(`{"calls":%s,"cost":%s,"scratch":%d,"stack":2}`, why, why, scratch)
	}
	const turn = "load 0; pushint 1; +; store 0; b top; end:; pushint 1; return"
	rise := strings.Replace(turn, "pushint 1; +", "pushint 4; +", 1)
	const from = "txn FirstValid; store 0; load 0; pushint 3; >=; assert; txn Fee; store 1; load 1; "
	const number = "load 1; pushint 0; extract_uint16; "
	const few = "txna ApplicationArgs 1; store 1; " + number + "pushint 3; <=; assert; "
	long := strings.Repeat("ab", 65)
	for _, c := range []struct{ name, code, want string }{
		{"line", "pushint 1; return", plain(2, 1, 1, 0)},
		{"known length", "pushbytes 0x" + long + "; sha256; pop; pushint 1; return", plain(1+10+3, 1, 1, 0)},
		{"longest value", "txn Note; dup; b+; dup; concat; sha256; pop; pushint 1; return", plain(1+1+130+1+1+72+3, 1, 2, 0)},
		{"longer second operand", "pushbytes 0x; txn Note; b+; pop; pushint 1; return", plain(1+1+130+3, 1, 2, 0)},
		{"longer arm first", "txn Fee; bz other; pushbytes 0x" + long + "; b end; other:; pushbytes 0x; end:; sha256; len; return", plain(2+2+10+2, 1, 1, 0)},
		{"longer arm last", "txn Fee; bz other; pushbytes 0x; b end; other:; pushbytes 0x" + long + "; end:; sha256; len; return", plain(2+2+10+2, 1, 1, 0)},
		{"argument", "txna ApplicationArgs 1; sha256; pop; pushint 1; return", plain(1+72+3, 1, 1, 0)},
		{"length of a point", "txna ApplicationArgs 1; dup; ec_add BLS12_381g2; mimc BN254Mp110; pop; pushint 1; return", plain(2+290+10+6*550+3, 6, 2, 0)},
		{"length of decoded text", "txna ApplicationArgs 1; base64_decode URLEncoding; sha256; pop; pushint 1; return", plain(1+257+56+3, 1, 1, 0)},
		{"assert teaches a length", "txna ApplicationArgs 1; dup; len; pushint 64; <=; assert; sha256; pop; pushint 1; return",
			plain(6+9+3, 1, 3, 0)},
		{"assert teaches a stored copy", "txna ApplicationArgs 1; store 5; load 5; len; pushint 64; ==; assert; load 5; sha256; pop; pushint 1; return",
			plain(8+9+3, 1, 2, 1)},
		{"dear arm first", "txn Fee; bz other; pushbytes 0x; sha512; pop; b end; other:; pushint 1; pop; end:; pushint 1; return",
			plain(2+13+2, 1, 1, 0)},
		{"dear arm last", "txn Fee; bz other; pushint 1; pop; b end; other:; pushbytes 0x; sha512; pop; end:; pushint 1; return",
			plain(2+12+2, 1, 1, 0)},
		{"branch never taken", "pushint 0; bnz other; pushint 1; return; other:; pushbytes 0x; sha512; pop; pushint 1; return", plain(4, 1, 1, 0)},
		{"impossible assertion", "pushint 0; assert; pushbytes 0x; sha512; pop; pushint 1; return", plain(2, 1, 1, 0)},
		{"failure costs too", "txn Fee; bz bad; pushint 1; return; bad:; pushbytes 0x; sha512; pop; err", plain(2+13, 1, 1, 0)},
		{"labels of match", "pushint 1; pushint 2; txn Fee; match a b; a:; b:; pushint 1; return", plain(3+5+2, 1, 3, 0)},
		{"switch", "txn Fee; switch a b; pushint 1; return; a:; pushint 1; return; b:; pushbytes 0x; sha512; pop; pushint 1; return",
			plain(1+1+12+2, 1, 1, 0)},
		{"both sides decide", "txna ApplicationArgs 1; pushbytes 0x01; b+; pop; pushint 1; return", plain(1+1+2+128+3, 1, 2, 0)},

		// The test of the head runs once more than the body.
		{"loop", "pushint 0; store 0; top*3:; load 0; pushint 3; <; bz end; load 0; pushint 1; +; store 0; b top; end:; pushint 1; return",
			plain(2+3*9+4+2, 1, 2, 1)},
		{"loop with a costly exit", "pushint 0; store 0; top*3:; load 0; pushint 3; <; bz end; txn Fee; bz next; pushbytes 0x; sha512; pop; b end;" +
			"next:; load 0; pushint 1; +; store 0; b top; end:; pushint 1; return", plain(2+2*11+6+13+2, 1, 2, 1)},
		{"loop that tests last", "top*3:; pushbytes 0x; sha512; pop; txn Fee; bnz top; pushint 1; return", plain(4*14+2, 1, 1, 0)},
		{"loop with a branch first", "top*3:; txn Fee; bz a; pushint 1; pop; a:; txn Fee; bnz top; pushint 1; return", plain(4*6+2, 1, 1, 0)},
		{"nested loops", "top*3:; txn Fee; bz end; in*5:; txn Fee; bz top; b in; end:; pushint 1; return", plain(3*(2+5*3+2)+2+2, 1, 1, 0)},
		{"loop that counts down", "pushbytes 0x010203; len; store 0; top*9-:; load 0; bz end; load 0; pushint 1; -; store 0; b top; end:; pushint 1; return",
			plain(3+3*7+2+2, 1, 2, 1)},
		{"loop with a lower limit", "pushbytes 0x010203; len; store 0; top*2-:; load 0; bz end; load 0; pushint 1; -; store 0; b top; end:; pushint 1; return",
			plain(3+2*7+2+2, 1, 2, 1)},
		{"loop with two starts", "txn Fee; bz b; pushint 5; store 0; b top; b:; pushint 3; store 0; top*9-:; load 0; bz end; load 0; pushint 1; -; store 0; b top; end:; pushint 1; return",
			plain(5+5*7+2+2, 1, 2, 1)},
		{"loop that tests another word", "pushint 3; store 0; top*9-:; load 0; load 0; bz end; pushint 1; -; store 0; b top; end:; return",
			plain(2+9*7+3+1, 1, 2, 1)},
		{"loop without a bound", "top:; txn Fee; bnz top; pushint 1; return",
			`{"calls":{"at":[1,2],"unknown":"a loop without a known bound"},"cost":{"at":[1,2],"unknown":"a loop without a known bound"},"scratch":0,"stack":1}`},
		{"two entries", "txn Fee; bnz b; a*3:; pushint 1; pop; b*3:; txn Fee; bnz a; pushint 1; return",
			`{"calls":{"at":[3,4],"unknown":"a loop without a known bound"},"cost":{"at":[3,4],"unknown":"a loop without a known bound"},"scratch":0,"stack":1}`},

		{"loop with a limit", "txn Fee; store 1; load 1; pushint 3; <=; assert; pushint 0; store 0; top*un:; load 0; load 1; <; bz end;" + turn,
			plain(8+3*9+4+2, 1, 2, 2)},
		{"loop with a limit in front", "txn Fee; store 1; load 1; pushint 3; <=; assert; pushint 0; store 0; top*un:; load 1; load 0; >; bz end;" + turn,
			plain(8+3*9+4+2, 1, 2, 2)},
		{"loop with a limit in known bytes", "pushbytes 0x02; btoi; store 1; pushint 0; store 0; top*un:; load 0; load 1; <; bz end;" + turn,
			plain(5+2*9+4+2, 1, 2, 2)},
		{"loop with a limit that nobody checked", "txn Fee; store 1; pushint 0; store 0; top*un:; load 0; load 1; <; bz end;" + turn, unknown(5, 2)},
		// From 3 on in steps of 4 there are 3 and 7 below 9, and 11 below 12.
		{"loop with a start and a step", from + "pushint 9; <=; assert; top*un4:; load 0; load 1; <; bz end;" + rise, plain(12+2*9+4+2, 1, 2, 2)},
		{"loop with a start and a step up to its limit", from + "pushint 11; <=; assert; top*un4:; load 0; load 1; <; bz end;" + rise, plain(12+2*9+4+2, 1, 2, 2)},
		{"loop with a start and a step past its limit", from + "pushint 12; <=; assert; top*un4:; load 0; load 1; <; bz end;" + rise, plain(12+3*9+4+2, 1, 2, 2)},
		{"loop with a start and a step, limit in front", from + "pushint 12; <=; assert; top*un4:; load 1; load 0; >; bz end;" + rise, plain(12+3*9+4+2, 1, 2, 2)},
		{"loop with a start that nobody checked", "txn FirstValid; store 0; txn Fee; store 1; load 1; pushint 9; <=; assert; top*un4:; load 0; load 1; <; bz end;" + rise, plain(8+3*9+4+2, 1, 2, 2)},
		{"loop with a step and no limit", "txn FirstValid; store 0; txn Fee; store 1; top*un4:; load 0; load 1; <; bz end;" + rise, unknown(5, 2)},
		{"loop that nobody counts and tests a word", "pushint 3; store 0; top*u:; load 0; bz end; b top; end:; pushint 1; return",
			strings.Replace(unknown(3, 1), `"stack":2`, `"stack":1`, 1)},
		{"loop with a huge limit", "pushint 0; store 0; top*9223372036854775813:; load 0; pushint 3; <; bz end;" + turn,
			`{"calls":{"at":[0,0],"unknown":"more than 2^53"},"cost":{"at":[0,0],"unknown":"more than 2^53"},"scratch":1,"stack":2}`},
		{"loop without a limit", "pushint 0; store 0; top*u:; load 0; pushint 3; <; bz end;" + turn, unknown(3, 1)},
		{"limit at a shared start", "pushint 0; store 0; top*0n:; load 0; pushint 3; <; bz end;" + turn, unknown(3, 1)},
		{"loop over an array", few + "pushint 0; store 0; top*un:; load 0; " + number + "<; bz end;" + turn, plain(10+3*11+6+2, 1, 3, 2)},
		{"loop over the second number", few + "pushint 0; store 0; top*un:; load 0; load 1; pushint 2; extract_uint16; <; bz end;" + turn,
			plain(10+math.MaxUint16*11+6+2, 1030, 3, 2)},
		{"loop over one of two arrays", few + "txn Fee; bz on; txna ApplicationArgs 2; store 1; on:; pushint 0; store 0; top*un:; load 0; " + number + "<; bz end;" + turn,
			plain(14+math.MaxUint16*11+6+2, 1030, 3, 2)},
		{"subroutine", "callsub f; callsub f; pushint 1; return; f:; pushbytes 0x; sha512; pop; retsub", plain(2*(1+13)+2, 1, 1, 0)},
		{"callers with different lengths", "pushbytes 0x; callsub f; pop; pushbytes 0x" + long + "; callsub f; return; f:; sha256; len; retsub",
			plain(3+3+(8+2)+(10+2), 1, 1, 0)},
		{"subroutine that fails", "txn Fee; bz end; callsub f; pushbytes 0x; sha512; pop; end:; pushint 1; return; f:; err", plain(4, 1, 1, 0)},
		{"depth below a subroutine", "pushint 1; pushint 2; callsub f; pop; return; f:; pushint 1; pushint 1; pop; pop; retsub", plain(10, 1, 4, 0)},
		{"recursion", "f:; callsub f; pushint 1; return", `{"at":[0,1],"unknown":"a subroutine calls itself"}`},

		// The optimizer writes these.
		{"pools", "intcblock 0 64; bytecblock 0x 0x" + long + "; bytec_1; sha256; pop; bytec 0; sha256; pop; intc_1; return", plain(2+12+10+2, 1, 1, 0)},
		{"pool in the middle", "pushint 1; intcblock 1; return", `{"at":[1,2],"unknown":"constants change while the program runs"}`},
		{"moves", "pushbytes 0x; pushbytes 0x" + long + "; swap; sha256; pop; sha256; pop; pushint 1; return", plain(3+9+11+2, 1, 2, 0)},
		{"deep copy", "pushbytes 0x" + long + "; pushint 1; pushint 2; dig 2; sha256; return", plain(4+10+1, 1, 4, 0)},
		{"deep move", "pushbytes 0x" + long + "; pushint 1; pushint 2; uncover 2; sha256; return", plain(4+10+1, 1, 3, 0)},
		{"overwrite", "pushbytes 0x" + long + "; pushbytes 0x; pushint 2; swap; bury 2; pop; sha256; return", plain(6+8+1, 1, 3, 0)},
		{"unanalyzed", "pushint 1; pushint 2; cover 1; return", `{"at":[2,3],"unknown":"cover is not analyzed"}`},
		{"computed slot", "pushint 1; loads; return", `{"at":[1,2],"unknown":"loads is not analyzed"}`},

		{"logs", "pushbytes 0x0102; log; txna ApplicationArgs 0; dup; len; pushint 9; <; assert; log; pushint 1; return",
			`{"calls":1,"cost":11,"logBytes":10,"logs":2,"scratch":0,"stack":3}`},
		{"inner call", "itxn_begin; pushint 1; itxn_field TypeEnum; itxn_next; pushint 6; itxn_field TypeEnum; pushint 7; itxn_field ApplicationID; itxn_submit; pushint 1; return",
			`{"applications":{"constant":[7]},"calls":1,"cost":11,"costBeforeCall":9,"inner":2,"scratch":0,"stack":1}`},
		{"maybe an inner call", "itxn_begin; txn Fee; bz on; pushint 6; itxn_field TypeEnum; on:; itxn_submit; pushint 1; return",
			`{"calls":1,"cost":8,"costBeforeCall":8,"inner":1,"scratch":0,"stack":1}`},
		{"type set again", "itxn_begin; pushint 6; itxn_field TypeEnum; pushint 1; itxn_field TypeEnum; itxn_submit; pushint 1; return",
			`{"calls":1,"cost":8,"costBeforeCall":8,"inner":1,"scratch":0,"stack":1}`},
		{"type set again to a call", "itxn_begin; pushbytes 0x706179; itxn_field Type; pushbytes 0x6170706c; itxn_field Type; itxn_submit; pushint 1; return",
			`{"calls":1,"cost":8,"costBeforeCall":6,"inner":1,"scratch":0,"stack":1}`},
		{"call before another member", "itxn_begin; pushint 6; itxn_field TypeEnum; itxn_next; pushint 1; itxn_field TypeEnum; itxn_submit; pushint 1; return",
			`{"calls":1,"cost":9,"costBeforeCall":7,"inner":2,"scratch":0,"stack":1}`},
		{"payment after a call", "itxn_begin; pushint 6; itxn_field TypeEnum; itxn_submit; itxn_begin; pushint 1; itxn_field TypeEnum; itxn_submit; pushint 1; return",
			`{"calls":1,"cost":10,"costBeforeCall":4,"inner":2,"scratch":0,"stack":1}`},
		{"references", "txn Sender; balance; txna Accounts 1; balance; pushbytes 0x" + strings.Repeat("41", 32) + "; balance; global CreatorAddress; balance; txn Fee; asset_params_get AssetTotal; return",
			`{"accounts":{"constant":["account A"],"unknown":[[7,8]]},"assets":{"unknown":[[9,10]]},"calls":1,"cost":11,"scratch":0,"stack":6}`},
		{"boxes", "pushbytes 0x61; pushint 9; box_create; pop; pushbytes 0x703a; txn Sender; concat; pushbytes 0x0102; box_put; txn Note; box_del; return",
			`{"boxes":{"count":3,"names":["61"],"prefixes":["703a"],"read":{"unknown":"the size of existing boxes"},"unknown":[[10,11]],"written":11},"calls":1,"cost":12,"scratch":0,"stack":2}`},
	} {
		if got := describe(t, listing(c.code)); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}
}

// The node checks the length of a value only when it is on the stack. With a
// surcharge a transaction may carry 16,384 bytes of arguments and a note of
// 4,096, so whatever it brings can fill a value.
func TestLongInputs(t *testing.T) {
	for _, code := range []string{
		"txna ApplicationArgs 1", "pushint 1; txnas ApplicationArgs", "gtxna 1 ApplicationArgs 1", "pushint 1; gtxnas 1 ApplicationArgs", "pushint 1; gtxnsa ApplicationArgs 1",
		"pushint 1; pushint 1; gtxnsas ApplicationArgs", "txn Note", "gtxn 1 Note", "pushint 1; gtxns Note", "arg 1", "pushint 1; args",
		"itxna ApplicationArgs 1", "pushint 1; itxnas ApplicationArgs", "itxn Note", "itxn LastLog", "gitxna 1 ApplicationArgs 1", "gload 1 1",
		"txna ApprovalProgramPages 0", "pushbytes 0x; box_get; pop",
	} {
		for _, call := range []Call{{}, {Routed: true, Selector: "\x01\x02\x03\x04"}} {
			got := describe(t, listing(code+"; log; pushint 1; return"), call)
			if !strings.Contains(got, `"logBytes":4096,`) {
				t.Errorf("%s: %s", code, got)
			}
		}
	}
}

// What is known about the call decides which branches count.
func TestCalls(t *testing.T) {
	code := listing("txn NumAppArgs; bz bare; pushbytes 0x01020304; pushbytes 0x05060708; txna ApplicationArgs 0; match one two; err;" +
		"one:; txn OnCompletion; pushint 0; ==; assert; pushint 1; return; two:; pushbytes 0x; sha512; pop; pushint 1; return;" +
		"bare:; txn ApplicationID; bz create; pushint 1; return; create:; pushbytes 0x; keccak256; pop; pushint 1; return")
	one, two := Call{Routed: true, Selector: "\x01\x02\x03\x04"}, Call{Routed: true, Selector: "\x05\x06\x07\x08"}
	for i, c := range []struct {
		calls []Call
		cost  int
	}{
		{nil, 2 + 3 + 5 + 14},
		{[]Call{one}, 10 + 6},
		{[]Call{two}, 10 + 14},
		{[]Call{one, two}, 10 + 14},
		{[]Call{{Routed: true, Selector: one.Selector, Phased: true, Action: 1}}, 10 + 4},
		{[]Call{{Routed: true, Selector: "none"}}, 11},
		{[]Call{{Routed: true}}, 4 + 18},
		{[]Call{{Routed: true, Phased: true}}, 4 + 2},
		{[]Call{{Routed: true, Phased: true, Create: true}}, 4 + 18},
	} {
		if got := describe(t, code, c.calls...); !strings.Contains(got, fmt.Sprintf(`"cost":%d,`, c.cost)) {
			t.Errorf("%d: want cost %d: %s", i, c.cost, got)
		}
	}
}

// A subroutine does not learn what its callers keep out of its reach, so that
// many of them do not count as many states. What it can use, change or learn
// about must stay exact. A path to dear costs 76 units more than the others.
func TestCallers(t *testing.T) {
	const (
		dear  = "; dear:; txna ApplicationArgs 1; sha256; pop; pushint 1; return; "
		end   = "pushint 1; return" + dear
		short = "len; pushint 4; <=; "
		hash  = "sha256; pop; pushint 1; return; "
	)
	kept, stacked := "", ""
	for i := range maxInputs + 6 {
		kept += fmt.Sprintf("pushint %d; store 1; pushint 0; callsub h; ", i)
		stacked += fmt.Sprintf("pushint %d; pushint 0; callsub h; pop; ", i)
	}
	for _, c := range []struct {
		name, code string
		cost       int
	}{
		{"many values in a slot", kept + end + "h:; bnz dear; retsub", (maxInputs+6)*6 + 2},
		{"many values on the stack", stacked + end + "h:; bnz dear; retsub", (maxInputs+6)*6 + 2},
		{"slot read below", "pushint 1; store 1; callsub h; " + end + "h:; load 1; bz dear; retsub", 3 + 3 + 2},
		{"slot read two calls below", "pushint 1; store 1; callsub h; " + end + "h:; callsub g; retsub; g:; load 1; bz dear; retsub", 3 + 5 + 2},
		{"slot written below", "pushint 1; store 1; callsub h; load 1; bz dear; " + end + "h:; pushint 0; store 1; retsub", 3 + 3 + 2 + 76},
		{"slot written two calls below", "pushint 1; store 1; callsub h; load 1; bz dear; " + end + "h:; callsub g; retsub; g:; pushint 0; store 1; retsub", 3 + 5 + 2 + 76},
		{"entry read below", "pushint 1; pushint 0; callsub h; " + end + "h:; dig 1; bz dear; retsub", 3 + 3 + 2},
		{"entry read behind a push", "pushint 1; pushint 0; callsub h; " + end + "h:; pushint 0; dig 2; bz dear; pop; retsub", 3 + 5 + 2},
		{"entry read by uncover", "pushint 1; pushint 0; callsub h; " + end + "h:; uncover 1; bz dear; retsub", 3 + 3 + 2},
		{"entry read by swap", "pushint 1; pushint 0; callsub h; " + end + "h:; swap; bz dear; retsub", 3 + 3 + 2},
		{"entry read by match", "pushint 2; pushint 0; pushint 1; callsub h; pop; " + end + "h:; match dear; retsub", 4 + 4 + 1 + 2},
		{"entry read two calls below", "pushint 1; pushint 0; callsub h; " + end + "h:; callsub g; retsub; g:; dig 1; bz dear; retsub", 3 + 5 + 2},
		{"entry read behind a call", "pushint 1; pushint 0; callsub h; " + end + "h:; callsub g; bz dear; retsub; g:; pop; retsub", 3 + 5 + 2},
		{"entry changed below", "pushint 1; pushint 0; callsub h; pop; bz dear; " + end + "h:; pushint 0; bury 2; retsub", 3 + 3 + 2 + 76},
		{"code behind a call that never returns", "pushint 1; pushint 0; callsub h; " + end + "h:; txn Fee; bnz join; pushint 7; pushint 7; callsub g; join:; dig 1; bnz dear; retsub; g:; pop; pop; err",
			3 + 2 + 2 + 76},
		{"code that is not analyzed and never runs", "callsub h; " + end + "h:; pushint 0; bnz odd; retsub; odd:; pushint 1; dupn 2; pop; pop; pop; retsub", 1 + 3 + 2},
		{"copy in a slot learns", "txna ApplicationArgs 1; dup; store 1; callsub h; load 1; " + hash + "h:; " + short + "assert; retsub", 4 + 5 + 1 + 9 + 3},
		{"copy on the stack learns", "txna ApplicationArgs 1; dup; callsub h; " + hash + "h:; " + short + "assert; retsub", 3 + 5 + 9 + 3},
		{"copy of a slot learns", "txna ApplicationArgs 1; dup; store 1; callsub h; " + hash + "h:; load 1; " + short + "assert; retsub", 4 + 6 + 9 + 3},
		{"earlier result in a slot", "pushint 1; callsub h; store 1; pushint 2; callsub h; " + short + "assert; load 1; " + hash + "h:; txnas ApplicationArgs; retsub",
			5 + 4 + 4 + 1 + 72 + 3},
		{"earlier result on the stack", "pushint 1; callsub h; pushint 2; callsub h; " + short + "assert; " + hash + "h:; txnas ApplicationArgs; retsub",
			4 + 4 + 4 + 72 + 3},
		{"earlier result of two calls below", "pushint 1; callsub h; store 1; pushint 2; callsub h; " + short + "assert; load 1; " + hash +
			"h:; callsub g; retsub; g:; txnas ApplicationArgs; retsub", 7 + 6 + 4 + 1 + 72 + 3},
		{"test of an earlier result", "pushint 1; callsub h; " + short + "store 1; pushint 2; callsub h; load 1; assert; " + hash + "h:; txnas ApplicationArgs; retsub",
			4 + 4 + 4 + 2 + 72 + 3},
	} {
		if got := describe(t, listing(c.code)); !strings.Contains(got, fmt.Sprintf(`"cost":%d,`, c.cost)) {
			t.Errorf("%s: want cost %d: %s", c.name, c.cost, got)
		}
	}
}

// A subroutine that could use what the analysis hides from it has no bounds.
func TestHidden(t *testing.T) {
	const end = "pushint 1; return; dear:; txna ApplicationArgs 1; sha256; pop; pushint 1; return; "
	for _, c := range []struct{ name, code, want string }{
		{"calls in a circle that never happen", "callsub g; pushint 1; store 1; callsub f; " + end + "f:; callsub g; retsub; g:; pushint 1; bnz go; callsub f; go:; load 1; bnz dear; retsub",
			"a subroutine calls itself"},
		{"height behind code that is not analyzed", "pushint 1; pushint 0; callsub h; " + end + "h:; pushint 1; bnz join; pushint 7; pushint 7; popn 2; join:; dig 1; bnz dear; retsub",
			"a subroutine uses more than was found"},
		{"hidden entry overwritten", "pushint 1; pushint 0; callsub h; pop; bz dear; " + end + "h:; pushint 1; bnz join; pushint 7; pushint 7; popn 2; join:; pushint 0; bury 2; retsub",
			"a subroutine uses more than was found"},
		{"path that would end at a hidden operand", "pushbytes 0x; callsub h; " + end + "h:; pushint 1; bnz join; pushint 7; pushint 7; popn 2; join:; btoi; retsub",
			"a subroutine uses more than was found"},
		{"circle further below", "callsub e; " + end + "e:; callsub f; retsub; f:; callsub g; retsub; g:; pushint 1; bnz go; callsub f; go:; retsub", "a subroutine calls itself"},
	} {
		if got := describe(t, listing(c.code)); !strings.Contains(got, `"unknown":"`+c.want+`"`) {
			t.Errorf("%s: want %s: %s", c.name, c.want, got)
		}
	}
}

// AVM 13 has other prices, and byte math takes 64 bytes. A digit names the
// instruction that can get more.
func TestAVM13(t *testing.T) {
	got, _ := json.Marshal(Analyze(avm.V13(), listing("txna ApplicationArgs 1; sha256; keccak256; pop; pushint 1; return"), nil, avm.AppMode, nil))
	if want := `"cost":169,`; !strings.Contains(string(got), want) {
		t.Errorf("want %s: %s", want, got)
	}
	const arg = "txna ApplicationArgs 1; "
	const short = arg + "dup; len; pushint 64; <=; assert; "
	const stored = "pushbytes 0x6b; pushbytes 0x01; app_global_put; "
	const read = "pushbytes 0x6b; app_global_get; pushbytes 0x01; b+; len; return"
	for _, c := range []struct{ code, want string }{
		{arg + "len; return", ""},
		{arg + "sha256; pushbytes 0x01; b+; len; return", ""},
		{short + "pushbytes 0x01; b+; len; return", ""},
		{short + "pushbytes 0x01; swap; b+; len; return", ""},
		{short + "dup; b*; len; return", ""}, // the result may be longer
		{arg + "dup; len; pushint 65; <=; assert; pushbytes 0x01; b+; len; return", "7"},
		{arg + "pushbytes 0x01; b<; return", "2"},
		{arg + "pushbytes 0x01; swap; b%; len; return", "3"},
		{arg + "bsqrt; len; return", "1"},
		{arg + arg + "b|; len; return", ""},
		{short + "dup; b*; dup; b==; return", "9"},
		{arg + "dup; len; pushint 64; <=; bz end; dup; pushbytes 0x01; b+; pop; end:; pushbytes 0x01; b+; len; return", "12"},
		// Adding nothing drops leading zeros, so the bits count.
		{arg + "dup; bitlen; pushint 512; <=; assert; pushbytes 0x; b+; pushbytes 0x01; b+; len; return", "7"},
		{short + "dup; bitlen; pushint 256; <=; assert; pushbytes 0x; b+; dup; concat; pushbytes 0x01; b+; len; return", ""},
		{short + "dup; bitlen; pushint 257; <=; assert; pushbytes 0x; b+; dup; concat; pushbytes 0x01; b+; len; return", "16"},
		{short + "dup; dup; bitlen; pushint 256; <=; bz end; pushbytes 0x; b+; end:; pushbytes 0x; b+; dup; concat; pushbytes 0x01; b+; len; return", "20"},
		{short + "dup; bitlen; pushint 256; <=; bnz end; end:; pushbytes 0x; b+; dup; concat; pushbytes 0x01; b+; len; return", "17"},
		// A value that the program stored itself is known until some path deletes it.
		{stored + "end:; " + read, ""},
		{stored + "txn Fee; bz end; pushbytes 0x6b; app_global_del; end:; " + read, "11"},
		{stored + "txn Fee; bnz on; b end; on:; pushbytes 0x6b; app_global_del; end:; " + read, "13"},
	} {
		var at []string
		for _, u := range Oversized(avm.V13(), listing(c.code)) {
			at = append(at, strconv.Itoa(u.At.Start))
		}
		if got := strings.Join(at, " "); got != c.want {
			t.Errorf("%s: too long at %q, want %q", c.code, got, c.want)
		}
		if got := Oversized(avm.V14, listing(c.code)); got != nil {
			t.Errorf("%s: %v for AVM 14", c.code, got)
		}
	}
}

// Each seeded error makes a bound too low or drops something. The tests above
// must notice every one.
func TestSeeded(t *testing.T) {
	for _, c := range []struct{ name, file, old, new string }{
		{"loop bound ignored", "resource/paths.go", "product(turns, turn)", "0"},
		{"one turn short", "resource/paths.go", "product(rest, turn)", "product(rest-1, turn)"},
		{"every head taken for a test", "resource/paths.go", "slices.Contains(part, to[0]) != slices.Contains(part, to[1])", "true"},
		{"loop without a bound accepted", "resource/paths.go", "turns == 0 ||", ""},
		{"loop without a limit accepted", "resource/paths.go", "turns == avm.Unbounded)", "turns == avm.Unbounded-1)"},
		{"limit from the index", "resource/flow.go", "avm.Rounds(index.lo, limit.hi, n.counts)", "index.lo"},
		{"limit in front from the index", "resource/flow.go", "index, limit = t.b, t.a", "index, limit = t.a, t.b"},
		{"limit at a shared start", "resource/flow.go", "min(n.turns, avm.Rounds(index.lo, limit.hi, n.counts))", "avm.Rounds(index.lo, limit.hi, n.counts)"},
		{"start one too high", "resource/flow.go", "avm.Rounds(index.lo,", "avm.Rounds(index.lo+1,"},
		{"step twice as long", "resource/flow.go", "limit.hi, n.counts)", "limit.hi, 2*n.counts)"},
		{"every loop that counts rises by one more", "resource/flow.go", "counts: r.code[at].Counts,", "counts: r.code[at].Counts + 1,"},
		{"last step not whole", "avm/program.go", "(high-low-1)/by + 1", "(high - low) / by"},
		{"first turn forgotten", "avm/program.go", "(high-low-1)/by + 1", "(high - low - 1) / by"},
		{"every number of an array counts it", "resource/value.go", "y.fixed() && y.lo == 0", "y.fixed()"},
		{"one element forgotten", "resource/flow.go", "v.count = int(hi) + 1", "v.count = int(hi)"},
		{"join keeps the count", "resource/value.go", "a.count == 0 || b.count == 0 || widen", "widen"},
		{"two entries accepted", "resource/paths.go", "busy && len(heads) > 1", "false"},
		{"cheapest path", "resource/paths.go", "out[to] = max(out[to], sum(from, n.sums[which].out))", "out[to] = sum(from, n.sums[which].out)"},
		{"failing paths ignored", "resource/paths.go", "sum.peak = max(sum.peak, here.peak)", "sum.peak = max(sum.peak, here.out)"},
		{"labels of match free", "avm/cost.go", "return p.base + p.chunk*len(imm), nil", "return p.base, nil"},
		{"length ignored", "avm/cost.go", "return p.base + p.chunk*ceil(longest, p.size), nil", "return p.base, nil"},
		{"length rounded down", "avm/cost.go", "(n + by - 1) / by", "n / by"},
		{"first operand only", "avm/cost.go", "longest = max(longest, args[letter-'A'].Max)", "longest = max(longest, args[letter-'A'].Max)\n\t\t\tbreak"},
		{"shortest operand", "avm/cost.go", "args[letter-'A'].Max", "args[letter-'A'].Min"},
		{"callee missing", "resource/flow.go", "n.sums[i].add(p.sums[i])", "_ = i"},
		{"stack of the callee missing", "resource/flow.go", "n.include(&p.usage)", ""},
		{"first caller stands for all", "resource/flow.go", "key := strconv.Itoa(start) + in.key()", "key := strconv.Itoa(start)"},
		{"recursion accepted", "resource/hide.go", "if b.why != nil {", "if b.why != nil {\n\t\treturn &passed{}, nil, nil\n\t}\n\tif false {"},
		{"code behind a call that never returns", "resource/hide.go", "!inner.back", "false"},
		{"hidden value used", "resource/flow.go", "r.blind = r.blind || v.kind == hidden", ""},
		{"hidden operand used", "resource/flow.go", "look(&args[i])", "_ = i"},
		{"hidden entry overwritten", "resource/flow.go", "return look(&s.stack[len(s.stack)-1-i])", "return &s.stack[len(s.stack)-1-i]"},
		{"later paths dropped at a join", "resource/flow.go", "if changed {", "if false {"},
		{"join keeps the first length", "resource/value.go", "max(a.max, b.max), a.data[:n]", "a.max, a.data[:n]"},
		{"assert teaches the opposite", "resource/flow.go", "s.assume(drop(1)[0], true)", "s.assume(drop(1)[0], false)"},
		{"arguments without a surcharge", "resource/flow.go", `from := op + " " + imm[0]`, "from := op + \" \" + imm[0]\n\tif from == \"txna ApplicationArgs\" {\n\t\tv.max = 2048\n\t}"},
		{"last depth counts", "resource/flow.go", "n.stack = max(n.stack, len(s.stack))", "n.stack = len(s.stack)"},
		{"dig reads the wrong entry", "resource/flow.go", "push(*top(depth()))", "push(*top(0))"},
		{"uncover leaves the entry", "resource/flow.go", "append(slices.Delete(s.stack, at, at+1), v)", "append(s.stack, v)"},
		{"budget of a maybe call", "resource/flow.go", "n.in.calls && s.calls, n.in.opens && s.opens", "n.in.calls || s.calls, n.in.opens || s.opens"},
		{"first type counts", "resource/report.go", "s.opens, n.calls = sure, n.calls || sure || !v.fixed()", "s.opens, n.calls = s.opens || sure, n.calls || sure || !v.fixed()"},
		{"earlier member forgotten", "resource/report.go", `in.Op == "itxn_next" && (s.calls || s.opens)`, `false`},
		{"last member forgotten", "resource/report.go", "if s.calls || s.opens {", "if s.calls {"},
		{"log bytes ignored", "resource/report.go", "uint64(args[0].max))\n\tcase \"itxn_begin\"", "0)\n\tcase \"itxn_begin\""},
		{"group counted once", "resource/report.go", `case "itxn_begin", "itxn_next":`, `case "itxn_begin":`},
		{"limit ignored", "resource/flow.go", "v.max > op.Limit", "false"},
		{"limit one too high", "resource/flow.go", "v.max > op.Limit", "v.max > op.Limit+1"},
		{"limit on the shortest operand", "resource/flow.go", "v.max > op.Limit", "v.min > op.Limit"},
		{"limit on the first operand", "resource/flow.go", "range args {\n\t\t\tif v.max", "range args[:1] {\n\t\t\tif v.max"},
		{"bits rounded down", "resource/value.go", "(x.bits+6)/8", "(x.bits-1)/8"},
		{"join keeps unknown bits", "resource/value.go", "a.bits == 0 || b.bits == 0 || widen", "widen"},
		{"price of 14 in 13", "avm/v13.tsv", "sha256\t01\t3\t[]byte\t[32]byte\t-\t35", "sha256\t01\t3\t[]byte\t[32]byte\t-\t8+1/64:A"},
		{"limit missing in 13", "avm/v13.tsv", "b+\ta0\t3\tbigint,bigint", "b+\ta0\t3\t[]byte,[]byte"},
		{"slots of a subroutine forgotten", "resource/hide.go", "b.slots[f.slots[in.Imm[0]]] = true", ""},
		{"slots two calls below forgotten", "resource/hide.go", "b.slots[i] = true", "_ = i"},
		{"code two calls below forgotten", "resource/hide.go", "for pc := range inner.code {\n\t\t\t\tb.code[pc] = true", "for pc := range inner.code {\n\t\t\t\t_ = pc"},
		{"only the last entry in reach", "resource/hide.go", "range in.stack[:below]", "range in.stack[:max(len(in.stack)-1, 0)]"},
		{"height behind a call wrong", "resource/hide.go", "inner.takes+inner.grows", "inner.takes"},
		{"callers count as states", "resource/hide.go", "in.stack[i] = value{kind: hidden}", "_ = i"},
		{"slots of callers count as states", "resource/hide.go", "in.slots[i] = value{kind: hidden}", "_ = i"},
		{"copies learn nothing", "resource/hide.go", "shared[id] = true", ""},
		{"copies of slots learn nothing", "resource/hide.go", "s.slots[i].any(note)", "_ = i"},
		{"identity of an earlier call", "resource/hide.go", "v.id = 0", ""},
		{"test of an earlier call", "resource/hide.go", "v.test = nil", ""},
		{"hidden slot stays hidden", "resource/hide.go", "out.slots[i] = back(v)", "_ = i"},
		{"hidden entry stays hidden", "resource/hide.go", "out.stack[i] = back(v)", "_, _ = i, back"},
		{"unknown references dropped", "resource/report.go", "places[u.kind][u.at] = true", "_ = places"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			file, err := filepath.Abs(filepath.Join("..", c.file))
			if err != nil {
				t.Fatal(err)
			}
			source, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Count(string(source), c.old) != 1 {
				t.Fatalf("%q does not stand once in %s", c.old, c.file)
			}
			dir := t.TempDir()
			broken, overlay := filepath.Join(dir, "broken.go"), filepath.Join(dir, "overlay.json")
			text, _ := json.Marshal(map[string]any{"Replace": map[string]string{file: broken}})
			for name, data := range map[string][]byte{broken: []byte(strings.Replace(string(source), c.old, c.new, 1)), overlay: text} {
				if err := os.WriteFile(name, data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			out, err := exec.Command("go", "test", "-overlay", overlay, "-vet=off", "-p=1", "-run", "^Test(Bounds|LongInputs|Calls|Callers|Hidden|AVM13)$", ".").CombinedOutput()
			if err == nil || !strings.Contains(string(out), "--- FAIL: Test") || strings.Contains(string(out), "panic:") {
				t.Fatalf("not caught: %v\n%s", err, out)
			}
			for _, line := range strings.Split(string(out), "\n") {
				if name, ok := strings.CutPrefix(line, "    resource_test.go:"); ok {
					t.Log("caught by", name)
				}
			}
		})
	}
}
