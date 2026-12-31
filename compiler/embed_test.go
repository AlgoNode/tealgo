package compiler

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/rand"
	"os"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler/front"
	"github.com/AlgoNode/tealgo/internal/account"
)

const (
	child = `//tealgo:app global=3,2 local=1,2 extra=1
package child
const fee = Template[uint64]("FEE")
const label = Template[bytes]("LABEL")
const rate = Template[ufixed64x3]("RATE")
//tealgo:create
func Create(n uint64) uint64 { return n * fee + Len(label) }
//tealgo:method
func Use() bytes { return label + Itob(Scaled(rate)) }
//tealgo:method call UpdateApplication
func Update() {}
//tealgo:clear
func Clear() bool { return fee > 0 }
`
	bare  = "//tealgo:app\npackage bare\n//tealgo:bare create NoOp,OptIn\nfunc Create() {}\n//tealgo:clear\nfunc Clear() bool { return true }\n"
	lsig  = "//tealgo:lsig\npackage s\nconst most = Template[uint64](\"MOST\")\n//tealgo:sign pay\nfunc Approve() bool { return txn.Fee <= most && txn.RekeyTo == Zero() && txn.CloseRemainderTo == Zero() }\n"
	given = `Program("x/child.go", Template("LABEL", "abc"), Template("RATE", 1.5), Template("FEE", 7))`
	calls = "type Child interface { Create(n uint64) uint64; Use() bytes; Update() }\n"
)

// quoted writes any bytes as a literal.
func quoted(data []byte) string {
	text := ""
	for _, b := range data {
		text += fmt.Sprintf("\\x%02x", b)
	}
	return `"` + text + `"`
}

func pushed(a *Artifact, program []byte) bool {
	for page := range slices.Chunk(program, 4096) {
		if !bytes.Contains(a.Files["approval.bin"], append(binary.AppendUvarint(nil, uint64(len(page))), page...)) {
			return false
		}
	}
	return true
}

