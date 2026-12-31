package prove

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/front"
	"github.com/AlgoNode/tealgo/compiler/ir"
	"github.com/AlgoNode/tealgo/compiler/opt"
)

func approval(t *testing.T, name string) *ir.Func {
	t.Helper()
	name, options, _ := strings.Cut(name, " ") // more options of the app
	file := "../../m1/testdata/" + name + ".go"
	if _, err := os.Stat(file); err != nil { // a port
		if ports, _ := filepath.Glob("../../contracts/*/*/" + name + ".go"); len(ports) == 1 {
			file = ports[0]
		}
	}
	src, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if options != "" {
		before, app, _ := strings.Cut(string(src), "//tealgo:app")
		line, rest, _ := strings.Cut(app, "\n")
		src = []byte(before + "//tealgo:app" + line + " " + options + "\n" + rest)
	}
	unit, err := front.Compile(name+".go", src, nil, avm.V14, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return unit.Approval
}

// broken lists wrong variants of one instruction. Removal is one of them.
func broken(in avm.Ins) []avm.Ins {
	out := []avm.Ins{{}}
	with := func(op string, imm ...string) {
		x := in
		x.Op, x.Imm = op, imm
		out = append(out, x)
	}
	other := map[string]string{"bz": "bnz", "bnz": "bz", "==": "!=", "!=": "==", "<": "<=", ">": "<", "+": "-", "-": "+", "*": "+", "/": "%",
		"!": "~", "&&": "||", "||": "&&", "concat": "pop", "itob": "len", "pop": "dup", "dup": "pop", "swap": "pop", "dup2": "dup", "select": "pop", "bzero": "itob", "return": "err", "err": "return",
		"assert": "pop", "app_global_put": "app_global_del", "b+": "b*", "b<": "b<=", "b>": "b<", "getbyte": "getbit", "extract3": "substring3", "substring3": "extract3"}[in.Op]
	if other != "" {
		with(other, in.Imm...)
	}
	if name, n, ok := strings.Cut(in.Op, "_"); ok && (name == "intc" || name == "bytec") {
		k, _ := strconv.Atoi(n)
		with(name + "_" + strconv.Itoa((k+1)%4))
	}
	switch in.Op {
	case "dig", "uncover", "load", "store", "intc", "bytec", "pushint":
		n, _ := strconv.ParseUint(in.Imm[0], 10, 64)
		if in.Op != "intc" && in.Op != "bytec" || n > 4 {
			with(in.Op, strconv.FormatUint(n-1, 10))
		}
	case "match", "switch", "pushints", "pushbytess", "intcblock", "bytecblock":
		for i := 1; i < len(in.Imm); i++ {
			imm := slices.Clone(in.Imm)
			imm[i-1], imm[i] = imm[i], imm[i-1]
			with(in.Op, imm...)
		}
	case "extract":
		with(in.Op, in.Imm[0], "5")
	case "substring":
		with(in.Op, in.Imm[0], "8")
		with("extract", in.Imm[0], in.Imm[1])
	case "txna":
		with(in.Op, in.Imm[0], "9")
	case "assert", "err":
		x := in
		x.Message += "?"
		out = append(out, x)
		x = in
		x.Span.Start++
		out = append(out, x)
	}
	if in.Fail != nil {
		x := in
		x.Fail = nil
		out = append(out, x)
		for _, f := range []avm.Fail{{Span: in.Fail.Span, Message: in.Fail.Message + "?", Log: in.Fail.Log}, {Message: in.Fail.Message, Log: in.Fail.Log}} {
			x.Fail = &f
			out = append(out, x)
		}
	}
	return out
}

// Changes of one instruction must be noticed. A few leave the program as it
// was, such as another way to test the kind of a value that is then dropped, another
// order of the values that lead to one case, or
// no return in front of a block that only returns the same.
func TestCatchesChanges(t *testing.T) {
	catchesChanges(t, 17000, []changed{{"../../examples/testdata/stations", 9}, {"../../examples/testdata/exchange", 41}, {"math", 0}, {"signatures", 1}, {"counter", 1}, {"shrink", 0}, {"loops", 2}, {"numbers", 2}, {"lifecycle", 4}, {"values", 10},
		{"argkinds", 0}, {"context", 6}, {"slices", 0}, {"pieces", 5}, {"../../compiler/prove/testdata/grow", 0}, {"../../compiler/prove/testdata/panics", 0},
		{"../../compiler/prove/testdata/select", 7}, {"../../compiler/prove/testdata/logged", 0}, {"../../stdlib/testdata/constants", 0}})
}

type changed struct {
	name  string
	equal int // most changes without a consequence
}

func catchesChanges(t *testing.T, least int, list []changed) {
	t.Helper()
	total := 0
	for _, tc := range list {
		entry := approval(t, tc.name)
		code, entry, fixed, err := opt.Program(entry, opt.Lookup{})
		if err == nil {
			err = Check(entry, code, fixed)
		}
		if err != nil {
			t.Fatal(tc.name, err)
		}
		var missed []string
		for i, in := range code {
			if in.Label != "" {
				continue
			}
			for _, bad := range broken(in) {
				changed := slices.Clone(code)
				if changed[i] = bad; bad.Op == "" {
					changed = slices.Delete(changed, i, i+1)
				}
				total++
				if Check(entry, changed, fixed) == nil {
					missed = append(missed, fmt.Sprintf("%d: %s %v instead of %s %v", i, bad.Op, bad.Imm, in.Op, in.Imm))
				}
			}
		}
		if len(missed) > tc.equal {
			t.Errorf("%s: %d changes got through:\n%s", tc.name, len(missed), strings.Join(missed, "\n"))
		}
	}
	t.Log(total, "changes")
	if total < least {
		t.Fatal("too few changes:", total)
	}
}
