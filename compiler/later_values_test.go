package compiler

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/front"
)

const paidByOther = "//tealgo:sign pay allow=rekey,close,fee\n"

// A value that is filled in later stands where an expression can, and nowhere
// else. Each message says why or what to write.
func TestRejectLaterValue(t *testing.T) {
	one := func(top, body string) string {
		return sigHead + "var n = Later[uint64](\"N\")\nvar who = Later[address](\"WHO\")\nvar raw = Later[[4]byte](\"RAW\")\n" + top + "\n" + paidByOther + "func Approve(x uint64, b bytes) bool {\n" + body + "\n}\n"
	}
	const other = "is filled in after the build, so it is no constant"
	for _, c := range []struct{ id, at, want, src string }{
		{"E_TARGET", "Later[", "an application takes it as an argument of its creation and stores it", head + "var n = Later[uint64](\"N\")\n" + route + tail},
		{"E_TARGET", "avm.Later[", "an application takes it", head + "var n = avm.Later[uint64](\"N\")\n" + route + tail},
		{"E_SYNTAX", "Later[uint64](\"n\")", "a name of capital letters", one("var m = Later[uint64](\"n\")", "return true")},
		{"E_SYNTAX", "Later(\"M\")", `as in var customer = Later[uint64]("CUSTOMER")`, one("var m = Later(\"M\")", "return true")},
		{"E_SYNTAX", "Later[uint64]()", "takes a type and a name", one("var m = Later[uint64]()", "return true")},
		{"E_SYNTAX", "Later[uint64](\"M\", 1)", "takes a type and a name", one("var m = Later[uint64](\"M\", 1)", "return true")},
		{"E_SYNTAX", "Later[uint64](\"M\")", "is no constant: write var", one("const m = Later[uint64](\"M\")", "return true")},
		{"E_SYNTAX", "Later[uint64](\"M\")", "belongs to package declarations", one("", "return x == Later[uint64](\"M\")")},
		{"E_TYPE", "bytes](\"M\")", `write the number of bytes, as in Later[[32]byte]("M")`, one("var m = Later[bytes](\"M\")", "return true")},
		{"E_TYPE", "string](\"M\")", "cannot have type string", one("var m = Later[string](\"M\")", "return true")},
		{"E_TYPE", "biguint](\"M\")", "cannot have type biguint", one("var m = Later[biguint](\"M\")", "return true")},
		{"E_TYPE", "[]byte](\"M\")", "use bytes for a dynamic byte array", one("var m = Later[[]byte](\"M\")", "return true")},
		{"E_TYPE", "[2]uint64](\"M\")", "cannot have type [2]uint64", one("var m = Later[[2]uint64](\"M\")", "return true")},
		{"E_TYPE", "row](\"M\")", "cannot have type row", one("type row struct{ A uint64 }\nvar m = Later[row](\"M\")", "return true")},
		{"E_NAME", "Later[uint64](\"N\")\n//", "N is already used by n", one("var m = Later[uint64](\"N\")", "return true")},
		{"E_NAME", "Template[uint64](\"N\")", "N is already used by n", one("const m = Template[uint64](\"N\")", "return true")},
		{"E_TYPE", "n + 1", other, one("const m = n + 1", "return true")},
		{"E_TYPE", "n\n", other, one("const m uint64 = n", "return true")},
		{"E_TYPE", "n]uint64", other, one("type rows [n]uint64", "return true")},
		{"E_TYPE", "n = 5", "the program cannot change it", one("", "n = 5\nreturn true")},
		{"E_TYPE", "n += 5", "the program cannot change it", one("", "n += 5\nreturn true")},
		{"E_TYPE", "n++", "the program cannot change it", one("", "n++\nreturn true")},
		{"E_TYPE", "raw[0] = 1", "the program cannot change it", one("", "raw[0] = 1\nreturn true")},
		{"E_TYPE", "n, y = y, 1", "the program cannot change it", one("", "y := x\nn, y = y, 1\nreturn y > 1")},
		{"E_TYPE", "n { x", other, one("", "for i := uint64(0); i < 9; i += n { x += i }\nreturn true")},
		{"E_TYPE", "n: 1", other, one("", "y := [3]uint64{n: 1}\nreturn y[x] > 1")},
		{"E_NAME", "n := x", "", one("", "n := x\nreturn n > 1")},
		{"E_TYPE", "raw)", other, one("", "return b == FromHex(raw)")},
		{"E_TYPE", "n(", "n is not a function", one("", "return n(1)")},
	} {
		t.Run(c.want+" "+c.at, func(t *testing.T) {
			_, err := Build("a.go", []byte(c.src))
			wantAt(t, err, c.id, c.src, c.at)
			if err != nil && !strings.Contains(err.Error(), c.want) {
				t.Error(err)
			}
		})
	}
	if _, err := BuildWith("a.go", []byte(one("", "return x == n")), Options{Templates: map[string]string{"N": "5"}}); err == nil ||
		err.Error() != "a.go:3:9: E_NAME: N is filled in after the build, so a build takes no value for it" {
		t.Error(err)
	}
}