// Every program inside another one must have the bytes of its own build, for
// each target and level. The manifest must show the digests of both.
func TestEmbed(t *testing.T) {
	const contract = app + `import "example.com/m/sub"
var one = ` + given + `
var bare = Program("bare.go")
var signer = Program("x/s.go", Template("MOST", most))
const most uint64 = 0x10
var other = Program("x/s.go", Template("MOST", 17))
var again = Program("x/s.go", Template("MOST", 16))
` + calls + `
//tealgo:method
func Run() uint64 { return Child{Program: one, Fee: 0}.Create(1) + sub.Open() }
//tealgo:method
func Trust(p pay) bool { return p.Sender == signer.Address() && p.Receiver != other.Address() && signer.Address() == again.Address() && Hash(sha256, one.Clear()) != one.Approval() }
//tealgo:method
func More(id uint64) {
	itxn.Submit(itxn.ApplicationCall{Program: bare, OnCompletion: 1, Fee: 0}, itxn.ApplicationCall{ApplicationID: id, Fee: 0})
	Child{ApplicationID: id, Program: one, OnCompletion: 4, Fee: 0}.Update()
}
//tealgo:clear
func Clear() bool { return true }
`
	files := module("x/child.go", child, "bare.go", bare, "x/s.go", lsig, "x/top.go",
		app+"var deep = Program(\"bare.go\")\n//tealgo:bare create NoOp\nfunc Create() { itxn.Submit(itxn.ApplicationCall{Program: deep, Fee: 0}) }\n//tealgo:clear\nfunc Clear() bool { return true }\n",
		"sub/sub.go", lib+"sub\nvar top = Program(\"x/top.go\")\n// Open creates it.\nfunc Open() uint64 { itxn.Submit(itxn.ApplicationCall{Program: top, Fee: 0}); return InnerField(0, CreatedApplicationID) }\n")
	values := map[string]map[string]string{"x/child.go": {"FEE": "7", "LABEL": "0x616263", "RATE": "1.500"}}
	for _, o := range []Options{{}, {Plain: true}, {AVM: 13}, {AVM: 13, Plain: true}} {
		o.Module = files
		a, err := BuildWith("c.go", []byte(contract), o)
		if err != nil {
			t.Fatal(err)
		}
		var m struct {
			Input  struct{ SHA256 string }
			Embeds []struct {
				Name, SHA256 string
				Files        map[string]string
				Imports      []any
				Templates    []struct{ Name, Value string }
			}
		}
		if err := json.Unmarshal(a.Files["manifest.json"], &m); err != nil {
			t.Fatal(err)
		}
		var names []string
		seen := 0 // of the signature program, in the order of the source
		for _, e := range m.Embeds {
			names = append(names, e.Name)
			text, err := files.Program(e.Name)
			if err != nil {
				t.Fatal(err)
			}
			own := o
			own.Templates = values[e.Name]
			if e.Name == "x/s.go" {
				own.Templates = map[string]string{"MOST": fmt.Sprint(16 + seen)}
				seen++
			}
			b, err := BuildWith("else/"+path.Base(e.Name), text, own)
			if err != nil {
				t.Fatal(err)
			}
			for file, sum := range e.Files {
				if b.Files[file] == nil || digest(b.Files[file]) != sum {
					t.Error(e.Name, "has another", file)
				}
			}
			if len(e.Files) != len(b.Size)+1 || digest(text) != e.SHA256 || len(e.Imports) != 0 || len(e.Templates) != len(own.Templates) {
				t.Error(e)
			}
			switch {
			case e.Name == "x/s.go":
				if address := account.Of(b.Files["program.bin"]); !bytes.Contains(a.Files["approval.bin"], address[:]) {
					t.Error("wrong address")
				}
			case e.Name == "bare.go" || e.Name == "x/child.go" || e.Name == "x/top.go":
				if !pushed(a, b.Files["approval.bin"]) || !pushed(a, b.Files["clear.bin"]) {
					t.Error(e.Name, "is not inside")
				}
			}
		}
		// x/top.go stands in a package, and bare.go also in it.
		if want := []string{"x/child.go", "bare.go", "x/s.go", "x/s.go", "x/top.go"}; !slices.Equal(slices.Sorted(slices.Values(names)), slices.Sorted(slices.Values(want))) {
			t.Error(names)
		}
		if slices.Index(names, "bare.go") > slices.Index(names, "x/top.go") {
			t.Error("a program stands before one that it needs")
		}
		for range 4 { // map order must not show
			again, err := BuildWith("c.go", []byte(contract), o)
			if err != nil || !maps.EqualFunc(again.Files, a.Files, bytes.Equal) {
				t.Fatal("another build", err)
			}
		}
	}
}

// fields lists the constant fields that the approval program sets, in order.
func fields(a *Artifact) (list []string) {
	var last string
	for _, line := range strings.Split(string(a.Files["approval.teal"]), "\n") {
		words := strings.Fields(line)
		if len(words) == 0 {
			continue
		}
		if words[0] == "itxn_field" {
			list = append(list, words[1]+" "+last)
		}
		last = words[len(words)-1]
	}
	return list
}

