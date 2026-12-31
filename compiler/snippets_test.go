package compiler

import (
	"errors"
	"go/format"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// snippet is what an example of a document needs around it to be a program.
type snippet struct {
	text  string            // @ is the example. @1 and @2 are its parts before and after the first blank line
	fill  []string          // old and new text, for what the document leaves out
	files map[string]string // other files of the module
	as    string            // the example is this file of the module, for the next ones under the heading
	set   map[string]string // values of templates
	from  int               // the oldest AVM version, or zero for all
	other bool              // ordinary Go
}

const (
	anything = "//tealgo:method\nfunc Other() {}\n" + tail
	reserved = "//tealgo:app global=4,4 local=4,4\npackage p\n"
)

// body puts the example into a method.
func body(top, parameters, end string) string {
	return head + top + "\n//tealgo:method\nfunc Run(" + parameters + ") {\n@\n" + end + "\n}\n" + tail
}

// everyday is the method around the examples of the statements.
var everyday = snippet{text: strings.Replace(body("type Row struct { Amount uint64 }\nvar balances = BoxMap[address, uint64](\"b\")\nvar deposits = Local[uint64](\"d\")", "paid, amount, flags, count, n uint64, on bool, who address, note bytes, rows [2]Row, grid [4][4]uint64", "return paid"), ") {\n@", ") uint64 {\n@", 1)}

// snippets has the examples that are no whole contract and no list of
// declarations, by document and heading, in their order under it. Those of the
// documents that stay private are in documents_test.go.
var snippets = map[string][]snippet{
	"examples/golden/README.md#Using the Go clients": {{other: true}}, // see tealtest/golden/walkthrough_test.go
	"docs/CLIENTS.md#Contract tests in Go":           {{other: true}}, // see tealtest/oracle_test.go
	"docs/CLIENTS.md#A state to start from":          {{other: true}}, // see tealtest/prepare_test.go
	"docs/CLIENTS.md#Private functions":              {{other: true}}, // see tealtest/private_test.go

	"docs/TealGo.md#Raw arguments and results": {{text: "//tealgo:app global=1,1\npackage p\n@" + tail}},
	"docs/TealGo.md#Loops":                     {{text: body("func visit(n uint64) {}\nfunc add(i, v uint64) {}", "row [3]uint64", "")}},

	"docs/ACCESS-LISTS.md#Methods that need the separate lists": {{fill: []string{"Pay_out(to account", "Pay_listed(to account", "{ ... }", "{}"}}},
	"docs/ACCESS-LISTS.md#Tests":                                {{other: true}},

	"docs/STDLIB.md#ARC-200 tokens": {{text: "//tealgo:app global=16,16\npackage p\nimport \"tealgo/arc200\"\n@" + anything},
		{text: "//tealgo:app global=16,16\npackage p\nimport \"tealgo/arc200\"\nimport \"tealgo/guard\"\n@" + anything}},
	"docs/STDLIB.md#Smart ASAs": {{text: "//tealgo:app global=16,16\npackage p\nimport \"tealgo/smartasa\"\nvar limit = Global[uint64](\"limit\")\n" +
		"var errLimit = errors.New(\"over the limit\")\n@" + anything}},
	"docs/STDLIB.md#Smart ASAs of other applications": {{text: "//tealgo:app global=16,16\npackage p\nimport \"tealgo/smartasaclient\"\n" +
		"var assetID = Global[uint64](\"asset\")\nvar counted = Global[uint64](\"counted\")\nvar shares = BoxMap[address, uint64](\"s\")\n@" + anything}},
	"docs/STDLIB.md#Owner, roles and pause":     {{text: "//tealgo:app global=16,16\npackage p\n@" + tail}},
	"docs/STDLIB.md#Accounts, blocks and names": {{text: body("import \"tealgo/tx\"", "i uint64", "")}},

	"docs/TealGo.md#Standards":                                             {{text: "@" + anything, fill: []string{"//tealgo:implements arc73,arc200\n", ""}}},
	"docs/TealGo.md#Method names":                                          {{text: "//tealgo:app global=1,1\npackage p\nvar total = Global[uint64](\"t\")\nvar owner = Global[address](\"o\")\n@" + tail}},
	"docs/TealGo.md#Shared packages":                                       {{as: "lib/owner/owner.go"}, {text: "@" + tail}},
	"skills/tealgo/references/signatures.md#One account for each customer": {{text: sigHead + "@\n" + paidByOther + "func Approve() bool { return customer > 1 }\n"}, {other: true}}, // see TestGuideFill in tealtest
	"docs/TealGo.md#Values after the build":                                {{set: map[string]string{"TREASURY": known}}},
	"docs/TealGo.md#Filling in values":                                     {{other: true}}, // see ExampleOpen in package fill
	"docs/TealGo.md#Template variables":                                    {{text: head + "@" + anything, set: map[string]string{"FEE": "5", "OPEN": "true", "RECEIVER": known, "KEY": `"k"`}}},
	"docs/TealGo.md#Signature programs":                                    {{text: "@", set: map[string]string{"RECEIVER": known, "LOCK": "0x" + strings.Repeat("08", 32)}}},
	"docs/TealGo.md#Checks from the library":                               {{text: "@", set: map[string]string{"RECEIVER": known}}},
	"docs/TealGo.md#Decisions about the account":                           {{text: "//tealgo:lsig\npackage p\n@func Approve() bool { return true }\n"}},
	"docs/TealGo.md#Transaction literals":                                  {{text: body("", "registry, n, first, last, dilution, id uint64, vote, selection [32]byte, proof [64]byte, next address", "")}},
	"docs/TealGo.md#Programs of other contracts": {{text: "@" + tail, files: map[string]string{
		"contracts/counter.go": "//tealgo:app\npackage counter\nconst fee = Template[uint64](\"FEE\")\nconst name = Template[bytes](\"NAME\")\n" +
			"//tealgo:create\nfunc Create(owner address) uint64 { return 0 }\n//tealgo:method\nfunc Add(n uint64) uint64 { return n + fee + len(name) }\n" + tail,
		"contracts/better.go": "//tealgo:app\npackage better\n//tealgo:method call UpdateApplication\nfunc Update() {}\n" + tail,
		"contracts/escrow.go": "//tealgo:lsig\npackage escrow\n//tealgo:sign pay\nfunc Approve() bool {\nAssert(txn.RekeyTo == Zero() && txn.CloseRemainderTo == Zero())\nreturn txn.Fee <= 1000\n}\n",
	}}},
	"docs/TealGo.md#Creating and updating": {{text: body("var better = Program(\"contracts/better.go\")\n", "id uint64", ""),
		files: map[string]string{"contracts/better.go": "//tealgo:app\npackage better\n//tealgo:bare create NoOp\nfunc Create() {}\n" + tail}}},
	"docs/TealGo.md#Keyed state and single boxes": {{text: "@" + tail}},
	"docs/TealGo.md#Large boxes and parts":        {{text: body("type Row struct {\nAmount uint64\nClosed bool\n}\nvar rows = Box[[300]Row](\"rows\")", "id, a, b uint64", "")}},
	"docs/TealGo.md#Fixed-point values":           {{text: body("", "price ufixed64x6", "Log(Encode(cents))")}},
	"docs/TealGo.md#Opcode budget":                {{text: body("", "base, exponent, modulus bytes", "Log(x)"), from: 14}},
	"docs/TealGo.md#Slices": {
		{text: body("", "b bytes, xs [9]uint64, i, j uint64", ""), fill: []string{"b[i:j] ", "_ = b[i:j] ", "b[i:] ", "_ = b[i:] ", "b[:j] ", "_ = b[:j] ", "b[i] ", "_ = b[i] ", "xs[i:j] ", "_ = xs[i:j] "}},
		{text: body("", "b bytes, i, j uint64", "Log(part)")}},
	"docs/TealGo.md#Curves, proofs and field hashes": {{text: body("", "id uint64, digest, r, s, a, twos, ones, data, proof, key bytes", "Assert(ok)\nLog(Encode(x) + Encode(y) + Encode(output))")}},
	"docs/TealGo.md#Base64 and JSON":                 {{text: body("", "payload bytes", "Log(bytes(user) + Itob(until))")}},
	"docs/TealGo.md#Loops that end at run time": {{text: body("type Row struct { Amount uint64 }\nfunc settle(debt uint64) uint64 { return debt / 2 }\nfunc slots() uint64 { return 3 }\n"+
		"func visit(n uint64) {}\nfunc done(n uint64) bool { return n == 0 }\nfunc next(n uint64) uint64 { return n / 2 }", "debt, at uint64, data bytes, rows []Row", "Log(Itob(sum + total))"),
		fill: []string{"for debt > 0", "var round, sum, total uint64\nfor debt > 0"}}},
	"docs/TealGo.md#Bounds": {{text: body("func visit(n uint64) {}", "n uint64", "")},
		{text: body("func settle(debt uint64) uint64 { return debt / 2 }", "debt uint64", "")}},
	"docs/TealGo.md#Growing arrays": {{text: body("", "a, b uint64, ys []uint64", "Log(Encode(rest) + Itob(last))")},
		{text: body("func price(n uint64) uint64 { return n }", "n uint64", "Log(Encode(xs))")}},
	"docs/TealGo.md#Assignment with an operator":     {everyday},
	"docs/TealGo.md#if":                              {everyday},
	"docs/TealGo.md#switch":                          {everyday},
	"docs/TealGo.md#Labels":                          {everyday},
	"docs/TealGo.md#Loops without a name and blocks": {{text: body("", "total, rounds uint64, seed bytes", "Log(Itob(total))")}},
	"docs/TealGo.md#Loops with a start and a step":   {{text: body("func visit(n uint64) {}", "total uint64, data bytes, first, last uint64", "Log(Itob(total))")}},
	"docs/TealGo.md#Storage like variables and maps": {{text: reserved + "@" + tail}},
}

// taught has the documents that people and agents copy from. tealgo vet must
// say nothing about their examples, not even a hint.
var taught = regexp.MustCompile(`(^|/)(README|AGENTS|SKILL|GUIDE)\.md$|(^|/)skills/`)

// TestSnippets builds every example in Go syntax of every document. An example
// that has a package clause is a whole program, and any other is a list of
// declarations, unless snippets says more. A document that is not here has none:
// the public repository has fewer of them.
func TestSnippets(t *testing.T) {
	fence := regexp.MustCompile("(?ms)^(#+ [^\n]*)$|^```([^\n]*)\n(.*?)^```$")
	used := map[string]int{}
	documents := map[string]bool{}
	var paths []string
	for _, root := range []string{"../README.md", "../AGENTS.md", "../docs", "../examples", "../skills", "../release", "../x"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) {
				return nil // the public repository has no release directory
			}
			if filepath.Ext(path) == ".md" {
				paths = append(paths, path)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range paths {
		text, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		name, _ := filepath.Rel("..", path)
		name = filepath.ToSlash(name)
		documents[name] = true
		module, place := "", name+"#"
		for _, m := range fence.FindAllStringSubmatch(string(text), -1) {
			if m[1] != "" {
				module, place = t.TempDir(), name+"#"+strings.TrimLeft(m[1], "# ")
				continue
			}
			if m[2] != "go" {
				if m[2] != "text" && strings.Contains("\n"+m[3], "\n//tealgo:") {
					t.Errorf("%s: a program in a block of the kind %q", place, m[2])
				}
				continue
			}
			var s snippet
			if n := used[place]; n < len(snippets[place]) {
				s = snippets[place][n]
			}
			used[place]++
			t.Run(place, func(t *testing.T) { s.build(t, name, module, m[3]) })
		}
	}
	for _, place := range slices.Sorted(maps.Keys(snippets)) {
		if name, _, _ := strings.Cut(place, "#"); documents[name] && used[place] < len(snippets[place]) {
			t.Errorf("%s has %d examples, not %d", place, used[place], len(snippets[place]))
		}
	}
	if used["docs/TealGo.md#switch"] == 0 {
		t.Error("no example was found")
	}
}

func (s snippet) build(t *testing.T, document, module, example string) {
	if _, err := format.Source([]byte(example)); err != nil && !strings.HasPrefix(example, "//tealgo:") {
		t.Error(err)
	}
	if s.other || strings.HasPrefix(example, "\t") {
		return // part of an ordinary Go test, see tealtest/guide_test.go
	}
	files := maps.Clone(s.files)
	if files == nil {
		files = map[string]string{}
	}
	files["go.mod"] = "module example.com/shop\n"
	if s.as != "" {
		files[s.as] = example
	}
	for name, text := range files {
		path := filepath.Join(module, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if s.as != "" {
		return
	}
	switch whole := regexp.MustCompile(`(?m)^package `).MatchString(example); {
	case s.text != "":
	case whole:
		s.text = "@"
	default:
		s.text = head + "@" + anything
	}
	if len(s.fill) > 0 {
		example = strings.NewReplacer(s.fill...).Replace(example)
	}
	first, second, _ := strings.Cut(example, "\n\n")
	src := strings.NewReplacer("@1", first, "@2", second, "@", example).Replace(s.text)
	for _, version := range []int{13, 14} {
		if version < s.from {
			continue
		}
		a, err := BuildWith("p.go", []byte(src), Options{AVM: version, Templates: s.set, Module: ModuleOf(filepath.Join(module, "contracts/p.go")), Vet: taught.MatchString(document)})
		if err != nil {
			t.Errorf("AVM %d: %v\n%s", version, err, src)
			continue
		}
		for _, f := range slices.Concat(a.Vet, a.Style) {
			t.Errorf("AVM %d: tealgo vet: %s: %v\n%s", version, f.ID, f.Reason, strings.Split(src, "\n")[f.Line-1])
		}
	}
}
