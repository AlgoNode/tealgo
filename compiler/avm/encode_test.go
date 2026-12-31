package avm

import (
	"encoding/hex"
	"slices"
	"strings"
	"testing"
)

func pops(n int) string { return strings.Repeat("pop; ", n) }

// Bytes written out by hand from docs/AVM14.md and the generated table.
func TestEncode(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{"pushint 1; return", "0e 8101 43"},
		{"pushint 300; pushbytes 0x; pushbytes 0xBEEF", "0e 81ac02 8000 8002beef"},
		{"pushints 1 128; pushbytess 0x01 0x", "0e 8302018001 8202010100"},
		{"txn Sender; global Round; txna ApplicationArgs 2; gtxn 3 Amount", "0e 3100 3206 361a02 330308"},
		{"block BlkTimestamp; ecdsa_verify Secp256r1; frame_dig -1; app_box_get", "0e d101 0501 8bff d406"},
		{"a:; pop; b a; b c; pop; c:; err", "0e 48 4201 4202 48 00"},
		{"callsub a; a:", "0e 8800"},
		{"match a b; a:; pop; b:; err", "0e 8e02 0000 0001 48 00"},
		{"a:; pop; switch a", "0e 48 8d01 fffb"},
		// The label count is one byte even above 127.
		{"match" + strings.Repeat(" a", 200) + "; a:", "0e 8ec8" + strings.Repeat("0000", 200)},
		{"b a; " + pops(63) + "a:", "0e 427e" + strings.Repeat("48", 63)},
		{"b a; " + pops(64) + "a:", "0e 428001" + strings.Repeat("48", 64)},
		{"a:; " + pops(64) + "b a", "0e" + strings.Repeat("48", 64) + "427f"},
		{"a:; " + pops(65) + "b a", "0e" + strings.Repeat("48", 65) + "428101"},
	} {
		code := parse(strings.TrimSuffix(tc.src, "; "))
		got, at, err := V14.Encode(code)
		if want := strings.ReplaceAll(tc.want, " ", ""); err != nil || hex.EncodeToString(got) != want {
			t.Errorf("%.60s: %x %v, want %s", tc.src, got, err, want)
			continue
		}
		if len(at) != len(code)+1 || at[0] != 1 || at[len(code)] != len(got) {
			t.Errorf("%.60s: program counters %v", tc.src, at)
		}
	}
	if got, _, err := V14.Encode(nil); err != nil || string(got) != "\x0e" {
		t.Errorf("no instructions: %x %v", got, err)
	}
}

func TestEncodeRejects(t *testing.T) {
	for _, tc := range []struct{ src, err string }{
		{"nope", "unknown instruction"},
		{"b a", "missing label"},
		{"match a b; a:", "missing label"},
		{"a:; a:", "duplicate label"},
		{"a:; b a", "itself"},
		{"txn", "0 immediates, want 1"},
		{"txna 0 ApplicationArgs", "unknown field"},
		{"txn Nope", "unknown field"},
		{"load 256", "out of range"},
		{"load -1", "invalid syntax"},
		{"frame_dig 128", "out of range"},
		{"pushint 0x01", "invalid syntax"},
		{"pushint 18446744073709551616", "out of range"},
		{"pushbytes 01", "bad byte constant"},
		{"pushbytes 0x0", "bad byte constant"},
		{"pushbytes 0x" + strings.Repeat("00", 4097), "bad byte constant"},
		{"arg 0", "use arg_0"},
		{"match" + strings.Repeat(" a", 256) + "; a:", "256 labels"},
		{"switch a; " + pops(32768) + "a:", "too far"},
		{"a:; " + pops(32765) + "switch a", "too far"},
		{"b a; " + pops(1<<20) + "a:", "too far"},
		{"a:; " + pops(1<<20+1) + "b a", "too far"},
	} {
		if _, _, err := V14.Encode(parse(tc.src)); err == nil || !strings.Contains(err.Error(), tc.err) {
			t.Errorf("%.60s: %v, want %q", tc.src, err, tc.err)
		}
	}
	for _, src := range []string{"b a; " + pops(1<<20-1) + "a:", "a:; " + pops(1<<20) + "b a"} {
		if _, _, err := V14.Encode(parse(src)); err != nil {
			t.Errorf("%.20s: %v", src, err)
		}
	}
}

