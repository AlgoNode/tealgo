package compiler

import (
	"bytes"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
	"github.com/AlgoNode/tealgo/compiler/opt"
)

// mistaken makes the optimizer subtract where the source adds, for the rest of
// the test.
func mistaken(t *testing.T) {
	if os.Getenv(Fallback) != "refuse" {
		t.Fatal("the tests of the compiler would accept a fallback")
	}
	t.Cleanup(func() { optimize = opt.Program })
	optimize = func(entry *ir.Func, l opt.Lookup) ([]avm.Ins, *ir.Func, ir.Fixed, error) {
		code, of, fixed, err := opt.Program(entry, l)
		for i := range code {
			if code[i].Op == "+" {
				code[i].Op = "-"
			}
		}
		return code, of, fixed, err
	}
}

const adds = app + "//tealgo:method\nfunc Run(a, b uint64) uint64 { return a + b }\n" + tail

// A mistake of the optimizer costs bytes and not the build, and it shows.
func TestFallback(t *testing.T) {
	const why = `"fallback":"`
	for _, o := range levels {
		o.Vet = true
		right, err := BuildWith("c.go", []byte(adds), o)
		if err != nil || right.Unproved != "" || len(right.Notes()) != 0 || strings.Contains(string(right.Files["manifest.json"]), why) {
			t.Fatal(right.Notes(), err)
		}
		direct := o
		direct.Plain = true
		plain, err := BuildWith("c.go", []byte(adds), direct)
		if err != nil {
			t.Fatal(err)
		}
		t.Run(fmt.Sprint(o.AVM, o.Plain), func(t *testing.T) {
			mistaken(t)
			_, err := BuildWith("c.go", []byte(adds), o)
			if refused := err != nil && strings.Contains(err.Error(), "E_VERIFY") && strings.Contains(err.Error(), Fallback+"=refuse"); refused == o.Plain {
				t.Fatal("this is how a test of ours fails: ", err)
			}
			t.Setenv(Fallback, "")
			for _, lookup := range Lookups {
				o.Lookup = lookup
				a, err := BuildWith("c.go", []byte(adds), o)
				if err != nil {
					t.Fatal(err)
				}
				for name, data := range plain.Files {
					if name != "manifest.json" && !bytes.Equal(a.Files[name], data) {
						t.Error(name, "is not that of the direct translation")
					}
				}
				manifest, notes := string(a.Files["manifest.json"]), a.Notes()
				if o.Plain {
					if len(notes) != 0 || strings.Contains(manifest, why) {
						t.Error("nothing was optimized here", notes)
					}
				} else if len(notes) != 1 || !strings.HasPrefix(notes[0], "note: c.go is built without the optimizer") || !strings.HasSuffix(notes[0], a.Unproved) ||
					!strings.Contains(manifest, why) || !strings.Contains(manifest, `"optimize":0`) {
					t.Errorf("%q\n%s", notes, manifest)
				}
				logs, ok := assembled(t, a).call(selectorOf("run(uint64,uint64)uint64"), bigEndian(40), bigEndian(2))
				if !ok || !slices.Equal(logs, []string{"\x15\x1f\x7c\x75" + bigEndian(42)}) {
					t.Errorf("%q %v", logs, ok)
				}
			}
		})
	}
}

// What does not fit without the optimizer is refused for that reason, and the
// message has the first one too.
func TestFallbackTooLarge(t *testing.T) {
	var body strings.Builder
	source := func() string {
		return app + "//tealgo:method\nfunc Run(a, b uint64) uint64 {\n" + body.String() + "return a + b\n}\n" + tail
	}
	for i := 0; ; i++ {
		fmt.Fprintf(&body, "v%d := a / %d\nif v%d == b { return v%d }\n", i, i+300, i, i)
		if _, err := BuildWith("c.go", []byte(source()), Options{Plain: true}); err != nil {
			break
		}
	}
	if _, err := Build("c.go", []byte(source())); err != nil {
		t.Fatal(err)
	}
	mistaken(t)
	t.Setenv(Fallback, "")
	_, err := Build("c.go", []byte(source()))
	if err == nil || !strings.Contains(err.Error(), "E_SIZE") || !strings.Contains(err.Error(), "The optimized one failed its proof, please report this: ") {
		t.Fatal(err)
	}
}

// Each program decides for itself, and the build names all that fell back.
func TestFallbackEmbedded(t *testing.T) {
	with := module("child.go", adds, "sign.go", signs("return x + 1 == 5"))
	const parent = app + "var one = Program(\"child.go\")\nvar two = Program(\"sign.go\")\n//tealgo:method\nfunc Run() uint64 { return Len(one.Approval()) / Len(Encode(two.Address())) }\n" + tail
	mistaken(t)
	t.Setenv(Fallback, "")
	a, err := BuildWith("c.go", []byte(parent), Options{Module: with})
	if err != nil {
		t.Fatal(err)
	}
	notes := a.Notes()
	slices.Sort(notes)
	if len(notes) != 2 || !strings.HasPrefix(notes[0], "note: child.go is") || !strings.HasPrefix(notes[1], "note: sign.go is") {
		t.Errorf("%q", notes)
	}
	if manifest := string(a.Files["manifest.json"]); a.Unproved != "" || strings.Contains(manifest, `"optimize"`) || strings.Count(manifest, `"fallback":"`) != 2 {
		t.Error(manifest)
	}
}

// A crash is a mistake that no proof looked at, so nothing hides it.
func TestFallbackNoCrash(t *testing.T) {
	mistaken(t)
	t.Setenv(Fallback, "")
	optimize = func(*ir.Func, opt.Lookup) ([]avm.Ins, *ir.Func, ir.Fixed, error) { panic("planted") }
	defer func() {
		if recover() != "planted" {
			t.Error("the crash of the optimizer is gone")
		}
	}()
	Build("c.go", []byte(adds))
}

// The code keeps x&2 where the source has x&2 != 0. Two ways to one place, each
// with its own x, must not hide from the proof that one is made from the other.
func TestProofKeepsParts(t *testing.T) {
	src := `//tealgo:app global=0,1
package p
var (
	errState = errors.New("state")
	errPart  = errors.New("part")
)
func stored() bytes {
	value, _ := GRaw("b")
	return CellBytes(value)
}
//tealgo:router
func Approve() bool {
	on := Btoi(txn.ApplicationArgs[0])
	if on == 0 {
	}
	_ = ExtractUint64(stored(), 0)
	off := ByteAt(stored(), 52)&2 != 0
	if on == 0 {
		if global.Round > 5 && ByteAt(stored(), 52)&1 == 0 {
		}
		Assert(off, errState)
		from, list := 0, txn.ApplicationArgs[1]
		for at := 0; at < len(list); at++ {
			Assert(ByteAt(list, at) >= from, errPart)
		}
	}
	return true
}
` + tail
	for _, version := range []int{13, 14} {
		if _, err := BuildWith("p.go", []byte(src), Options{AVM: version}); err != nil {
			t.Errorf("AVM %d: %v", version, err)
		}
	}
}