func wantAt(t *testing.T, err error, id, src, at string) {
	t.Helper()
	if err == nil {
		t.Fatal("no error")
	}
	list, ok := err.(interface{ Error() string })
	place := strings.Index(src, at)
	line := strings.Count(src[:place], "\n") + 1
	col := place - strings.LastIndex(src[:place], "\n")
	if want := "a.go:" + itoa(line) + ":" + itoa(col) + ": " + id; !ok || !strings.Contains(list.Error(), want) {
		t.Errorf("want %s, got %v", want, err)
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

// The build of such a program has no program that a node takes and no address,
// but all that package fill needs. Values are in its interface by name.
func TestLaterFiles(t *testing.T) {
	src := sigHead + "type Plan uint8\nvar plan = Later[Plan](\"PLAN\")\nvar unread = Later[address](\"BUYER\")\nvar n = avm.Later[uint64](\"N\")\n" + paidByOther +
		"func Approve(x uint64) bool {\n\tif x > 3 { x += n }\n\treturn x != n && plan > 1 }\n"
	for _, version := range avm.Versions {
		a, err := BuildWith("a.go", []byte(src), Options{AVM: version, Vet: true})
		if err != nil {
			t.Fatal(err)
		}
		program := a.Files["program.unfilled"]
		if len(program) == 0 || program[0] != 127 || a.Files["program.bin"] != nil || len(a.Vet) > 0 {
			t.Fatalf("%x %v", program, a.Vet)
		}
		m := parsed(t, a)
		if m["address"] != nil || m["salted"] != nil || m["salt"] != float64(len(program)-1) {
			t.Error(m["address"], m["salted"], m["salt"])
		}
		var got []string
		for _, row := range m["later"].([]any) {
			row := row.(map[string]any)
			text, _ := json.Marshal([]any{row["name"], row["type"], row["bytes"], len(row["at"].([]any))})
			got = append(got, string(text))
			for _, at := range row["at"].([]any) {
				if at, n := int(at.(float64)), int(row["bytes"].(float64)); !bytes.Equal(program[at:at+n], make([]byte, n)) {
					t.Error(row, "is not empty")
				}
			}
		}
		// Two reads of N make one constant in the block at the start.
		if want := `["BUYER","address",32,1] ["N","uint64",8,1] ["PLAN","uint8",1,1]`; strings.Join(got, " ") != want {
			t.Errorf("%s\n%s", got, want)
		}
		if text := string(a.Files["program.teal"]); !strings.Contains(text, "TMPL_BUYER") || !strings.HasSuffix(strings.TrimSpace(text), "intcblock 0") {
			t.Error(text)
		}
	}
}

// No other program can hold one that has no values yet, and a package can have
// such a value for the signature programs that import it.
func TestLaterElsewhere(t *testing.T) {
	const sig = "//tealgo:lsig\npackage one\nvar n = Later[uint64](\"N\")\n" + paidByOther + "func Approve() bool { return n > 1 }\n"
	files := fstest.MapFS{"sig/one.go": {Data: []byte(sig)}, "lib/a.go": {Data: []byte("//tealgo:package\npackage lib\nvar N = Later[uint64](\"N\")\nfunc Big() bool { return N > 9 }\n")}}
	module := &front.Module{Path: "example.com/m", Files: files}
	_, err := BuildWith("a.go", []byte(head+"var one = Program(\"sig/one.go\")\n//tealgo:method\nfunc Run() address { return one.Address }\n"+tail), Options{Module: module})
	if err == nil || !strings.Contains(err.Error(), "sig/one.go gets values after its build, so nobody knows its program and its address here") {
		t.Error(err)
	}
	if err := Check("example.com/m/lib", Options{Module: module}); err != nil {
		t.Error(err)
	}
	use := "import \"example.com/m/lib\"\n"
	a, err := BuildWith("a.go", []byte(sigHead+use+paidByOther+"func Approve(x uint64) bool { return lib.Big() && x == lib.N }\n"), Options{Module: module})
	if err != nil || a.Files["program.unfilled"] == nil || len(a.App.Later) != 1 {
		t.Error(err)
	}
	if _, err := BuildWith("a.go", []byte(head+use+"//tealgo:method\nfunc Run() bool { return lib.Big() }\n"+tail), Options{Module: module}); err == nil || !strings.Contains(err.Error(), "E_TARGET: only a signature program") {
		t.Error(err)
	}
	// A declaration of the source comes first, as for all names that are not closed.
	mustBuild(t, head+"type Later uint64\n//tealgo:method\nfunc Run() Later { return Later(1) }\n"+tail)
}

// The checks of the account take such a value for a known one: whoever sends the
// transaction cannot choose it. An argument that is equal to it is settled too.
func TestLaterSettles(t *testing.T) {
	top := "var to = Later[address](\"TO\")\nvar most = Later[uint64](\"MOST\")\n//tealgo:sign pay\nfunc Approve(x uint64) bool {\n"
	mustBuild(t, sigHead+top+"\treturn txn.RekeyTo == Zero() && txn.CloseRemainderTo == to && txn.Fee <= most\n}\n")
	mustBuild(t, sigHead+top+"\treturn txn.RekeyTo == Zero() && txn.CloseRemainderTo == to && x == most && txn.Fee <= x\n}\n")
	for _, body := range []string{"txn.CloseRemainderTo == to && txn.Fee <= x", "txn.Receiver == to && txn.Fee <= most"} {
		if _, err := Build("a.go", []byte(sigHead+top+"\treturn txn.RekeyTo == Zero() && x != most && "+body+"\n}\n")); err == nil || !strings.Contains(err.Error(), "E_FLOW") {
			t.Error(body, err)
		}
	}
}
