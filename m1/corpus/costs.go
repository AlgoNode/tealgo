package main

import (
	"fmt"
	"maps"
	"math/rand"
	"slices"

	"github.com/AlgoNode/tealgo/compiler/avm"
)

// priced is one instruction with operands and what the compiler says it costs.
type priced struct {
	Name  string
	Bin   []byte // a program
	PC    int
	Args  [][]byte // empty for a word
	Known int      // units if the compiler knows the operands
	Sized int      // or only their lengths
	Most  int      // or only limits a little above their lengths
	Exact bool     // the first two must be the price itself
}

// priceList is what the node must agree with.
type priceList struct {
	Limits map[string]int
	Prices []priced
}

// costs prices every instruction and field. Where the length of operands
// matters it tries many.
func costs() (all priceList, failed error) {
	limits := map[string]int{"value": avm.MaxValue, "stored": avm.MaxStored, "box": avm.MaxBox, "inner": avm.MaxInners, "call": avm.CallBudget, "sign": avm.SignBudget}
	var list []priced
	r := rand.New(rand.NewSource(64))
	lengths := []int{0, 1, 2, 7, 8, 9, 15, 16, 17, 31, 32, 33, 63, 64, 65, 95, 96, 97, 191, 192, 255, 256, 257, 500, 511, 512, 513, 527, 528, 1024, 2047, 2048, 4095, 4096}
	for _, name := range slices.Sorted(maps.Keys(target.Ops)) {
		o := target.Ops[name]
		code := instruction(o)
		bin, at, err := target.Encode(code)
		if err != nil {
			return all, err
		}
		for i, in := range code {
			if in.Op != name {
				continue
			}
			price := func(args []avm.Size) int {
				n, err := o.Cost(in.Imm, args)
				if err != nil && failed == nil {
					failed = fmt.Errorf("%v: %w", in, err)
				}
				return n
			}
			none := make([]avm.Size, len(o.In))
			long := slices.Repeat([]avm.Size{{Max: avm.MaxValue}}, len(o.In))
			rounds := 1
			if price(none) != price(long) {
				rounds = 150
			}
			if name == "bmodexp" {
				rounds = 1500
			}
			for round := range rounds {
				p := priced{Name: name, Bin: bin, PC: at[i], Args: make([][]byte, len(o.In))}
				known, sized, most := make([]avm.Size, len(o.In)), make([]avm.Size, len(o.In)), make([]avm.Size, len(o.In))
				for k, kind := range o.In {
					if kind == avm.Word || rounds == 1 {
						continue
					}
					n := lengths[r.Intn(len(lengths))]
					if round < len(lengths) {
						n = lengths[round]
					}
					if name == "bmodexp" && r.Intn(2) == 0 { // short exponents have cases of their own
						n = r.Intn(12)
					}
					b := make([]byte, n)
					for zeros, j := r.Intn(4)*r.Intn(n+1)/3, 0; j < n; j++ {
						if j >= zeros {
							b[j] = []byte{byte(r.Intn(256)), 0xff, 0}[min(r.Intn(4), 2)]
						}
					}
					slack := []int{0, 1, 17, 300}[r.Intn(4)]
					p.Args[k] = b
					known[k] = avm.Size{Min: n, Max: n, Data: string(b), Known: true}
					sized[k] = avm.Size{Min: n, Max: n}
					most[k] = avm.Size{Min: max(0, n-slack), Max: min(avm.MaxValue, n+slack)}
				}
				p.Known, p.Sized, p.Most = price(known), price(sized), price(most)
				p.Exact = !slices.Contains([]string{"b*", "b/", "b%", "bmodexp"}, name)
				list = append(list, p)
			}
		}
	}
	return priceList{limits, list}, failed
}