// A program of n bytes fills pages of 4,096 bytes in order. Sizes come from
// the build of the child, and only a creation sets them.
func TestEmbedPages(t *testing.T) {
	large := func(n, extra int, seed int64) string {
		var text strings.Builder
		fmt.Fprintf(&text, "//tealgo:app global=3,2 local=1,4 extra=%d\npackage l\n//tealgo:bare create NoOp\nfunc Create() {}\n//tealgo:method\nfunc Get(n uint64) uint64 {\n", extra)
		rng := rand.New(rand.NewSource(seed))
		for i := 0; n > 0; i++ {
			part := make([]byte, min(n, 1000))
			rng.Read(part)
			fmt.Fprintf(&text, "\tif n == %d { return ByteAt(%s, n) }\n", i, quoted(part))
			n -= len(part)
		}
		return text.String() + "\treturn 0\n}\n//tealgo:clear\nfunc Clear() bool { return true }\n"
	}
	const contract = "//tealgo:app extra=7\npackage c\nvar l = Program(\"l.go\")\n//tealgo:bare create NoOp\nfunc Create() { itxn.Submit(itxn.ApplicationCall{%s, Fee: 0}) }\n//tealgo:clear\nfunc Clear() bool { return true }\n"
	sizes := map[int]bool{}
	for _, n := range []int{10, 3905, 4000, 7895, 7903, 7911} {
		extra := n / 2000
		if n == 4000 {
			extra = 5
		}
		// Every length near the end of a page, by the length of one more literal.
		for pad := range 12 {
			options := Options{Plain: true, Module: module("l.go", strings.Replace(large(n, max(extra, 1)+1, int64(n)), "return 0\n", fmt.Sprintf("return Len(%q)\n", strings.Repeat("x", pad)), 1))}
			text, _ := options.Module.Program("l.go")
			own, err := BuildWith("l.go", text, options)
			if err != nil {
				t.Fatal(err)
			}
			for _, update := range []bool{false, true} {
				use := "Program: l"
				if update {
					use += ", ApplicationID: 9, OnCompletion: 4"
				}
				a, err := BuildWith("c.go", fmt.Appendf(nil, contract, use), options)
				if err != nil {
					t.Fatal(err)
				}
				var got [2][]byte
				var rest, order []string
				for _, f := range fields(a) {
					name, value, _ := strings.Cut(f, " ")
					if at := slices.Index([]string{"ApprovalProgramPages", "ClearStateProgramPages"}, name); at >= 0 {
						page, err := hex.DecodeString(strings.TrimPrefix(value, "0x"))
						if err != nil || len(page) > 4096 || len(page) == 0 {
							t.Fatal(err, len(page))
						}
						got[at] = append(got[at], page...)
						order = append(order, name)
					} else if name != "TypeEnum" && name != "Fee" {
						rest = append(rest, f)
					}
				}
				program := own.Files["approval.bin"]
				sizes[len(program)] = true
				if !bytes.Equal(got[0], program) || !bytes.Equal(got[1], own.Files["clear.bin"]) || len(order) != (len(program)+4095)/4096+1 {
					t.Fatalf("%d bytes: other pages %v", len(program), order)
				}
				want := []string{fmt.Sprint("ExtraProgramPages ", max(extra, 1)+1), "GlobalNumUint 3", "GlobalNumByteSlice 2", "LocalNumUint 1", "LocalNumByteSlice 4"}
				if update {
					want = []string{"ApplicationID 9", "OnCompletion UpdateApplication"}
					if strings.HasSuffix(rest[1], " 4") {
						want[1] = "OnCompletion 4"
					}
				}
				if !slices.Equal(rest, want) {
					t.Fatal(rest)
				}
			}
		}
	}
	for _, n := range []int{4095, 4096, 4097, 8191, 8192, 8193} {
		if !sizes[n] {
			t.Error("no program of", n, "bytes", slices.Sorted(maps.Keys(sizes)))
		}
	}
	// The message tells what fills the program. Two pages do not fit.
	_, err := BuildWith("c.go", []byte(strings.Replace(fmt.Sprintf(contract, "Program: l"), "extra=7", "extra=0", 1)), Options{Module: module("l.go", large(5000, 3, 1))})
	if err == nil || !strings.Contains(err.Error(), "c.go:1:1: E_SIZE: ") || !strings.Contains(err.Error(), "declared 0; 5") || !strings.HasSuffix(err.Error(), " of them are l.go") {
		t.Error(err)
	}
}

