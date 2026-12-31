package compiler

import (
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/front"
)

// The table of the promise: which entry holds what TealGo has. The names come
// from the lists of the compiler, the page and the library, so a new built-in,
// field, option, heading or library function without an entry fails here. Give it
// a source under testdata/promise, or a reason below if nothing can hold it.

// pageHeld names the entries for each heading of docs/TealGo.md, or the reason
// why it has none, which begins with a dash. A name without a directory is one of
// any release, the newest if it changed.
var pageHeld = map[string]string{
	"Source files":                       "forms counter",
	"Declarations of a file":             "forms numbers everyday",
	"Worked example":                     "counter",
	"Directives and routes":              "routes router",
	"Directives":                         "routes arguments sign_any",
	"Method names":                       "routes arguments",
	"Generated dispatch":                 "routes",
	"Wire types":                         "arguments numbers",
	"Arguments of a method":              "arguments",
	"References and transactions":        "arguments",
	"Raw arguments and results":          "arguments",
	"Results of a method":                "arguments formats",
	"Manual dispatch":                    "router",
	"Standards":                          "nft coin smart",
	"Exceptions to the static checks":    "groups",
	"Types":                              "numbers formats",
	"Built-in types":                     "numbers formats",
	"Integer widths and fixed point":     "numbers math",
	"Fixed-point values":                 "numbers",
	"Declared types":                     "forms numbers",
	"Short literals and named arrays":    "forms everyday",
	"Zero values":                        "forms",
	"Constants":                          "forms formats",
	"Constant declarations":              "forms",
	"Constants in functions":             "forms",
	"Array lengths":                      "forms formats",
	"Sizes, selectors and literals":      "formats numbers",
	"Template variables":                 "templates",
	"Values of templates":                "templates",
	"Templates in the manifest":          "templates",
	"Values after the build":             "later_values",
	"Files of an unfilled program":       "later_values",
	"Filling in values":                  "later_values",
	"Expressions":                        "forms statements",
	"Order and failure":                  "forms statements",
	"Arithmetic on every width":          "everyday numbers",
	"Wide and wrapping operations":       "numbers",
	"Big integers":                       "numbers avm14/verify",
	"Bit operators on wide integers":     "numbers",
	"Comparing records, arrays and text": "everyday forms",
	"Bytes and numbers":                  "formats",
	"Text and characters":                "formats",
	"Slices":                             "slices formats",
	"Growing arrays":                     "forms",
	"Searching and joining":              "formats",
	"Built-in functions of Go":           "statements forms",
	"Statements":                         "statements",
	"Variables":                          "statements forms",
	"Assignment":                         "statements everyday",
	"Assignment with an operator":        "statements everyday",
	"Assigning to several elements":      "everyday",
	"if":                                 "statements",
	"switch":                             "statements",
	"Labels":                             "statements",
	"Loops":                              "statements forms",
	"Loops that end at run time":         "forms",
	"Bounds":                             "- a bound describes the program and can change",
	"Loops with a start and a step":      "forms",
	"Loops over bytes":                   "forms everyday",
	"Loops without a name and blocks":    "forms",
	"Ends of paths":                      "forms",
	"Unused variables":                   "- the section has a refusal only, which can become a permission",
	"Functions and methods":              "forms",
	"Private functions":                  "forms",
	"Transactions in private functions":  "passed",
	"Methods":                            "forms",
	"Methods that change a variable":     "forms",
	"Generic functions":                  "forms",
	"Storage":                            "stores savings",
	"Storage like variables and maps":    "savings stores",
	"Global and local state":             "stores routes",
	"Schema":                             "stores calls",
	"Box maps":                           "stores maps",
	"Keyed state and single boxes":       "stores",
	"Maps in state":                      "stores",
	"Single boxes":                       "stores",
	"A value of another length":          "stores",
	"Large boxes and parts":              "stores others",
	"Order of the steps":                 "stores savings",
	"Collisions":                         "- the section has refusals only, which can become permissions",
	"Stored bytes next to PuyaPy":        "- another compiler made the bytes that it compares, ours are in stores",
	"Storage in the interface":           "stores",
	"Explicit storage operations":        "stores",
	"Boxes of other applications":        "others",
	"Access settings":                    "others",
	"Rules of the ledger":                "others",
	"Access in the manifest":             "others",
	"Accounts and fields":                "facts members",
	"Fields":                             "facts members",
	"Other transactions of the group":    "members",
	"Ledger reads":                       "facts",
	"Scratch slots":                      "members",
	"Calls and inner transactions":       "groups calls",
	"Inner transactions":                 "groups literals",
	"Transaction literals":               "groups literals",
	"Typed calls":                        "calls",
	"Declarations from an ARC-56 file":   "- it is about tealgo interface, and calls has what that writes",
	"Fields of the call":                 "calls",
	"Arguments of the call":              "calls",
	"Results of the call":                "calls",
	"Programs of other contracts":        "calls literals",
	"Declaration":                        "calls literals",
	"Creating and updating":              "calls",
	"Programs as values":                 "calls",
	"Size":                               "large",
	"Embedded programs in the output":    "calls",
	"Explicit inner transactions":        "groups calls",
	"Opcode budget":                      "groups curves",
	"Events and errors":                  "events till",
	"Assertions and logs":                "events till",
	"Named errors":                       "savings",
	"Errors that log their code":         "till smart",
	"Events":                             "events nft",
	"Cryptography and data formats":      "curves formats",
	"Curves, proofs and field hashes":    "curves",
	"Trap or false":                      "curves",
	"Cost and availability":              "- the cost of an instruction can change",
	"Base64 and JSON":                    "formats",
	"Base64 text":                        "formats",
	"JSON text":                          "formats",
	"Cost":                               "- the cost of an instruction can change",
	"Packages":                           "forms helpers",
	"Shared packages":                    "forms vault",
	"Where packages are":                 "forms vault",
	"Packages of other repositories":     "- TestPromisedCopies builds copied/shop.go",
	"What a package may contain":         "forms vault",
	"Names of a package":                 "forms helpers",
	"Packages in the output":             "forms helpers",
	"Signature programs":                 "escrow sign_any",
	"Checks from the library":            "sign_checks sign_any",
	"Arguments of a signature":           "escrow sign_any",
	"Available operations":               "sign_any sign_axfer",
	"Decisions about the account":        "sign_any sign_keyreg sign_axfer sign_afrz",
	"Size and budget":                    "- it has the prices and limits of the ledger",
	"Files of a signature program":       "escrow",
	"Limits on the fee":                  "sign_keyreg sign_any",
	"Limits":                             "- it has the limits of the ledger",
	"Rules of the ledger for a call":     "- they are rules of the ledger and not of the compiler",
	"Limits of the target":               "- they are limits of the ledger, 0.9.tsv of tools/room holds what fits them",
	"Sizes of some forms":                "- the page promises no size",
	"Room for variables":                 "- 0.9.tsv of tools/room holds what fits",
	"Build failures":                     "- an identifier can become a permission, compiler/reject_test.go holds what each means",
	"What stays":                         "- this test is about it",
	"What a change has to name":          "- this test is about it",
	"What 1.0 will promise":              "- it is about a later version",
	"Differences to Go":                  "forms statements everyday",
}

