package compiler

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/AlgoNode/tealgo/compiler/front"
)

// Operands of any length: AVM 13 limits them itself, AVM 14 needs a check.
const unlimited = app + `
//tealgo:method
func Run(x, y bytes) bytes { return Magnitude(LegacyBytes(x)*LegacyBytes(y) + LegacyBytes(x)) }

//tealgo:method
func Sum(a, b uint64) uint64 { return a + b }
` + tail

// The builds of one application do not change each other.
func TestBuildAgain(t *testing.T) {
	build := func(lowered *front.App, o Options) *Artifact {
		a, err := BuildApp("c.go", []byte(unlimited), lowered, o)
		if err != nil {
			t.Fatal(o.AVM, o.Plain, err)
		}
		return a
	}
	lower := func() *front.App {
		target, err := targetOf("c.go", Options{})
		if err != nil {
			t.Fatal(err)
		}
		lowered, err := front.Compile("c.go", []byte(unlimited), nil, target, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		return lowered
	}
	shared := lower()
	for range 2 {
		for _, o := range levels {
			got, want := build(shared, o), build(lower(), o)
			for name, data := range want.Files {
				if !bytes.Equal(got.Files[name], data) {
					t.Errorf("AVM %d, plain %v: %s differs after other builds", o.AVM, o.Plain, name)
				}
			}
		}
	}
}

// The direct translation takes the place of a refused program on AVM 13 too.
func TestFallbackLegacy(t *testing.T) {
	for _, o := range levels {
		o.Plain = true
		plain, err := BuildWith("c.go", []byte(unlimited), o)
		if err != nil {
			t.Fatal(err)
		}
		o.Plain = false
		t.Run("", func(t *testing.T) {
			mistaken(t)
			t.Setenv(Fallback, "")
			got, err := BuildWith("c.go", []byte(unlimited), o)
			if err != nil {
				t.Fatal(err)
			}
			if got.Unproved == "" || !bytes.Equal(got.Files["approval.bin"], plain.Files["approval.bin"]) {
				t.Error("this is not the direct translation")
			}
		})
	}
}

// The proof does not run the rest of a method again for each way to a join.
// It took minutes for this source.
func TestManyJoins(t *testing.T) {
	const one = "TEALGO_TEST_JOINS"
	if os.Getenv(one) != "" {
		src := strings.Replace(app, "//tealgo:app", "//tealgo:app extra=3", 1) + "//tealgo:method\nfunc Run(x uint64) uint64 {\n" +
			strings.Repeat("Assert(x != 7)\nif x > 3 {\nx += 2\n}\n", 300) + "return x\n}\n" + tail
		if _, err := BuildWith("c.go", []byte(src), Options{AVM: 13}); err != nil {
			t.Fatal(err)
		}
		return
	}
	ctx, stop := context.WithTimeout(t.Context(), 30*time.Second)
	defer stop()
	run := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestManyJoins$")
	run.Env = append(os.Environ(), one+"=1")
	if out, err := run.CombinedOutput(); err != nil {
		t.Fatalf("%v %v\n%s", ctx.Err(), err, out)
	}
}