func TestEmbedErrors(t *testing.T) {
	use := func(decl, expr string) string { return app + decl + fmt.Sprintf(ending, expr) }
	one := "var one = " + given + "\n" + calls
	spawn := func(fields string) string { return use(one, "Child{"+fields+"}.Create(1)") }
	send := func(fields string) string {
		return app + one + "var b = Program(\"bare.go\")\nvar s = Program(\"x/s.go\", Template(\"MOST\", 1))\nfunc f() { itxn.Submit(itxn.ApplicationCall{" + fields + "}) }" + fmt.Sprintf(ending, "1")
	}
	long := app + "//tealgo:method\nfunc F(n uint64) uint64 {"
	for i := range 5 {
		long += fmt.Sprintf("\nif n == %d { return ByteAt(%q, n) }", i, strings.Repeat(string(rune('a'+i)), 1000))
	}
	long += "\nreturn 0 }" + fmt.Sprintf(ending, "1")
	for _, c := range []struct{ name, want, contract string }{
		{"no path", `c.go:3:9: E_SYNTAX: Program takes the path`, use("var b = Program()", "1")},
		{"constant as a path", `c.go:4:9: E_SYNTAX: Program takes the path`, use("const p bytes = \"bare.go\"\nvar b = Program(p)", "1")},
		{"value without a name", `c.go:3:28: E_SYNTAX: want a template value`, use("var b = Program(\"bare.go\", 7)", "1")},
		{"template without a value", `c.go:3:28: E_SYNTAX: want a template value`, use("var b = Program(\"bare.go\", Template(\"A\"))", "1")},
		{"odd name", `c.go:3:28: E_SYNTAX: Template takes one name`, use("var b = Program(\"bare.go\", Template(\"a b\", 1))", "1")},
		{"in a function", `c.go:5:28: E_SYNTAX: Program belongs to package declarations`, use("", "Program(\"bare.go\")")},
		{"no module", `c.go:3:17: E_INPUT: cannot embed bare.go: no directory above has a go.mod`, use("var b = Program(\"bare.go\")", "1")},
		{"missing file", `c.go:3:17: E_INPUT: cannot embed x/gone.go: cannot read x/gone.go: `, use("var b = Program(\"x/gone.go\")", "1")},
		{"missing directory", `c.go:3:17: E_INPUT: cannot embed y/gone.go: cannot read y/gone.go: `, use("var b = Program(\"y/gone.go\")", "1")},
		{"above", `c.go:3:17: E_INPUT: cannot embed ../bare.go: the path starts at the directory of go.mod`, use("var b = Program(\"../bare.go\")", "1")},
		{"absolute", `c.go:3:17: E_INPUT: cannot embed /bare.go: the path starts at`, use("var b = Program(\"/bare.go\")", "1")},
		{"relative", `c.go:3:17: E_INPUT: cannot embed ./bare.go: the path starts at`, use("var b = Program(\"./bare.go\")", "1")},
		{"directory", `c.go:3:17: E_INPUT: cannot embed x: the path starts at`, use("var b = Program(\"x\")", "1")},
		{"directory with the name of a source", `c.go:3:17: E_INPUT: cannot embed dir.go: dir.go is not a regular file`, use("var b = Program(\"dir.go\")", "1")},
		{"package", `sub/sub.go:1:1: E_DIRECTIVE: a package is built with a contract`, use("var b = Program(\"sub/sub.go\")", "1")},

		{"cycle", `again.go:3:17: E_CYCLE: program self.go contains itself`, use("var b = Program(\"self.go\")", "1")},
		{"cycle through a package", `ring/r.go:3:17: E_CYCLE: program ring.go contains itself`, use("var b = Program(\"ring.go\")", "1")},
		{"own file", `c.go:3:17: E_CYCLE: program home/c.go contains itself`, use("var b = Program(\"home/c.go\")", "1")},

		{"missing value", `c.go:3:9: E_NAME: x/s.go needs a value for its template, as in Template("MOST", ...)`, use("var s = Program(\"x/s.go\")", "1")},
		{"value of the command line", `c.go:4:9: E_NAME: x/s.go needs a value for its template, as in Template("MOST", ...)`, use("const m = Template[uint64](\"MOST\")\nvar s = Program(\"x/s.go\")", "m")},
		{"unknown value", `c.go:3:42: E_NAME: bare.go: no template is named "A"`, use("var b = Program(\"bare.go\", Template(\"A\", 1))", "1")},
		{"value given twice", `c.go:3:48: E_NAME: template MOST is given twice`, use("var s = Program(\"x/s.go\", Template(\"MOST\", 1), Template(\"MOST\", 1))", "1")},
		{"value of another type", `c.go:3:44: E_TYPE: x/s.go: the value of template MOST is not a uint64 literal`, use("var s = Program(\"x/s.go\", Template(\"MOST\", true))", "1")},
		{"bytes for a number", `c.go:3:44: E_TYPE: x/s.go: the value of template MOST is not a uint64 literal`, use("var s = Program(\"x/s.go\", Template(\"MOST\", \"10\"))", "1")},
		{"bytes constant for a number", `c.go:4:44: E_TYPE: x/s.go: the value of template MOST is not a uint64 literal`, use("const m bytes = \"10\"\nvar s = Program(\"x/s.go\", Template(\"MOST\", m))", "1")},
		{"another module", `c.go:3:17: E_INPUT: cannot embed far/x/b.go: far has a go.mod and is another module`, use("var b = Program(\"far/x/b.go\")", "1")},
		{"package of another module", `c.go:3:8: E_INPUT: `, use("import \"example.com/m/far/lib\"", "lib.F()")},
		{"value out of range", `c.go:3:44: E_TYPE: x/s.go: literal does not fit uint64`, use("var s = Program(\"x/s.go\", Template(\"MOST\", 0x10000000000000000))", "1")},
		{"computed value", `c.go:3:44: E_TYPE: the value of a template is a literal or a constant`, use("var s = Program(\"x/s.go\", Template(\"MOST\", 1+1))", "1")},
		{"unknown constant", `c.go:3:44: E_NAME: m is not declared`, use("var s = Program(\"x/s.go\", Template(\"MOST\", m))", "1")},
		{"other name", `c.go:4:48: E_TYPE: the value of a template is a literal or a constant`, use("func m() {}\nvar s = Program(\"x/s.go\", avm.Template(\"MOST\", m))", "1")},
		{"error in the other file", `x/bad.go:3:26: E_NAME: gone is not declared`, use("var b = Program(\"x/bad.go\")", "1")},
		{"error in a file of the same name", `./c.go:3:26: E_NAME: gone is not declared`, use("var b = Program(\"c.go\")", "1")},
		{"error in a file twice", `x/bad.go:3:26: E_NAME: gone is not declared`, use("var a = Program(\"x/bad.go\")\nvar b = Program(\"x/bad.go\")", "1")},
		{"uses of a file with an error", `x/bad.go:3:26: E_NAME: gone is not declared`, use("var b = Program(\"x/bad.go\")\nfunc f() { itxn.Submit(itxn.ApplicationCall{Program: b, Fee: 0}) }", "Len(b.Clear())")},
		{"error in two files", "c.go:5:28: E_NAME: none is not declared\nx/bad.go:3:26: E_NAME: gone is not declared", use("var b = Program(\"x/bad.go\")", "none")},
		{"size of the other file", `x/fat.go:1:1: E_SIZE: approval `, use("var b = Program(\"x/fat.go\")", "1")},

		{"no program", `c.go:7:43: E_TYPE: want a name declared with Program`, spawn("Program: 7, Fee: 0")},
		{"bytes as a program", `c.go:7:43: E_TYPE: want a name declared with Program`, spawn("Program: one.Approval(), Fee: 0")},
		{"signature as a program", `c.go:7:54: E_TYPE: x/s.go is a signature program, not a contract`, send("Program: s, Fee: 0")},
		{"two programs", `c.go:7:57: E_INNER: Program sets ApprovalProgram already`, send("Program: b, ApprovalProgram: 0x01, Fee: 0")},
		{"clear pages", `c.go:7:45: E_INNER: Program sets ClearStateProgramPages already`, send("ClearStateProgramPages: []bytes{\"\"}, Program: b, Fee: 0")},
		{"own schema", `c.go:7:57: E_INNER: Program sets GlobalNumUint already`, send("Program: b, GlobalNumUint: 1, Fee: 0")},
		{"own local schema", `c.go:7:57: E_INNER: Program sets LocalNumByteSlice already`, send("Program: b, LocalNumByteSlice: 1, Fee: 0")},
		{"own pages", `c.go:7:57: E_INNER: Program sets ExtraProgramPages already`, send("Program: b, ExtraProgramPages: 1, Fee: 0")},
		{"update without its action", `c.go:7:80: E_INNER: a Program for an existing application is an update, which needs OnCompletion: 4`, send("ApplicationID: 9, Fee: 0, Program: b")},
		{"update with another action", `c.go:7:97: E_INNER: a Program for an existing application is an update`, send("ApplicationID: 9, OnCompletion: 5, Fee: 0, Program: b")},
		{"update with a computed action", `c.go:7:99: E_INNER: a Program for an existing application is an update`, send("ApplicationID: 9, OnCompletion: 2+3, Fee: 0, Program: b")},
		{"creation with a computed action", `c.go:7:71: E_ABI: the action of a creation with Program must be a constant`, send("Program: b, OnCompletion: 2+3, Fee: 0")},
		{"creation by a bare call", `c.go:7:24: E_ABI: x/child.go has no bare creation with action NoOp`, send("Program: one, Fee: 0")},
		{"creation with another action", `c.go:7:24: E_ABI: bare.go has no bare creation with action`, send("Program: b, OnCompletion: 5, Fee: 0")},
		{"creation by a method for calls", `c.go:5:40: E_ABI: x/child.go has no creation by use()byte[] with action NoOp`, app + one + "func f() { Child{Program: one, Fee: 0}.Use() }" + fmt.Sprintf(ending, "1")},
		{"creation by another signature", `c.go:5:40: E_ABI: x/child.go has no creation by create(uint64)void`, app + strings.Replace(one, "Create(n uint64) uint64", "Create(n uint64)", 1) + "func f() { Child{Program: one, Fee: 0}.Create(1) }" + fmt.Sprintf(ending, "1")},
		{"arguments of a creation", "c.go:7:92: E_ABI: x/child.go has no method with this selector", send("Program: one, Fee: 0, ApplicationArgs: []bytes{Selector(\"create()void\")}")},
		{"arguments for calls only", "c.go:7:24: E_ABI: x/child.go has no creation by use()byte[] with action NoOp", send("Program: one, Fee: 0, ApplicationArgs: []bytes{Selector(\"use()byte[]\")}")},
		{"arguments of a bare creation", "c.go:7:90: E_ABI: bare.go has no method with this selector", send("Program: b, Fee: 0, ApplicationArgs: []bytes{\"x\"}")},
		{"no arguments", "c.go:7:24: E_ABI: x/child.go has no bare creation", send("Program: one, Fee: 0, ApplicationArgs: []bytes{}")},
		{"computed selector", "c.go:7:92: E_ABI: the first argument of a creation with Program must be a constant", send("Program: one, Fee: 0, ApplicationArgs: []bytes{Itob(1)}")},
		{"no fee", `c.go:7:24: E_INNER: `, send("Program: b")},
		{"no application", `c.go:7:24: E_INNER: itxn.ApplicationCall needs an ApplicationID, or a Program or ApprovalProgram`, send("Fee: 0")},

		{"method of a contract", `c.go:7:32: E_TYPE: x/child.go has no method Address, only Approval and Clear`, use(one, "one.Address()")},
		{"method of a signature", `c.go:5:30: E_TYPE: x/s.go has no method Approval, only Address`, use("var s = Program(\"x/s.go\", Template(\"MOST\", 1))", "s.Approval()")},
		{"argument of a method", `c.go:7:`, use(one, "Len(one.Clear(1))")},
		{"program as a value", `c.go:7:`, use(one, "one")},
		{"too long for a value", `c.go:5:34: E_TYPE: this program has 5`, use("var l = Program(\"x/long.go\")", "Len(l.Approval())")},
	} {
		t.Run(c.name, func(t *testing.T) {
			bad := app + "func f() uint64 { return gone }" + fmt.Sprintf(ending, "1")
			options := Options{Templates: map[string]string{}, Module: module("bare.go", bare, "x/child.go", child, "x/s.go", lsig, "x/bad.go", bad, "c.go", bad, "sub/sub.go", lib+"sub\n",
				"far/go.mod", "module example.com/far\n", "far/x/b.go", bare, "far/lib/l.go", lib+"lib\nfunc F() uint64 { return 1 }\n", "dir.go/a.go", "", "self.go", use("var a = Program(\"again.go\")", "1"), "again.go", use("var a = Program(\"self.go\")", "1"), "ring.go", use("import \"example.com/m/ring\"", "ring.F()"),
				"ring/r.go", lib+"ring\nvar a = Program(\"ring.go\")\nfunc F() uint64 { return Len(a.Clear()) }", "home/c.go", "",
				"x/fat.go", long, "x/long.go", strings.Replace(long, "//tealgo:app", "//tealgo:app extra=2", 1))}
			if c.name == "no module" {
				options.Module = nil
			} else {
				options.Module.File = "home/c.go"
			}
			if strings.Contains(c.contract, "const m = Template[uint64]") {
				options.Templates["MOST"] = "1"
			}
			out, err := BuildWith("dir/c.go", []byte(c.contract), options)
			var list front.Errors
			if !errors.As(err, &list) || out != nil {
				t.Fatal(err)
			}
			want := strings.Split(c.want, "\n")
			if len(list) != len(want) {
				t.Fatal(err)
			}
			for i, d := range list {
				if !strings.HasPrefix(d.String(), want[i]) {
					t.Errorf("got %s, want %s", d, want[i])
				}
			}
		})
	}
}