// unheld has the reasons for all other names, by the row without its last part
// or by the whole one.
var unheld = map[string]string{
	"field\tecdsa_pk_recover Secp256r1": "the page refuses this curve, because the node always fails",
	"field\titxn_field Type":            "the page refuses this field, a transaction gets its kind from InnerBegin or a literal",
}

const tableFile = "testdata/promise/held.tsv"

// TestPromiseTable compares testdata/promise/held.tsv with the entries. It is a
// list to read, and TEALGO_PROMISE=record writes it.
func TestPromiseTable(t *testing.T) {
	holds := map[string][]string{} // row -> entries
	sources, err := filepath.Glob("testdata/promise/*/*.go")
	if err != nil || len(sources) == 0 {
		t.Fatal(err)
	}
	entries, changed := map[string]bool{}, changes(t)
	for _, source := range sources {
		name := strings.TrimSuffix(strings.TrimPrefix(source, "testdata/promise/"), ".go")
		if changed[name] {
			continue
		}
		if dir, short, _ := strings.Cut(name, "/"); dir != early {
			name = short
		}
		entries[name] = true
		for row := range usedBy(t, source) {
			holds[row] = append(holds[row], name)
		}
	}
	rows := promisedNames(t)
	var out strings.Builder
	out.WriteString("# What TealGo has and which entries of the promise hold it, see TestPromiseTable. Written by the test.\n")
	seen := map[string]bool{}
	missed := map[string][]string{}
	for _, row := range rows {
		if seen[row] {
			t.Fatal("twice: ", row)
		}
		seen[row] = true
		by := holds[row]
		kind, rest, _ := strings.Cut(row, "\t")
		reason := unheld[row]
		if kind == "section" {
			reason = pageHeld[rest]
			if !strings.HasPrefix(reason, "- ") {
				by = strings.Fields(reason)
				for _, name := range by {
					if !entries[name] {
						t.Errorf("%s names %s, which is no entry", rest, name)
					}
				}
				reason = ""
			}
			reason = strings.TrimPrefix(reason, "- ")
		} else if reason == "" {
			group, _, _ := strings.Cut(rest, " ")
			reason = unheld[kind+"\t"+group]
		}
		switch {
		case len(by) == 0 && reason == "":
			missed[kind] = append(missed[kind], rest)
			continue
		case len(by) > 0 && reason != "":
			t.Errorf("%q has a reason and the entries %v", row, by)
		case len(by) > 4: // the first ones do
			by = append(slices.Clone(by[:4]), fmt.Sprintf("and %d more", len(by)-4))
		}
		if len(by) == 0 {
			by = []string{"no entry: " + reason}
		}
		out.WriteString(row + "\t" + strings.Join(by, " ") + "\n")
	}
	for _, kind := range slices.Sorted(maps.Keys(missed)) {
		t.Errorf("no entry of the promise has these %d of the kind %s:\n%s", len(missed[kind]), kind, strings.Join(missed[kind], "\n"))
	}
	for name := range pageHeld {
		if !seen["section\t"+name] {
			t.Errorf("docs/TealGo.md has no heading %q, see pageHeld", name)
		}
	}
	for name := range unheld {
		if !slices.ContainsFunc(rows, func(row string) bool { return row == name || strings.HasPrefix(row, name+" ") }) {
			t.Errorf("nothing has the name %q, see unheld", name)
		}
	}
	if os.Getenv("TEALGO_PROMISE") != "" {
		if err := os.WriteFile(tableFile, []byte(out.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if old, err := os.ReadFile(tableFile); !t.Failed() && (err != nil || string(old) != out.String()) {
		t.Errorf("%s is not what the entries hold, TEALGO_PROMISE=record writes it: %v", tableFile, err)
	}
}

// fieldOps has one instruction for each table of fields, the one that a row
// names. The others with the same fields count for it.
var fieldOps = map[string]string{"txna": "txn", "txnas": "txn", "gtxn": "txn", "gtxna": "txn", "gtxnas": "txn", "gtxns": "txn", "gtxnsa": "txn", "gtxnsas": "txn",
	"gitxn": "itxn", "gitxna": "itxn", "gitxnas": "itxn", "itxna": "itxn", "itxnas": "itxn"}

// effects are the fields that only a transaction that has run has. A field that
// a program sets says nothing new when it is read back.
var effects = []string{"Logs", "NumLogs", "LastLog", "CreatedAssetID", "CreatedApplicationID"}

// promisedNames lists all rows in the order of the table.
func promisedNames(t *testing.T) []string {
	var rows []string
	page, err := os.ReadFile("../docs/TealGo.md")
	if err != nil {
		t.Fatal(err)
	}
	fenced, grammar := false, false
	for line := range strings.Lines(string(page)) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "```") {
			fenced, grammar = !fenced, line == "```text"
		} else if title := strings.TrimLeft(line, "#"); !fenced && strings.HasPrefix(line, "##") {
			rows = append(rows, "section\t"+strings.TrimSpace(title))
		} else if grammar && strings.HasPrefix(line, "//tealgo:") {
			for _, name := range optionsOf(t, line) {
				if row := "directive\t" + name; !slices.Contains(rows, row) {
					rows = append(rows, row)
				}
			}
		}
	}
	standards, err := os.ReadFile("front/standards.tsv")
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(standards)) {
		name, _, _ := strings.Cut(line, "\t")
		if row := "directive\timplements " + name; !slices.Contains(rows, row) {
			rows = append(rows, row)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(front.Members("avm"))) {
		rows = append(rows, "built-in\t"+name)
	}
	ops := avm.V14.Ops
	for _, op := range slices.Sorted(maps.Keys(ops)) {
		if fieldOps[op] != "" {
			continue
		}
		for _, name := range slices.Sorted(maps.Keys(ops[op].Types)) {
			if op == "itxn" && !slices.Contains(effects, name) {
				continue
			}
			rows = append(rows, "field\t"+op+" "+name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(offered(t))) {
		rows = append(rows, "library\t"+libraryName(name))
	}
	return slices.Compact(rows)
}

var libraryDecl = regexp.MustCompile(`^(\w+): (?:func (?:\([^)]*\) )?)?(\w+)`)

// libraryName shortens a declaration of offered to its package and name.
func libraryName(decl string) string {
	m := libraryDecl.FindStringSubmatch(decl)
	return m[1] + " " + m[2]
}

var placeholders = map[string][]string{
	"PHASE":   {"create", "call"},
	"ACTIONS": {"NoOp", "OptIn", "CloseOut", "UpdateApplication", "DeleteApplication"},
	"RISKS":   {"rekey", "close", "asset-close", "fee", "group"},
}

// optionsOf turns a line of the page's list of directives into rows: one for the
// directive, one for each option and one for each choice of it.
func optionsOf(t *testing.T, line string) (names []string) {
	words := strings.Fields(strings.NewReplacer("[", "", "]", "").Replace(strings.TrimPrefix(line, "//tealgo:")))
	what := words[0]
	names = []string{what}
	for _, word := range words[1:] {
		switch key, values, option := strings.Cut(word, "="); {
		case word == "ACTIONS": // with the phase
		case word == "PHASE":
			for _, phase := range placeholders["PHASE"] {
				for _, action := range placeholders["ACTIONS"] {
					if phase == "create" && (action == "CloseOut" || action == "UpdateApplication") {
						continue
					}
					names = append(names, what+" "+phase+" "+action)
				}
			}
		case option && placeholders[values] != nil:
			for _, v := range placeholders[values] {
				names = append(names, what+" "+key+"="+v)
			}
		case option && strings.ToUpper(values) != values:
			for _, v := range strings.Split(values, "|") {
				names = append(names, what+" "+key+"="+v)
			}
		case option:
			names = append(names, what+" "+key+"=")
		case strings.Contains(word, "|"):
			for _, v := range strings.Split(word, "|") {
				names = append(names, what+" "+v)
			}
		case strings.ToUpper(word) != word:
			names = append(names, what+" "+word)
		}
	}
	return names
}

// directivesOf gives the same rows for a directive of a source.
func directivesOf(line string) (names []string) {
	words := strings.Fields(strings.TrimPrefix(line, "//tealgo:"))
	what := words[0]
	names = []string{what}
	switch what {
	case "allow":
		return append(names, what+` "reason"`)
	case "implements":
		for _, name := range strings.Split(words[1], ",") {
			names = append(names, what+" "+name)
			if base, _, extension := strings.Cut(name, "-"); extension { // it includes the base
				names = append(names, what+" "+base)
			}
		}
		return names
	}
	for i, word := range words[1:] {
		key, values, option := strings.Cut(word, "=")
		switch {
		case (word == "create" || word == "call") && len(words) > i+2:
			for _, action := range strings.Split(words[i+2], ",") {
				names = append(names, what+" "+word+" "+action)
			}
		case option:
			names = append(names, what+" "+key+"=")
			for _, v := range strings.Split(values, ",") {
				names = append(names, what+" "+key+"="+v)
			}
		default:
			names = append(names, what+" "+word)
		}
	}
	return names
}

// usedBy finds the rows that an entry has, with the packages that it imports,
// the contracts that it embeds and those that are there before.
func usedBy(t *testing.T, source string) map[string]bool {
	var e entry
	text, err := os.ReadFile(strings.TrimSuffix(source, ".go") + ".json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(text, &e); err != nil {
		t.Fatal(source, err)
	}
	dir := filepath.Dir(source)
	files := []string{source}
	programs := map[string]map[string]string{source: e.Templates}
	for _, peer := range e.Peers {
		files, programs[filepath.Join(dir, peer)] = append(files, filepath.Join(dir, peer)), nil
	}
	rows := map[string]bool{}
	packages := map[string]bool{}
	for i := 0; i < len(files); i++ {
		tree := token.NewFileSet()
		parsed, err := parser.ParseFile(tree, files[i], nil, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		more := func(file string) {
			if !slices.Contains(files, file) {
				files = append(files, file)
			}
		}
		library := map[string]bool{}
		for _, s := range parsed.Imports {
			path := strings.Trim(s.Path.Value, `"`)
			if name, ok := strings.CutPrefix(path, "tealgo/"); ok {
				library[name], packages[name] = true, true
				for decl := range offered(t) {
					// What it stores belongs to the package, whoever uses it.
					if short := libraryName(decl); strings.HasPrefix(short, name+" ") && !ast.IsExported(strings.TrimPrefix(short, name+" ")) {
						rows["library\t"+short] = true
					}
				}
				continue
			}
			parts, err := filepath.Glob(filepath.Join("..", strings.TrimPrefix(path, "github.com/AlgoNode/tealgo/"), "*.go"))
			if err != nil || len(parts) == 0 {
				t.Fatal(path, err)
			}
			for _, part := range parts {
				more(part)
			}
		}
		for _, group := range parsed.Comments {
			for _, c := range group.List {
				if strings.HasPrefix(c.Text, "//tealgo:") {
					for _, name := range directivesOf(c.Text) {
						rows["directive\t"+name] = true
					}
				}
			}
		}
		names := front.Members("avm")
		declared := map[string]bool{}
		for _, d := range parsed.Decls {
			if f, ok := d.(*ast.FuncDecl); ok && f.Recv == nil {
				declared[f.Name.Name] = true
			}
		}
		ast.Inspect(parsed, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.SelectorExpr:
				id, ok := n.X.(*ast.Ident)
				if ok && id.Name == "avm" {
					rows["built-in\t"+n.Sel.Name] = true
				} else if ok && library[id.Name] {
					rows["library\t"+id.Name+" "+n.Sel.Name] = true
				}
				ast.Inspect(n.X, func(m ast.Node) bool {
					if id, ok := m.(*ast.Ident); ok && names[id.Name] != "" && !declared[id.Name] {
						rows["built-in\t"+id.Name] = true
					}
					return true
				})
			case *ast.CallExpr:
				fun := n.Fun
				if at, ok := fun.(*ast.IndexExpr); ok { // Decode[T](x)
					fun = at.X
				}
				if id, ok := fun.(*ast.Ident); ok && names[id.Name] != "" && !declared[id.Name] {
					rows["built-in\t"+id.Name] = true
				}
				if at, ok := fun.(*ast.SelectorExpr); ok {
					if id, ok := at.X.(*ast.Ident); ok && id.Name == "itxn" && at.Sel.Name == "DefaultFee" {
						rows["built-in\tInnerDefaultFee"] = true
					}
				}
				if id, ok := fun.(*ast.Ident); ok && id.Name == "Program" && len(n.Args) > 0 {
					if path, ok := n.Args[0].(*ast.BasicLit); ok {
						more(filepath.Join("..", strings.Trim(path.Value, `"`)))
					}
				}
			}
			return true
		})
	}
	shownBy(t, e, packages, rows)
	for file, templates := range programs {
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		a, err := BuildWith(file, src, Options{AVM: max(e.AVM, 13), Plain: true, Module: ModuleOf(file), Templates: templates})
		if err != nil {
			t.Error(err)
			continue
		}
		for name, code := range a.Files {
			if filepath.Ext(name) != ".teal" {
				continue
			}
			for line := range strings.Lines(string(code)) {
				line, _, _ = strings.Cut(line, "//")
				words := strings.Fields(line)
				if len(words) == 0 {
					continue
				}
				op := words[0]
				if fieldOps[op] != "" {
					op = fieldOps[op]
				}
				if words[0] == "falcon_verify" && len(words) == 1 {
					words = append(words, "FalconDet1024")
				}
				for _, word := range words[1:] {
					rows["field\t"+op+" "+word] = true
				}
			}
		}
	}
	return rows
}

var loggedErrors = regexp.MustCompile(`(\w+)\s*=\s*errors\.Logged\("([^"]*)"`)

// shownBy adds the errors and events of packages that a call of the entry shows.
// The contract does not name them.
func shownBy(t *testing.T, e entry, packages, rows map[string]bool) {
	type events []struct {
		Name string
		Args []struct{ Type string }
	}
	var about struct {
		Events  events
		Methods []struct{ Events events }
	}
	if len(e.Interface) > 0 {
		if err := json.Unmarshal(e.Interface, &about); err != nil {
			t.Fatal(err)
		}
	}
	all := about.Events
	for _, m := range about.Methods {
		all = append(all, m.Events...)
	}
	shown := map[string]bool{}
	for _, c := range e.Calls {
		if c.Said != "" {
			shown[c.Said] = true
		}
		for _, log := range c.Logs {
			shown[log[:min(len(log), 10)]] = true
		}
	}
	for name := range packages {
		src, err := os.ReadFile("../stdlib/_src/" + name + ".go")
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range loggedErrors.FindAllStringSubmatch(string(src), -1) {
			if shown["ERR:"+m[2]] {
				rows["library\t"+name+" "+m[1]] = true
			}
		}
		for _, ev := range all {
			kinds := []string{}
			for _, a := range ev.Args {
				kinds = append(kinds, a.Type)
			}
			sum := sha512.Sum512_256([]byte(ev.Name + "(" + strings.Join(kinds, ",") + ")"))
			if shown["0x"+hex.EncodeToString(sum[:4])] && strings.Contains(string(src), "type "+ev.Name+" struct") {
				rows["library\t"+name+" "+ev.Name] = true
			}
		}
	}
}
