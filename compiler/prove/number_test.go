package prove

import (
	"strconv"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// lookupEntry reads the note and matches the first argument on three cases. Each
// logs another number. A miss fails at 9, rejects, fails at 9 after a log, or goes to a
// second match of the note with the same cases and the first and last swapped.
func lookupEntry(miss string, cases ...string) *ir.Func {
	value := func(b *ir.Block, at int, x ir.Instr, t ...ir.Type) *ir.Value {
		x.Span = avm.Span{Start: at}
		for _, t := range t {
			x.Res = append(x.Res, &ir.Value{Type: t})
		}
		b.Code = append(b.Code, &x)
		return append(x.Res, nil)[0]
	}
	number := func(b *ir.Block, n string) *ir.Value {
		return value(b, 0, ir.Instr{Op: ir.OpConst, Const: ir.Const{Type: ir.Bytes, Data: n}}, ir.Bytes)
	}
	flag := func(b *ir.Block, on uint64) *ir.Value {
		return value(b, 0, ir.Instr{Op: ir.OpConst, Const: ir.Const{Type: ir.Bool, Word: on}}, ir.Bool)
	}
	first := &ir.Block{Exit: ir.Match}
	note := value(first, 1, ir.Instr{Op: "txn", Imm: []string{"Note"}}, ir.Bytes)
	first.Args = []*ir.Value{value(first, 1, ir.Instr{Op: "txna", Imm: []string{"ApplicationArgs", "0"}}, ir.Bytes)}
	f := &ir.Func{Name: "approval", Entry: true, Blocks: []*ir.Block{first}}
	for i, c := range cases {
		b := &ir.Block{ID: i + 1, Exit: ir.Finish}
		value(b, 3, ir.Instr{Op: "log", Args: []*ir.Value{number(b, strconv.Itoa(i))}})
		b.Args = []*ir.Value{flag(b, 1)}
		first.Cases, first.To, f.Blocks = append(first.Cases, ir.Const{Type: ir.Bytes, Data: c}), append(first.To, b), append(f.Blocks, b)
	}
	last := &ir.Block{ID: 9, Exit: ir.Trap, Span: avm.Span{Start: 9}}
	switch miss {
	case "rejects": // without code of its own
		last.Exit, last.Args = ir.Finish, []*ir.Value{flag(first, 0)}
	case "logs":
		value(last, 3, ir.Instr{Op: "log", Args: []*ir.Value{number(last, "?")}})
	}
	if miss == "matches" {
		trap := &ir.Block{ID: 10, Exit: ir.Trap, Span: avm.Span{Start: 9}}
		last.Exit, last.Args, last.Cases = ir.Match, []*ir.Value{note}, first.Cases
		last.To, f.Blocks = []*ir.Block{first.To[2], first.To[1], first.To[0], trap}, append(f.Blocks, trap)
	}
	first.To, f.Blocks = append(first.To, last), append(f.Blocks, last)
	return f
}

// assembled reads instructions between semicolons. A number behind @ is their
// place in the source, a word behind it a message.
func assembled(text string) (code []avm.Ins) {
	for _, line := range strings.Split(text, ";") {
		var in avm.Ins
		for _, w := range strings.Fields(line) {
			at, isAt := strings.CutPrefix(w, "@")
			n, err := strconv.Atoi(at)
			switch {
			case strings.HasSuffix(w, ":"):
				in.Label = strings.TrimSuffix(w, ":")
			case isAt && err == nil:
				in.Span.Start = n
			case isAt:
				in.Message = at
			case in.Op == "":
				in.Op = w
			default:
				in.Imm = append(in.Imm, w)
			}
		}
		code = append(code, in)
	}
	return code
}

// The conditions of prover.lookup, one by one. The last byte of the cases is
// 100, 101 and 100, so its last bit tells the second from the others.
func TestLookupConditions(t *testing.T) {
	const (
		read   = "txn Note @1; store 1; txna ApplicationArgs 0 @1; store 0; "
		bodies = "; one: ; pushbytes 0x30; log @3; pushint 1; return; two: ; pushbytes 0x31; log @3; pushint 1; return; three: ; pushbytes 0x32; log @3; pushint 1; return"
		even   = "even: ; pushbytess 0x61626364 0x62626364; load 0; match one three; "
		odd    = "odd: ; pushbytes 0x61626365; load 0; ==; "
		reject = "no: ; pushint 0; return"
		number = "load 0; pushint 3; getbyte @9; pushint 2; % @9; "
		fails  = even + "err @9; " + odd + "bnz two; err @9" + bodies
		four   = "load 0; len; pushint 4; ==; bz no; "
		says   = even + "b no; " + odd + "bnz two; " + reject + bodies
		logs   = even + "b no; " + odd + "bnz two; no: ; pushbytes 0x3f; log @3; err @9" + bodies
		bit    = "load 0; pushint 31; getbit @9; "
		all    = "all: ; pushbytess 0x61626364 0x61626365 0x62626364; load 0; match one two three; err @9" + bodies
		none   = "b no; all: ; pushbytess 0x61626364 0x61626365 0x62626364; load 0; match one two three; " + reject + bodies
		second = "no: ; load 1; pushint 3; getbyte @9; pushint 2; % @9; switch even2 odd2; err @9; " +
			"even2: ; pushbytess 0x61626364 0x62626364; load 1; match three one; err @9; odd2: ; pushbytes 0x61626365; load 1; ==; bnz two; err @9" + bodies
	)
	usual := []string{"abcd", "abce", "bbcd"}
	// Every second byte is zero, so a comparison with zero makes a divisor that
	// other values do not have.
	zeros := []string{"a\x00cd", "a\x00ce", "b\x00cd"}
	replaced := func(s, old, new string) string {
		if !strings.Contains(s, old) {
			t.Fatalf("%q is not in the code", old)
		}
		return strings.Replace(s, old, new, 1)
	}
	for _, tc := range []struct {
		name  string
		good  bool
		miss  string
		cases []string
		code  string
	}{
		{"table", true, "fails", usual, number + "switch even odd; err @9; " + fails},
		{"table with a default", true, "fails", usual, number + "switch even; " + odd + "bnz two; err @9; " + replaced(fails, odd+"bnz two; err @9", "")},
		{"bit", true, "fails", usual, bit + "bnz odd; " + fails},
		{"any number but zero", true, "fails", usual, replaced(number, "pushint 2", "pushint 4") + "pop; load 0; pushint 3; getbyte @9; pushint 5; % @9; bnz odd; " + fails},
		{"length and table", true, "rejects", usual, four + number + "switch even odd; b no; " + says},
		{"length and table, with a log", true, "logs", usual, four + number + "switch even odd; b no; " + logs},
		{"length and a read elsewhere", true, "rejects", usual, four + replaced(number, "@9", "@5") + "switch even odd; b no; " + says},
		{"two matches of the same cases", true, "matches", usual, four + number + "switch even odd; b no; " + even + "b no; " + odd + "bnz two; " + second},

		{"nothing is read", false, "fails", usual, "err @9"},
		{"every case behind the table", false, "fails", usual, "load 0; pushint 3; getbyte @9; switch no no; err @9; no: ; err @9"},
		{"byte of the note", false, "fails", usual, replaced(number, "load 0", "load 1") + "switch even odd; err @9; " + fails},
		{"bit of the note", false, "fails", usual, replaced(bit, "load 0", "load 1") + "bnz odd; " + fails},
		{"length of the note", false, "rejects", usual, "load 1; len; pushint 4; ==; bnz all; " + none},
		{"length of the note, turned around", false, "rejects", usual, "load 1; len; pushint 4; ==; bz all; " + none},
		{"test of the length of no case", false, "rejects", usual, replaced(four, "4", "5") + "pushbytess 0x61626364 0x61626365 0x62626364; load 0; match one two three; " + reject + bodies},
		{"remainder of the length of the note", false, "fails", usual, "load 1; len; pushint 2; % @9; switch all; err @9; " + all},
		{"byte behind the end for all", false, "fails", usual, replaced(number, "pushint 3", "pushint 4") + "switch all; err @9; " + all},
		{"bit behind the end for all", false, "rejects", usual, four + replaced(bit, "31", "32") + "bz all; " + none},
		{"read fails elsewhere", false, "fails", usual, replaced(number, "@9", "@8") + "switch even odd; err @9; " + fails},
		{"read has a message", false, "fails", usual, replaced(number, "@9", "@9 @short") + "switch even odd; err @9; " + fails},
		{"read fails, a miss rejects", false, "rejects", usual, number + "switch even odd; b no; " + says},
		{"read fails, a miss logs first", false, "logs", usual, number + "switch even odd; b no; " + logs},
		{"test of another length", false, "rejects", usual, replaced(four, "4", "3") + number + "switch even odd; b no; " + says},
		{"test of the length turned around", false, "rejects", usual, replaced(four, "bz", "bnz") + number + "switch even odd; b no; " + says},
		{"length tested behind the read", false, "rejects", usual, number + "pop; " + four + number + "switch even odd; b no; " + says},
		{"read behind the end", false, "fails", usual, replaced(number, "pushint 3", "pushint 4") + "switch even odd; err @9; " + fails},
		{"table without the last way", false, "fails", usual, number + "switch even; err @9; " + fails},
		{"table turned around", false, "fails", usual, number + "switch odd even; err @9; " + fails},
		{"numbers in another order", false, "fails", usual, "pushints 1 0; " + number + "match even odd; err @9; " + fails},
		{"bit turned around", false, "fails", usual, bit + "bz odd; " + fails},
		{"bits counted from the other end", false, "fails", usual, replaced(bit, "31", "24") + "bnz odd; " + fails},
		{"a bucket misses into a method", false, "fails", usual, replaced(number+"switch even odd; err @9; "+fails, "match one three; err @9", "match one three; b two")},
		{"a comparison is left out", false, "fails", usual, replaced(number+"switch even odd; err @9; "+fails, odd+"bnz two; err @9", "odd: ; b two")},
		{"a bucket misses with a log", false, "logs", usual, four + number + "switch even odd; b no; " + replaced(logs, "match one three; b no", "match one three; err @9")},
		{"a fact of the other way", false, "fails", usual, bit + "bnz odd; " + bit + "assert @7; " + fails},
		{"divisor that can be zero", false, "rejects", zeros, four + "load 0; pushint 3; getbyte @9; load 0; pushint 1; getbyte @9; pushint 0; ==; % @9; bnz no; " +
			"pushbytess 0x61006364 0x61006365 0x62006364; load 0; match one two three; " + reject + bodies},
		{"position from the argument", false, "rejects", zeros, four + "load 0; load 0; pushint 1; getbyte @9; getbyte @9; pop; " +
			"pushbytess 0x61006364 0x61006365 0x62006364; load 0; match one two three; " + reject + bodies},
		{"a case that the source does not have", true, "fails", usual, bit + "bnz odd; " + replaced(fails, "0x61626364 0x62626364; load 0; match one", "0x61626300 0x61626364 0x62626364; load 0; match no one") + "; no: ; err @9"},
		{"such a case misses into a method", false, "fails", usual, bit + "bnz odd; " + replaced(fails, "0x61626364 0x62626364; load 0; match one", "0x61626300 0x61626364 0x62626364; load 0; match two one")},
		{"the argument is a case", false, "fails", usual, bit + "bnz odd; " + replaced(fails, even, "even: ; load 0; pushbytess 0x61626364 0x62626364; load 0; match no one three; ") + "; no: ; err @9"},
		{"the argument is the last case", false, "fails", usual, bit + "bnz odd; " + replaced(fails, even, "even: ; pushbytess 0x61626364 0x62626364; load 0; load 0; match one three no; ") + "; no: ; err @9"},
		{"the note is a case", false, "fails", usual, bit + "bnz odd; " + replaced(fails, even, "even: ; load 1; pushbytess 0x61626364 0x62626364; load 0; match no one three; ") + "; no: ; err @9"},
		{"a part of the argument is a case", false, "fails", usual, "load 0; pushbytes 0x; concat; pushbytess 0x61626364 0x61626365 0x62626364; load 0; match no one two three; err @9; no: ; err @9" + bodies},
		{"a case in capitals", false, "fails", []string{"abcd", "abce", "bbc\x4a"}, bit + "bnz odd; " + replaced(fails, "0x61626364 0x62626364; load 0; match one", "0x6262634A 0x61626364 0x6262634a; load 0; match no one") + "; no: ; err @9"},
		{"another operation", false, "fails", usual, "load 0; btoi @9; pop; " + number + "switch even odd; err @9; " + fails},
		{"another log", false, "fails", usual, "load 0; log @9; " + number + "switch even odd; err @9; " + fails},
		{"another argument", false, "fails", usual, replaced(number, "load 0", "txna ApplicationArgs 1 @9") + "switch even odd; err @9; " + fails},
	} {
		entry := lookupEntry(tc.miss, tc.cases...)
		if err := ir.Verify(entry); err != nil {
			t.Fatal(tc.name, err)
		}
		if err := Check(entry, assembled(read+tc.code), nil); (err == nil) != tc.good {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
}

// Two terms are two values only if both are constants. The first match knows its
// subject and the way it takes. The second one does not know its cases.
func TestMatchNeedsConstants(t *testing.T) {
	subject := &ir.Value{Type: ir.Uint}
	first := &ir.Block{Exit: ir.Match, Args: []*ir.Value{subject}, Cases: []ir.Const{{Type: ir.Uint, Word: 7}, {Type: ir.Uint, Word: 8}}, Code: []*ir.Instr{
		{Op: "txn", Imm: []string{"Fee"}, Res: []*ir.Value{{Type: ir.Uint}}}, {Op: ir.OpConst, Const: ir.Const{Type: ir.Uint, Word: 7}, Res: []*ir.Value{subject}}}}
	entry := &ir.Func{Name: "approval", Entry: true, Blocks: []*ir.Block{first}}
	for i := range 3 {
		b := &ir.Block{ID: i + 1, Exit: ir.Trap, Span: avm.Span{Start: 9 + i}}
		first.To, entry.Blocks = append(first.To, b), append(entry.Blocks, b)
	}
	if err := ir.Verify(entry); err != nil {
		t.Fatal(err)
	}
	const ends = "; err @11; one: ; err @9; two: ; err @10"
	for text, good := range map[string]bool{
		"txn Fee; pop; pushints 7 8 7; match one two":              true,
		"txn Fee; pop; pushints 8 7 7; match two one":              true,
		"txn Fee; pop; pushints 5 8 7; match two one":              false,
		"txn Fee; pushints 7 7; match two one":                     false, // a fee of 7 goes to two
		"pushint 7; txn Fee; pushint 7; match one two":             false, // harmless, but no program needs it
		"txn Fee; pop; pushints 07 7 7; match two one":             false,
		"txn Fee; pop; pushints 99999999999999999999 7; match one": false,
	} {
		if err := Check(entry, assembled(text+ends), nil); (err == nil) != good {
			t.Errorf("%s: %v", text, err)
		}
	}
}