// The factory of the ledger tests, whose files lie in real directories. A link
// cannot take the place of a program.
func TestEmbedFiles(t *testing.T) {
	const file = "../m1/testdata/factory.go"
	src, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	m := ModuleOf(file)
	if m.File != "m1/testdata/factory.go" {
		t.Fatal(m.File)
	}
	if _, err := BuildWith(file, src, Options{Module: m}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, text := range map[string]string{"go.mod": "module example.com/m\n", "real.go": bare} {
		if err := os.WriteFile(dir+"/"+name, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("real.go", dir+"/link.go"); err != nil {
		t.Fatal(err)
	}
	for name, good := range map[string]bool{"real.go": true, "link.go": false} {
		_, err := BuildWith(dir+"/c.go", []byte(app+"var b = Program(\""+name+"\")"+fmt.Sprintf(ending, "Len(b.Clear())")), Options{Module: ModuleOf(dir + "/c.go")})
		if (err == nil) != good || !good && !strings.HasSuffix(err.Error(), "link.go is not a regular file") {
			t.Error(name, err)
		}
	}
}

// A literal is the builder written shorter, also as an argument of a call. An
// update checks the ID.
func TestApplicationCall(t *testing.T) {
	const wrap = app + "var b = Program(\"bare.go\")\nvar one = " + given + "\ntype Hook interface { Hook(one appl, two txn) }\n//tealgo:method\nfunc Run(id uint64, who address) {\n%s\n}\n//tealgo:clear\nfunc Clear() bool { return true }\n"
	const update = "Assert(id != 0)\nInnerSet(ApplicationID, id)\nInnerSet(OnCompletion, 4)\nInnerAppend(ApprovalProgramPages, b.Approval())\nInnerAppend(ClearStateProgramPages, b.Clear())\nInnerFee(0)\n"
	const create = "InnerAppend(ApprovalProgramPages, b.Approval())\nInnerAppend(ClearStateProgramPages, b.Clear())\nInnerFee(0)\n"
	for _, c := range [][2]string{
		{"itxn.Submit(itxn.ApplicationCall{ApplicationID: id, OnCompletion: 4, Program: b, Fee: 0}, itxn.ApplicationCall{Program: b, Fee: 0})",
			"InnerBegin(appl)\n" + update + "InnerNext(appl)\n" + create + "InnerSubmit()"},
		{"itxn.Submit(itxn.ApplicationCall{ApplicationID: id, Accounts: []address{who, who}, Note: \"n\", Fee: itxn.DefaultFee()})",
			"InnerBegin(appl)\nInnerSet(ApplicationID, id)\nInnerAppend(Accounts, who)\nInnerAppend(Accounts, who)\nInnerSet(Note, \"n\")\nInnerDefaultFee()\nInnerSubmit()"},
		{"itxn.Submit(itxn.ApplicationCall{Program: one, ApplicationArgs: []bytes{Selector(\"create(uint64)uint64\"), Itob(id)}, Fee: 0})",
			"InnerBegin(appl)\nInnerAppend(ApprovalProgramPages, one.Approval())\nInnerAppend(ClearStateProgramPages, one.Clear())\nInnerSet(ExtraProgramPages, 1)\nInnerSet(GlobalNumUint, 3)\n" +
				"InnerSet(GlobalNumByteSlice, 2)\nInnerSet(LocalNumUint, 1)\nInnerSet(LocalNumByteSlice, 2)\nInnerAppend(ApplicationArgs, Selector(\"create(uint64)uint64\"))\nInnerAppend(ApplicationArgs, Itob(id))\nInnerFee(0)\nInnerSubmit()"},
		{"Hook{ApplicationID: id, Fee: 0}.Hook(itxn.ApplicationCall{Program: b, Fee: 0}, itxn.ApplicationCall{ApplicationID: id, OnCompletion: 4, Program: b, Fee: 0})",
			"InnerBegin(appl)\n" + create + "InnerNext(appl)\n" + update + "InnerNext(appl)\nInnerSet(ApplicationID, id)\nInnerFee(0)\nInnerAppend(ApplicationArgs, Selector(\"hook(appl,txn)void\"))\nInnerSubmit()"},
	} {
		var code [2][]byte
		for i, body := range c {
			a, err := BuildWith("c.go", fmt.Appendf(nil, wrap, body), Options{Module: module("bare.go", bare, "x/child.go", child)})
			if err != nil {
				t.Fatal(err)
			}
			code[i] = a.Files["approval.bin"]
		}
		if !bytes.Equal(code[0], code[1]) {
			t.Errorf("%s is not\n%s", c[0], c[1])
		}
	}
}

// An address reaches another program as a literal, as a constant or as an own
// template. A text of digits is no number there, whatever its type.
func TestEmbedAddress(t *testing.T) {
	const who = "Template(\"WHO\", "
	pays := "//tealgo:lsig\npackage s\nconst who = Template[address](\"WHO\")\n//tealgo:sign pay\nfunc Approve() bool { return txn.Receiver == who && txn.Fee == 0 && txn.RekeyTo == Zero() && txn.CloseRemainderTo == Zero() }\n"
	build := func(top, value string) (*Artifact, error) {
		src := app + top + "\nvar s = Program(\"pays.go\", " + who + value + "))\n//tealgo:method\nfunc Run() address { return s.Address() }\n" + tail
		return BuildWith("c.go", []byte(src), Options{Module: module("pays.go", pays, "number.go", lsig), Templates: map[string]string{"MINE": known}})
	}
	const mine = "const mine = Template[address](\"MINE\")\n"
	own, err := BuildWith("pays.go", []byte(pays), Options{Templates: map[string]string{"WHO": known}})
	if err != nil {
		t.Fatal(err)
	}
	want := account.Of(own.Files["program.bin"])
	for name, c := range map[string][2]string{
		"literal":  {mine, `Address("` + known + `")`},
		"space":    {mine, `avm.Address("` + known + `")`},
		"constant": {mine + `const to = Address("` + known + `")`, "to"},
		"own type": {mine + "type Owner address\nconst to = Owner(Address(\"" + known + "\"))", "to"},
		"template": {mine, "mine"},
	} {
		a, err := build(c[0], c[1])
		if err != nil {
			t.Errorf("%s: %v", name, err)
		} else if !bytes.Contains(a.Files["approval.bin"], want[:]) || !strings.Contains(string(a.Files["manifest.json"]), `{"name":"WHO","type":"address","value":"`+known+`"}`) {
			t.Error(name, "gives another account")
		}
	}
	for _, value := range []string{`"` + known + `"`, "5", "true"} {
		if _, err := build(mine, value); err == nil || !strings.Contains(err.Error(), "E_TYPE: pays.go: the value of template WHO is no address: that is 58 characters") {
			t.Errorf("%s: %v", value, err)
		}
	}
	for _, top := range []string{`const m string = "16"`, "type Text bytes\nconst m Text = \"16\"", `const m = Address("` + known + `")`} {
		src := app + top + "\nvar s = Program(\"x/s.go\", Template(\"MOST\", m))\n//tealgo:method\nfunc Run() address { return s.Address() }\n" + tail
		if _, err := BuildWith("c.go", []byte(src), Options{Module: module("x/s.go", lsig)}); err == nil || !strings.Contains(err.Error(), "x/s.go: the value of template MOST is not a uint64 literal") {
			t.Errorf("%s: %v", top, err)
		}
	}
}
