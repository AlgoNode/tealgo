package compiler

import (
	"bytes"
	"strings"
	"testing"
)

// A contract and its packages may use the names of the functions that the
// compiler writes. Every record here needs a strict decoder, which runs before
// the helper that has the same name.
func TestNamesOfSharedRoutines(t *testing.T) {
	const text = `
//tealgo:method
func Decode(a shift, b flags, c offsets, d ValidUTF8, e Contains, f HasPrefix, g HasSuffix2) uint64 {
	return Len(a.Name) + Len(b.Name) + Len(c.Name) + Len(d.Name) + Len(e.Name) + Len(f.Name) + Len(g.Name)
}

//tealgo:method
func More(h Join, i EnsureBudget, j HasPrefix3) uint64 {
	return Len(h.Name) + Len(i.Name) + Len(j.Name)
}

//tealgo:method
func Use(names []string, on []bool, text bytes, part bytes) []string {
	names[0] = AsString("longer")
	names = append(names, names...)
	on = append(on, on...)
	Assert(Len(on) > 1 && avm.ValidUTF8(text) && avm.Contains(text, part) && avm.HasPrefix(text, part) && avm.HasPrefix(text, "abc") && avm.HasSuffix(text, "ab"))
	avm.EnsureBudget(2000, GroupCredit)
	Log(avm.Join([]bytes{text, part}, ","))
	return names
}
`
	names := []string{"shift", "flags", "offsets", "ValidUTF8", "Contains", "HasPrefix", "HasSuffix2", "Join", "EnsureBudget", "HasPrefix3"}
	records := ""
	for _, name := range names {
		records += "\ntype " + name + " struct {\n\tName string\n\tOn bool\n}\n"
	}
	clash := "//tealgo:app extra=1\npackage c\n" + records + text + tail
	// The same contract with names that nobody else has.
	apart := clash
	for i, name := range names {
		other := "Plain" + string(rune('A'+i))
		apart = strings.Replace(apart, "type "+name+" ", "type "+other+" ", 1)
		for _, end := range []string{",", ")"} {
			apart = strings.Replace(apart, " "+name+end, " "+other+end, 1)
		}
	}
	if strings.Contains(apart, "type s") || clash == apart {
		t.Fatal(apart)
	}
	for _, options := range []Options{{}, {Plain: true}, {AVM: 13}, {AVM: 13, Plain: true}} {
		want, err := BuildWith("c.go", []byte(apart), options)
		if err != nil {
			t.Fatal(err)
		}
		got, err := BuildWith("c.go", []byte(clash), options)
		if err != nil {
			t.Errorf("%+v: %v", options, err)
		} else if !bytes.Equal(got.Files["approval.bin"], want.Files["approval.bin"]) {
			t.Errorf("%+v: a name changes the program", options)
		}
	}
}

// The compiler calls some of its functions avm.EnsureBudget and so on. A
// package can have that name too if the contract imports it under another one.
func TestPackageNamedAvm(t *testing.T) {
	src := func(name string) string {
		return strings.Replace(app, "package c\n", "package c\nimport lib \"example.com/m/"+name+"\"\n", 1) +
			"//tealgo:method\nfunc Run(a bytes, b bytes, n uint64) bool {\n\tEnsureBudget(2000, GroupCredit)\n" +
			"\treturn Contains(a, b) && lib.Contains(a, b) && lib.EnsureBudget(n) > 3 && lib.EnsureBudget(n+1) > 5\n}\n" + tail
	}
	pack := func(name string) string {
		return lib + name + "\nfunc Contains(a bytes, b bytes) bool { return a == b }\nfunc EnsureBudget(n uint64) uint64 {\n\tfor n > 7 { n = n / 2 }\n\treturn n\n}\n"
	}
	for _, plain := range []bool{false, true} {
		var programs [2][]byte
		for i, name := range []string{"avm", "avmx"} {
			a, err := BuildWith("c.go", []byte(src(name)), Options{Plain: plain, Module: module(name+"/a.go", pack(name))})
			if err != nil {
				t.Fatalf("package %s: %v", name, err)
			}
			programs[i] = a.Files["approval.bin"]
		}
		if !bytes.Equal(programs[0], programs[1]) {
			t.Error("the name of the package changes the program")
		}
	}
}