func TestDecode(t *testing.T) {
	// pc 1 pushint, 3 txna, 6 frame_dig, 8 b, 10 match, 16 the end
	b, err := hex.DecodeString("0e" + "8101" + "361a02" + "8bff" + "4209" + "8e020000fff3")
	if err != nil {
		t.Fatal(err)
	}
	code, at, err := V14.Decode(b)
	want := parse("pushint 1; L3:; txna ApplicationArgs 2; frame_dig -1; b L3; match L16 L3; L16:")
	if err != nil || V14.Text(code) != V14.Text(want) || !slices.Equal(at, []int{1, 3, 3, 6, 8, 10, 16, 16}) {
		t.Errorf("%v %v\n%s", err, at, V14.Text(code))
	}
}

func TestDecodeRejects(t *testing.T) {
	for _, tc := range []struct{ program, err string }{
		{"", "truncated"},
		{"0d8101", "version 13"},
		{"0eff", "unknown opcode"},
		{"0ed4", "unknown opcode"},
		{"0ed4ff", "unknown opcode"},
		{"0e31", "truncated"},
		{"0e31ff", "unknown field"},
		{"0e361a", "truncated"},
		{"0e81", "truncated"},
		{"0e8180", "truncated"},
		{"0e81ffffffffffffffffff02", "bad varint"},
		{"0e8180808080808080808080", "truncated"},
		{"0e818080808080808080808000", "bad varint"},
		{"0e818180808080808080808001", "bad varint"},
		{"0e8081808080808080808080010043", "bad varint"},
		{"0e4284808080808080808080808080808000", "bad varint"},
		{"0e800201", "truncated"},
		{"0e80ffffffffffffffffff01", "truncated"},
		{"0e830201", "truncated"},
		{"0e42", "truncated"},
		{"0e4202", "not instructions"},
		{"0e4203", "not instructions"},
		{"0e42feffffffffffffffff01", "not instructions"},
		{"0e42ffffffffffffffffff01", "not instructions"},
		{"0e42028101", "not instructions"},
		{"0e8e01", "truncated"},
		{"0e8e0100", "truncated"},
		{"0e8e017fff", "not instructions"},
	} {
		b, err := hex.DecodeString(tc.program)
		if err != nil {
			t.Fatal(err)
		}
		if code, _, err := V14.Decode(b); err == nil || !strings.Contains(err.Error(), tc.err) {
			t.Errorf("%s: %v %v, want %q", tc.program, code, err, tc.err)
		}
	}
}

// The node takes a number with zeros behind it, up to ten bytes.
func TestDecodeLongNumbers(t *testing.T) {
	for program, want := range map[string]string{
		"0e818000":                 "pushint 0",
		"0e81ff8000":               "pushint 127",
		"0e8181808080808080808000": "pushint 1",
		"0e81ffffffffffffffffff01": "pushint 18446744073709551615",
		"0e808200beef":             "pushbytes 0xbeef",
		"8e00 8101":                "pushint 1",
		"0e42800000":               "b L4; L4:; err",
	} {
		b, err := hex.DecodeString(strings.ReplaceAll(program, " ", ""))
		if err != nil {
			t.Fatal(err)
		}
		code, _, err := V14.Decode(b)
		if err != nil || V14.Text(code) != V14.Text(parse(want)) {
			t.Errorf("%s: %v %v, want %s", program, err, code, want)
		}
	}
}

// Every cut and every changed byte is rejected or decodes to other code.
func TestVerifyFindsDamage(t *testing.T) {
	code := parse("a:; pushint 300; bz c; pushbytes 0xbeef; txn Sender; match a c; frame_dig -1; b a; c:; err")
	program, at, err := V14.Encode(code)
	if err == nil {
		err = V14.Verify(program, code, at)
	}
	if err != nil {
		t.Fatal(err)
	}
	for i := range program {
		if V14.Verify(program[:i], code, at) == nil {
			t.Errorf("cut at %d not found", i)
		}
		for delta := 1; delta < 256; delta++ {
			bad := slices.Clone(program)
			bad[i] += byte(delta)
			if V14.Verify(bad, code, at) == nil {
				t.Errorf("byte %d changed to %02x not found", i, bad[i])
			}
		}
	}
}
