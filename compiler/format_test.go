package compiler

import (
	"encoding/json"
	"go/format"
	"go/scanner"
	"go/token"
	"maps"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestGofmt shows that gofmt is a formatter for TealGo: it keeps the programs
// and metadata of every source here, also after the layout was scrambled.
// TEALGO_PROGRAMS sets the number of generated programs of each kind.
func TestGofmt(t *testing.T) {
	count := "20"
	if n := os.Getenv("TEALGO_PROGRAMS"); n != "" {
		count = n
	}
	dir := t.TempDir()
	for _, args := range [][]string{{"../m1/random", dir, count}, {"../m1/random", dir, count, "open"}, {"../m1/random", dir, count, "forms"}, {"../m1/shapes", dir, count, count}} {
		if out, err := exec.Command("go", append([]string{"run"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
	generated, _ := filepath.Glob(dir + "/*.go")
	fixtures := contracts(t)
	n, _ := strconv.Atoi(count)
	if len(generated) != 5*n+n/3 || len(fixtures) < 25 {
		t.Fatal(len(generated), len(fixtures))
	}
	read := func(name string) string {
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return string(src)
	}
	values := map[string]string{"FEE": "5", "ROUNDS": "3", "OPEN": "true", "KEY": "0x6c6f77", "CAP": "1", "TIER": "0"}
	for i, name := range slices.Concat(fixtures, generated) {
		t.Run(filepath.Base(name), func(t *testing.T) {
			t.Parallel()
			sameAfterGofmt(t, name, read(name), uint64(i), func(src string) string { return built(t, src, nil) })
		})
	}
	tariff := "../m1/testdata/templates/tariff.go"
	sameAfterGofmt(t, tariff, read(tariff), 1, func(src string) string { return built(t, src, values) })
	sameAfterGofmt(t, "awkward", awkward, 2, func(src string) string { return built(t, src, nil) })
}

// awkward has layouts that gofmt changes.
const awkward = "//tealgo:app\r\n//Package doc.\r\n//\r\n//tealgo is not a directive\r\npackage   awkward;\r\n" +
	"const  wide uint256=0XFF_ff\r\nconst raw bytes = `//tealgo:method\r\n\t\\n`; const o uint64=0O17\r\n" +
	"var seen=Global [uint64] ( \"s\", )\n// Rows of numbers.\nvar rows = BoxMap[ uint64,[ 2 ]uint64 ](\"r\")\n" +
	"\ttype Row struct{A uint64;B,C bool}\n" +
	"//tealgo:method\n// Doc below its directive:\n//  - one\n//  - two\n//\n//tealgo:method call OptIn\n//more\n" +
	"func Run(a , b uint64)uint64{if (a<b){Trap()} else {Assert((a>b),\"x\")};" +
	"for i:=0;i<3;i++{_=Narrow [uint8] (((i)))}\nswitch(a){case 0x1:Reject()\ndefault:seen.Set(a);}\nr:=Row{A:a,B:true,C:! false,}\n" +
	"rows.Set(a,[2]uint64{a,\n b})\nreturn r.A+Len(raw)*o /* end */ }\n//tealgo:clear version-only\nfunc Clear(){\n\n}"

func sameAfterGofmt(t *testing.T, name, src string, seed uint64, compile func(string) string) {
	t.Helper()
	want := compile(src)
	for i, layout := range []string{src, scramble(src, rand.New(rand.NewPCG(seed, 1)), false), scramble(src, rand.New(rand.NewPCG(seed, 2)), true)} {
		once, err := format.Source([]byte(layout))
		if err != nil {
			t.Fatalf("%s, layout %d: %v\n%s", name, i, err, layout)
		}
		if i > 0 && compile(layout) != want {
			t.Fatalf("%s: the scrambled source has another meaning\n%s", name, layout)
		}
		if got := compile(string(once)); got != want {
			t.Fatalf("%s, layout %d: got\n%s\nwant\n%s", name, i, got, want)
		}
		if i > 0 || strings.Contains(src, "\r") { // odd line breaks and doc comments can need a second pass
			if once, err = format.Source(once); err != nil || compile(string(once)) != want {
				t.Fatalf("%s: the second pass changes the meaning, %v", name, err)
			}
		}
		if twice, err := format.Source(once); err != nil || string(twice) != string(once) {
			t.Fatalf("%s, layout %d: gofmt changes its own output, %v", name, i, err)
		}
	}
}

var spaces = regexp.MustCompile(`(\\[nt]| )+`)

// built is everything that a build produces except positions in the source and
// blanks in descriptions.
func built(t *testing.T, src string, values map[string]string) string {
	t.Helper()
	a, err := BuildWith("a.go", []byte(src), Options{Templates: values, Module: shared})
	if err != nil {
		t.Fatalf("%v\n%s", err, src)
	}
	out := ""
	for _, name := range slices.Sorted(maps.Keys(a.Files)) {
		data := string(a.Files[name])
		if strings.HasSuffix(name, ".json") {
			var v map[string]any
			if err := json.Unmarshal([]byte(data), &v); err != nil {
				t.Fatal(err)
			}
			if name == "manifest.json" {
				delete(v["input"].(map[string]any), "sha256")
				files := v["files"].(map[string]any)
				maps.DeleteFunc(files, func(name string, _ any) bool { return strings.HasSuffix(name, ".json") })
				hideSpans(v["resources"])
				hideSpans(v["routes"])
			}
			imports, _ := v["imports"].([]any)
			rows, _ := v["instructions"].([]any)
			for _, r := range slices.Concat(imports, rows) {
				delete(r.(map[string]any), "start")
				delete(r.(map[string]any), "end")
				if row := r.(map[string]any); row["argument"] != nil {
					row["argument"] = true // also a place
				}
				if places, ok := r.(map[string]any)["places"].([]any); ok {
					r.(map[string]any)["places"] = len(places)
				}
			}
			b, _ := json.Marshal(v)
			data = string(b)
			if name == "contract.arc56.json" {
				data = spaces.ReplaceAllString(data, " ")
			}
		}
		out += name + "\n" + data + "\n"
	}
	return out
}

// hideSpans blanks the source ranges in the resources of a manifest, which are
// lists under the names at and unknown. Their number still counts.
func hideSpans(v any) {
	switch v := v.(type) {
	case map[string]any:
		for name, x := range v {
			if list, ok := x.([]any); ok && name == "at" {
				v[name] = "range"
			} else if ok && name == "unknown" {
				v[name] = len(list)
			} else {
				hideSpans(x)
			}
		}
	case []any:
		for _, x := range v {
			hideSpans(x)
		}
	}
}

var docGroup = regexp.MustCompile(`(?m)(^[\t ]*//.*\n)+`)

// scramble changes blanks and line breaks between tokens and puts directives
// before the other lines of their comment. It can also indent doc comments
// and their declarations.
func scramble(src string, r *rand.Rand, indent bool) string {
	src = docGroup.ReplaceAllStringFunc(src, func(group string) string {
		var first, rest string
		for _, line := range strings.SplitAfter(group, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "//tealgo:") {
				first += line
			} else {
				rest += line
			}
		}
		return first + rest
	})
	file := token.NewFileSet().AddFile("", -1, len(src))
	var s scanner.Scanner
	s.Init(file, []byte(src), nil, scanner.ScanComments)
	blank := func() string { return []string{"", " ", "  ", "\t"}[r.IntN(4)] }
	out, last, end := "", token.ILLEGAL, 0
	word := func(t token.Token) bool { return t.IsLiteral() || t.IsKeyword() }
	for {
		pos, tok, text := s.Scan()
		if tok == token.EOF {
			return out + "\n"
		}
		if tok == token.SEMICOLON && text != ";" {
			continue
		}
		if text == "" {
			text = tok.String()
		}
		from := file.Offset(pos)
		gap := src[end:from]
		switch lines := strings.Count(gap, "\n"); {
		case lines > 0 && !indent && (tok == token.COMMENT || last == token.COMMENT):
			gap = strings.Repeat("\n", lines)
		case lines == 1:
			gap = "\n" + blank()
		case lines > 1:
			gap = strings.Repeat("\n", 2+r.IntN(3)) + blank()
		case tok == token.COMMENT || last == token.COMMENT:
		case (last == token.LPAREN || last == token.COMMA || last == token.LBRACE || last == token.ADD) && r.IntN(6) == 0:
			gap = blank() + "\n" + blank()
		case word(last) == word(tok) && gap == "":
		case word(last) == word(tok):
			gap += blank()
		default:
			gap = blank()
		}
		out += gap + text
		last, end = tok, from+len(text)
		if tok == token.COMMENT || tok == token.STRING { // carriage returns are not in the text
			for i := 0; i < strings.Count(src[from:min(len(src), end)], "\r"); i++ {
				end++
			}
		}
	}
}
