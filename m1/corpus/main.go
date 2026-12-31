// Command corpus prints programs that cover every instruction, field and
// branch width, each as a listing and as the bytes of the compiler's encoder.
// The argument costs prints what the compiler charges for each instruction.
package main

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/avm"
)

type program struct {
	Name, Teal string
	Bin        []byte
	code       []avm.Ins
	at         []int
}

// target is the program version, 13 if the arguments say so.
var target = avm.V14

func main() {
	var list any
	var err error
	if slices.Contains(os.Args[1:], "13") {
		target = avm.V13()
	}
	if slices.Contains(os.Args[1:], "costs") {
		list, err = costs()
	} else {
		list, err = corpus()
	}
	if err == nil {
		err = json.NewEncoder(os.Stdout).Encode(list)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func op(name string, imm ...string) avm.Ins { return avm.Ins{Op: name, Imm: imm} }
func label(name string) avm.Ins             { return avm.Ins{Label: name} }
func fill(n int) []avm.Ins                  { return slices.Repeat([]avm.Ins{op("pop")}, n) }

func corpus() ([]program, error) {
	var list []program
	var failed error
	add := func(name string, parts ...[]avm.Ins) {
		code := slices.Concat(parts...)
		bin, at, err := target.Encode(code)
		if err != nil && failed == nil {
			failed = fmt.Errorf("%s: %w", name, err)
		}
		list = append(list, program{name, target.Text(code), bin, code, at})
	}
	one := func(in ...avm.Ins) []avm.Ins { return in }

	add("empty")
	var names []string
	for name := range target.Ops {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		add("op "+name, instruction(target.Ops[name]))
	}

	// Both sides of each offset width, forward from the end of the branch and
	// backward from its start.
	branches := []string{"b", "bz", "bnz", "callsub"}
	for i, n := range []int{0, 1, 62, 63, 64, 65, 66, 127, 128, 8190, 8191, 8192, 8193, 8194} {
		name := branches[i%len(branches)]
		add(fmt.Sprint(name, " forward ", n), one(op(name, "a")), fill(n), one(label("a"), op("err")))
		if n > 0 {
			add(fmt.Sprint(name, " backward ", n), one(label("a")), fill(n), one(op(name, "a")))
		}
		add(fmt.Sprint(name, " to the end ", n), one(op(name, "a")), fill(n), one(label("a")))
	}
	// Each branch fits a shorter offset only after the one inside it shrank.
	for _, edge := range []int{64, 8192} {
		for gap := edge - 5; gap <= edge; gap++ {
			for _, depth := range []int{2, 5} {
				var ahead, back []avm.Ins
				for i := range depth {
					ahead = append(ahead, op("bnz", fmt.Sprint("t", i)))
					ahead = append(ahead, fill(gap)...)
					if i > 0 {
						ahead = append(ahead, label(fmt.Sprint("t", i-1)))
					}
					back = append(back, label(fmt.Sprint("t", i)))
					back = append(back, fill(gap)...)
					if i > 0 {
						back = append(back, op("bnz", fmt.Sprint("t", i-1)))
					}
				}
				ahead = append(ahead, label(fmt.Sprint("t", depth-1)), op("err"))
				back = append(back, op("bnz", fmt.Sprint("t", depth-1)))
				add(fmt.Sprintf("forward chain %d of %d", depth, gap), ahead)
				add(fmt.Sprintf("backward chain %d of %d", depth, gap), back)
			}
		}
	}
	// The two offsets keep each other long. Starting short would save two bytes.
	add("mutual", one(label("a")), fill(62), one(op("b", "c"), op("b", "a")), fill(61), one(label("c"), op("err")))

	for i, n := range []int{0, 1, 2, 127, 128, 255} {
		name := []string{"match", "switch"}[i%2]
		mixed := make([]string, n)
		for j := range mixed {
			mixed[j] = []string{"back", "next", "far"}[j%3]
		}
		add(fmt.Sprint(name, " labels ", n), one(label("back")), fill(3), one(op(name, mixed...), label("next")), fill(200), one(op("b", "back"), label("far"), op("err")))
	}
	add("switch forward limit", one(op("switch", "a")), fill(32767), one(label("a"), op("err")))
	add("switch backward limit", one(label("a")), fill(32768-4), one(op("match", "a")))

	r := rand.New(rand.NewSource(61))
	for i := range 400 {
		var code []avm.Ins
		count := 2 + r.Intn(40)
		target := func() string { return fmt.Sprint("t", r.Intn(count)) }
		for j := range count {
			code = append(code, label(fmt.Sprint("t", j)))
			// A leading filler keeps a branch from targeting itself.
			gap := 1 + r.Intn(40)
			switch r.Intn(120) {
			case 0, 1, 2, 3, 4, 5, 6, 7, 8, 9:
				gap = 50 + r.Intn(20)
			case 10:
				gap = 8180 - r.Intn(300)
			}
			code = append(code, fill(gap)...)
			for range r.Intn(4) {
				code = append(code, op(branches[r.Intn(len(branches))], target()))
			}
			if r.Intn(8) == 0 && len(code) < 3000 {
				code = append(code, op("pushbytes", hexOf(r.Intn(200))))
			}
		}
		add(fmt.Sprint("random ", i), code, one(op("err")))
	}
	return list, failed
}

func hexOf(n int) string { return "0x" + strings.Repeat("a5", n) }

// instruction covers all fields and the edges of each number or constant.
func instruction(o *avm.Op) []avm.Ins {
	var code []avm.Ins
	add := func(imm ...string) { code = append(code, op(o.Name, imm...)) }
	words := []string{"0", "1", "127", "128", "16383", "16384", "9223372036854775808", "18446744073709551615"}
	blobs := []string{"0x", "0x00", hexOf(127), hexOf(128), hexOf(4096)}
	if len(o.Imm) == 0 {
		add()
		return code
	}
	switch o.Imm[0] {
	case "varint_(zigzag)", "varuint_count_[int16_(big-endian)_...]":
		add("a")
		return append(code, label("a"), op("err"))
	case "varuint":
		for _, w := range words {
			add(w)
		}
		return code
	case "varuint_length_bytes":
		for _, b := range blobs {
			add(b)
		}
		return code
	case "varuint_count_[varuint_...]":
		add()
		add(words...)
		add(slices.Repeat(words[:4], 40)...)
		return code
	case "varuint_count_[varuint_length_bytes_...]":
		add()
		add(blobs...)
		add(slices.Repeat(blobs[:2], 70)...)
		return code
	}
	// Indexed constants must exist, and 0 to 3 have instructions of their own.
	numbers := []string{"0", "1", "127", "128", "255"}
	switch o.Name {
	case "intc":
		code, numbers = append(code, op("intcblock", slices.Repeat(words[:1], 256)...)), []string{"4", "255"}
	case "bytec":
		code, numbers = append(code, op("bytecblock", slices.Repeat(blobs[:1], 256)...)), []string{"4", "255"}
	case "arg":
		numbers = []string{"4", "255"}
	}
	choices := make([][]string, len(o.Imm))
	most := 0
	for i, shape := range o.Imm {
		switch shape {
		case "field":
			for f := range o.Codes {
				choices[i] = append(choices[i], f)
			}
			slices.SortFunc(choices[i], func(a, b string) int { return int(o.Codes[a]) - int(o.Codes[b]) })
		case "int8":
			choices[i] = []string{"-128", "-1", "0", "1", "127"}
		default:
			choices[i] = numbers
		}
		most = max(most, len(choices[i]))
	}
	for n := range most + 1 {
		imm := make([]string, len(choices))
		for i, c := range choices {
			// Positions advance at different points, so swapped operands show.
			imm[i] = c[(n+i*(n/len(c)+1))%len(c)]
		}
		if o.Name == "substring" { // the assembler wants an ordered pair
			a, _ := strconv.Atoi(imm[0])
			b, _ := strconv.Atoi(imm[1])
			imm = []string{strconv.Itoa(min(a, b)), strconv.Itoa(max(a, b))}
		}
		add(imm...)
	}
	return code
}
