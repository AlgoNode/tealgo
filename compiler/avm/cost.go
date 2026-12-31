package avm

import (
	"fmt"
	"math/bits"
	"strconv"
	"strings"
)

// Limits of the pinned node and its consensus parameters.
const (
	MaxStack   = 1000
	MaxScratch = 256
	MaxValue   = 4096  // bytes in one value, arguments included: with a surcharge a call may have 16,384 bytes of them
	MaxStored  = 128   // bytes in a value of application state
	MaxBox     = 32768 // bytes in a box
	MaxInners  = 256   // inner transactions of a whole group
	CallBudget = 700   // units that each application call adds
	SignBudget = 20000 // units that each transaction adds for signatures
)

// price is one entry of the cost column, see gen.
type price struct {
	base, chunk, size int
	of                string // operands of which the longest counts, or labels
	field, formula    bool
}

func priceOf(s string) (p price) {
	if s == "" || s == "field" || s == "formula" {
		return price{field: s != "formula", formula: s == "formula"}
	}
	s, p.of, _ = strings.Cut(s, ":")
	base, rest, _ := strings.Cut(s, "+")
	chunk, size, _ := strings.Cut(rest, "/")
	for _, x := range []struct {
		to   *int
		text string
	}{{&p.base, base}, {&p.chunk, chunk}, {&p.size, size}} {
		if x.text != "" {
			n, err := strconv.Atoi(x.text)
			if err != nil {
				panic(err)
			}
			*x.to = n
		}
	}
	return p
}

// Size bounds the bytes of one operand. A word has none.
type Size struct {
	Min, Max int
	Data     string // the bytes themselves
	Known    bool   // if they are known
}

// Cost returns the most units that one execution can take with operands of
// these sizes.
func (op *Op) Cost(imm []string, args []Size) (int, error) {
	p := op.prices[""]
	if at := op.field(); p.field && at >= 0 && at < len(imm) {
		p = op.prices[imm[at]]
	}
	switch {
	case p.field:
		return 0, fmt.Errorf("%s %v has no known cost", op.Name, imm)
	case p.of == "labels":
		return p.base + p.chunk*len(imm), nil
	case len(args) != len(op.In):
		return 0, fmt.Errorf("%s has %d operands, not %d", op.Name, len(op.In), len(args))
	case !p.formula:
		longest := 0
		for _, letter := range p.of {
			longest = max(longest, args[letter-'A'].Max)
		}
		if p.chunk > 0 {
			return p.base + p.chunk*ceil(longest, p.size), nil
		}
		return p.base, nil
	}
	switch op.Name {
	case "b*":
		return mulCost(args[0].Max, args[1].Max), nil
	case "b/", "b%":
		return divCost(args[0], args[1]), nil
	case "bsqrt":
		n := args[0].Max
		return 5 + (n/96)*(n/96)*bits.Len(uint(n)) + n, nil
	case "bmodexp":
		return modExpCost(args[0], args[1], args[2]), nil
	}
	return 0, fmt.Errorf("%s has no known cost", op.Name)
}

func ceil(n, by int) int { return (n + by - 1) / by }

// significant returns the most bytes that can follow the leading zeros.
func (s Size) significant() int {
	if s.Known {
		return len(strings.TrimLeft(s.Data, "\x00"))
	}
	return s.Max
}

// mulCost is the highest cost of b* for operands of at most a and b bytes. The
// price drops slightly where both reach 512 bytes.
func mulCost(a, b int) int {
	exact := func(a, b int) int {
		n := (8 + a/16) * (8 + b/16)
		if min(a, b) >= 512 {
			return 4*max(a, b)/16 + n/12
		}
		return n / 6
	}
	return max(exact(a, b), exact(min(a, 511), b), exact(a, min(b, 511)))
}

// divideCost is the highest price of dividing a by b significant bytes, or by
// fewer if some is set. A divisor of half the size costs the most.
func divideCost(a, b int, some bool, parsed int) int {
	worst := 0
	for n := min(a, b); n >= 0; n-- {
		worst = max(worst, (1+(a-n)/16)*(8+n/16)/2)
		if !some {
			break
		}
	}
	return 10 + worst + ceil(parsed, 32)
}

func divCost(a, b Size) int {
	return divideCost(a.significant(), b.significant(), !b.Known, max(a.Max, b.Max))
}

// modExpCost follows the three cases of the pinned formula and takes the
// highest that the exponent allows.
func modExpCost(base, exp, mod Size) int {
	length, ones := 8*exp.Max, 8*exp.Max
	if exp.Known {
		length, ones = 0, 0
		for i, c := range []byte(exp.Data) {
			if ones += bits.OnesCount8(c); c != 0 && length == 0 {
				length = 8*(len(exp.Data)-i-1) + bits.Len8(c)
			}
		}
	}
	words := ceil(mod.Max, 8)
	step := 2 + 2*words + words*words/10
	extra := 0
	if length > 0 && !(exp.Known && length > 1 && length <= 64) {
		extra = divCost(base, mod)
	}
	if length > 1 && !(exp.Known && length > 64) {
		short, set := min(length, 64), min(ones, 64)
		n := (short + set) * (2 + step)
		if base.Max > mod.Min {
			most := 0
			for m := mod.Min; m <= min(mod.Max, base.Max); m++ {
				most = max(most, set*(1+(base.Max-m)/8)*(1+m/8)/2)
			}
			n += 3*mulCost(base.Max, base.Max) + divideCost(2*base.significant(), mod.significant(), !mod.Known, 2*base.Max) + most
		}
		extra = max(extra, n)
	}
	if length > 64 {
		extra = max(extra, divCost(base, mod)+(64*ceil(length, 64)+16)*step)
	}
	return 10 + ceil(base.Max+exp.Max+mod.Max, 32) + extra
}
