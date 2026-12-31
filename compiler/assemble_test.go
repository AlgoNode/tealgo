package compiler

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler/asm"
	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/internal/account"
)

const assemblerData = "testdata/assembler/"

// Each case is a line === with the messages, then the file.
func TestAssembleBroken(t *testing.T) {
	data, err := os.ReadFile(assemblerData + "broken.txt")
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range strings.Split("\n"+string(data), "\n=== ")[1:] {
		lines := strings.Split(text, "\n")
		n := slices.IndexFunc(lines[1:], func(s string) bool { return s == "" || !strings.Contains("0123456789", s[:1]) }) + 1
		want, src := strings.Join(lines[:n], "\n"), strings.Join(lines[n:], "\n")
		program, mapping, err := Assemble("x.teal", []byte(src))
		var list asm.Errors
		if !errors.As(err, &list) || err.Error() != want || program != nil || mapping != nil {
			t.Errorf("%s\ngives %v\nwant  %s", src, err, want)
			continue
		}
		if in := list.In("x.teal"); !strings.HasPrefix(in, "x.teal:"+want[:4]) {
			t.Errorf("named: %s", in)
		}
	}
}

// A branch out of reach before a jump to itself, which hides nothing.
func TestAssembleFar(t *testing.T) {
	src := "#pragma version 14\n#pragma typetrack false\nswitch end\n" +
		strings.Repeat("pushbytes 0x"+strings.Repeat("00", 4000)+"\n", 9) + "a: b a\nend:"
	_, _, err := Assemble("far.teal", []byte(src))
	if want := "3:1: switch end is too far away\n13:6: b a jumps to itself"; err == nil || err.Error() != want {
		t.Errorf("%v", err)
	}
}

// The wanted bytes are those of the assembler of the pinned node.
func TestAssembleLanguage(t *testing.T) {
	src, err := os.ReadFile(assemblerData + "language.teal")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(assemblerData + "language.hex")
	if err != nil {
		t.Fatal(err)
	}
	program, _, err := Assemble("language.teal", src)
	if got := hex.EncodeToString(program); err != nil || got != strings.TrimSpace(string(want)) {
		t.Fatalf("%v\n%s", err, got)
	}
	for _, end := range []string{"\r\n", "\n\n"} {
		again, _, err := Assemble("language.teal", []byte(strings.ReplaceAll(string(src), "\n", end)))
		if err != nil || !slices.Equal(again, program) {
			t.Errorf("line end %q: %v", end, err)
		}
	}
}

func TestAssembleTypes(t *testing.T) {
	src, err := os.ReadFile(assemblerData + "types.teal")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := Assemble("types.teal", src); err != nil {
		t.Error(err)
	}
}

func TestAssembleMap(t *testing.T) {
	src := "#pragma version 13\n#define two int 2; int 2\nint 1; two; int 1\n\n  a: b a2//x\na2:\n"
	program, mapping, err := Assemble("m.teal", []byte(src))
	if err != nil {
		t.Fatalf("%x %v", program, err)
	}
	var m struct {
		Format       int
		Source       string
		Instructions []struct {
			PC               [2]int
			Line, Start, End int
			Synthetic        string
		}
	}
	if err := json.Unmarshal(mapping, &m); err != nil || m.Format != 1 || m.Source != "m.teal" {
		t.Fatal(err, m)
	}
	var got []string
	for _, row := range m.Instructions {
		got = append(got, row.Synthetic+hex.EncodeToString(program[row.PC[0]:row.PC[1]])+"="+src[row.Start:row.End])
	}
	want := []string{"constants20020102=", "22=int 1", "23=two", "23=two", "22=int 1", "4200=b a2"}
	if !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	if last := m.Instructions[5]; last.Line != 5 {
		t.Errorf("line %d", last.Line)
	}
}

// Programs that can sign get a salt if their address could be a public key.
func TestAssembleSalt(t *testing.T) {
	assembled := func(src string) []byte {
		program, _, err := Assemble("s.teal", []byte(src))
		if err != nil {
			t.Fatal(err)
		}
		return program
	}
	salted := 0
	for _, n := range []string{"1", "2", "3", "4", "5", "6", "7", "8"} {
		body := "\npushint " + n
		plain := assembled("#pragma version 14\n#pragma autosalt false" + body)
		signs := assembled("#pragma version 14" + body)
		if !account.Keyless(account.Of(signs)) || account.Keyless(account.Of(plain)) != slices.Equal(plain, signs) {
			t.Errorf("%s: %x %x", n, plain, signs)
		}
		if !slices.Equal(plain, signs) {
			salted++
		}
		body += "\npop\nint 1\nint 2\nint 2\nbalance\npop"
		plain = assembled("#pragma version 14\n#pragma autosalt false\n#pragma typetrack false" + body)
		if !slices.Equal(plain, assembled("#pragma version 14\n#pragma typetrack false"+body)) {
			t.Errorf("%s: an application has a salt", n)
		}
		if !account.Keyless(account.Of(assembled("#pragma version 14\n#pragma autosalt true\n#pragma typetrack false" + body))) {
			t.Errorf("%s: no salt where the file asks for it", n)
		}
	}
	if salted == 0 || salted == 8 {
		t.Errorf("%d of 8 programs have a salt", salted)
	}
}

// The assembler takes the listings of the compiler and makes the same programs.
func TestAssembleListings(t *testing.T) {
	count := 0
	for _, name := range contracts(t) {
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, version := range avm.Versions {
			a, err := BuildWith(name, src, Options{AVM: version, Module: shared})
			if err != nil && version == 13 {
				continue // see TestTargetInOutputs
			}
			if err != nil {
				t.Fatal(err)
			}
			for listing, text := range a.Files {
				base, ok := strings.CutSuffix(listing, ".teal")
				if !ok {
					continue
				}
				program, _, err := Assemble(listing, text)
				if err != nil || !slices.Equal(program, a.Files[base+".bin"]) {
					t.Errorf("%s %s for AVM %d: %v", name, listing, version, err)
				}
				count++
			}
		}
	}
	if count < 100 {
		t.Errorf("only %d listings", count)
	}
}

func FuzzAssemble(f *testing.F) {
	for _, name := range []string{"language.teal", "types.teal", "broken.txt"} {
		data, err := os.ReadFile(assemblerData + name)
		if err != nil {
			f.Fatal(err)
		}
		for _, text := range strings.Split(string(data), "\n=== ") {
			f.Add(text)
		}
	}
	f.Fuzz(func(t *testing.T, src string) {
		for _, src := range []string{src, "#pragma version 14\n" + src} {
			program, mapping, err := Assemble("f.teal", []byte(src))
			if err == nil {
				if len(program) == 0 || !json.Valid(mapping) {
					t.Fatalf("program %x, map %s", program, mapping)
				}
				continue
			}
			var list asm.Errors
			if !errors.As(err, &list) || len(list) == 0 {
				t.Fatalf("not an error of the file: %v", err)
			}
			for _, e := range list {
				if e.Line < 1 || e.Line > strings.Count(src, "\n")+1 || e.Column < 1 {
					t.Fatalf("%v is outside the file", e)
				}
			}
		}
	})
}
