package lower

import (
	"crypto/sha256"
	"crypto/sha3"
	"crypto/sha512"
	"encoding/binary"
	"math"
	"math/big"
	"math/bits"
	"strconv"
	"strings"

	"github.com/AlgoNode/tealgo/algopy/check"
	"github.com/AlgoNode/tealgo/algopy/syntax"
	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
	legacy "golang.org/x/crypto/sha3"
)

// computed runs the function of a default argument and gives its result as
// ARC-4 bytes. PuyaPy takes what its optimizer makes constant. Here a function
// that always gives the same value is run, whatever it is made of.
func (u *unit) computed(d check.Default) string {
	f := u.function(d.Of)
	b := &body{unit: u, Builder: ir.NewBuilder(&ir.Func{Name: "default", Results: []ir.Type{ir.Bytes}})}
	b.At = u.File.Span(d.At)
	list := b.Add(&ir.Instr{Op: ir.OpCall, Callee: f}, f.Results...)
	b.Leave(ir.Return, []*ir.Value{b.encode(b.shape(d.Of.Result, &list))})
	m := &machine{unit: u, steps: 100_000}
	if out, ok := m.run(b.Fn, nil); ok {
		return out[0].Data
	}
	u.Fail(d.At, syntax.Unsupported, "this default is not known while compiling")
	return ""
}

// machine runs TGIR without a ledger. It gives up at every operation that
// needs one, that fails or that no default had so far.
type machine struct {
	*unit
	steps int
}

func (m *machine) run(f *ir.Func, args []ir.Const) ([]ir.Const, bool) {
	slots, values := map[int]ir.Const{}, map[*ir.Value]ir.Const{}
	for i, p := range f.Params {
		slots[p.Slot] = args[i]
	}
	all := func(list []*ir.Value) (out []ir.Const) {
		for _, v := range list {
			out = append(out, values[v])
		}
		return out
	}
	for block := f.Blocks[0]; ; {
		for _, in := range block.Code {
			if m.steps--; m.steps < 0 || m.templates[in] != nil {
				return nil, false
			}
			switch in.Op {
			case ir.OpGet:
				v, set := slots[in.Local.Slot]
				if !set {
					return nil, false
				}
				values[in.Res[0]] = v
			case ir.OpSet:
				slots[in.Local.Slot] = values[in.Args[0]]
			case ir.OpCall:
				out, ok := m.run(in.Callee, all(in.Args))
				if !ok {
					return nil, false
				}
				for i, v := range in.Res {
					values[v] = out[i]
				}
			case ir.OpConst:
				values[in.Res[0]] = in.Const
			default:
				v, ok := apply(in, all(in.Args))
				if !ok {
					return nil, false
				}
				if len(in.Res) > 0 {
					v.Type = in.Res[0].Type
					values[in.Res[0]] = v
				}
			}
		}
		to, out := 0, all(block.Args)
		switch block.Exit {
		case ir.Return:
			return out, true
		case ir.Branch:
			if out[0].Word == 0 {
				to = 1
			}
		case ir.Jump:
			for i, p := range block.To[0].Params {
				values[p] = out[i]
			}
		default:
			return nil, false
		}
		block = block.To[to]
	}
}

// apply computes an operation of values. What it does not know has no result.
func apply(in *ir.Instr, args []ir.Const) (ir.Const, bool) {
	var words []uint64
	var texts []string
	var nums []*big.Int // the texts as numbers
	for _, a := range args {
		if a.Type.Kind() == avm.Word {
			words = append(words, a.Word)
		} else {
			texts, nums = append(texts, a.Data), append(nums, new(big.Int).SetBytes([]byte(a.Data)))
		}
	}
	imm := func(i int) uint64 {
		n, _ := strconv.ParseUint(in.Imm[i], 0, 8)
		return n
	}
	word := func(w uint64, ok bool) (ir.Const, bool) { return ir.Const{Word: w}, ok }
	is := func(on bool) (ir.Const, bool) { return ir.Const{Word: map[bool]uint64{true: 1}[on]}, true }
	text := func(s string) (ir.Const, bool) { return ir.Const{Data: s}, len(s) <= avm.MaxValue }
	number := func(n *big.Int) (ir.Const, bool) { return ir.Const{Data: string(n.Bytes())}, n.Sign() >= 0 }
	cut := func(from, to uint64) (ir.Const, bool) {
		if from > to || to > uint64(len(texts[0])) {
			return ir.Const{}, false
		}
		return text(texts[0][from:to])
	}
	paste := func(at uint64, part string) (ir.Const, bool) {
		if n := uint64(len(texts[0])); at > n || uint64(len(part)) > n-at {
			return ir.Const{}, false
		}
		return text(texts[0][:at] + part + texts[0][at+uint64(len(part)):])
	}
	kinds := [2]int{len(texts), len(words)}
	switch in.Op {
	case ir.OpView, ir.OpCheck:
		return args[0], true
	case "assert":
		return ir.Const{}, args[0].Word != 0
	case "concat":
		return text(texts[0] + texts[1])
	case "len":
		return word(uint64(len(texts[0])), true)
	case "itob":
		return text(string(binary.BigEndian.AppendUint64(nil, words[0])))
	case "btoi":
		return word(nums[0].Uint64(), len(texts[0]) <= 8)
	case "bzero":
		if words[0] <= avm.MaxValue {
			return text(strings.Repeat("\x00", int(words[0])))
		}
	case "extract":
		if imm(1) == 0 {
			return cut(imm(0), uint64(len(texts[0])))
		}
		return cut(imm(0), imm(0)+imm(1))
	case "extract3":
		return cut(words[0], words[0]+min(words[1], math.MaxUint64-words[0]))
	case "substring":
		return cut(imm(0), imm(1))
	case "substring3":
		return cut(words[0], words[1])
	case "replace2":
		return paste(imm(0), texts[1])
	case "replace3":
		return paste(words[0], texts[1])
	case "extract_uint16", "extract_uint32", "extract_uint64":
		size, _ := strconv.ParseUint(strings.TrimPrefix(in.Op, "extract_uint"), 10, 8)
		if v, ok := cut(words[0], words[0]+min(size/8, math.MaxUint64-words[0])); ok && uint64(len(v.Data)) == size/8 {
			return word(new(big.Int).SetBytes([]byte(v.Data)).Uint64(), true)
		}
	case "getbyte":
		if words[0] < uint64(len(texts[0])) {
			return word(uint64(texts[0][words[0]]), true)
		}
	case "setbyte":
		if words[1] < 256 {
			return paste(words[0], string([]byte{byte(words[1])}))
		}
	case "getbit":
		if kinds == [2]int{0, 2} {
			return word(words[0]>>words[1]&1, words[1] < 64)
		}
		if words[0] < 8*uint64(len(texts[0])) {
			return word(uint64(texts[0][words[0]/8]>>(7-words[0]%8)&1), true)
		}
	case "setbit":
		if kinds == [2]int{0, 3} {
			return word(words[0]&^(1<<words[1])|words[2]<<words[1], words[1] < 64 && words[2] < 2)
		}
		if words[0] < 8*uint64(len(texts[0])) && words[1] < 2 {
			b, bit := texts[0][words[0]/8], byte(128>>(words[0]%8))
			if b &^= bit; words[1] == 1 {
				b |= bit
			}
			return paste(words[0]/8, string([]byte{b}))
		}
	case "bitlen":
		if len(texts) > 0 {
			return word(uint64(nums[0].BitLen()), true)
		}
		return word(uint64(bits.Len64(words[0])), true)
	case "shl":
		return word(words[0]<<words[1], words[1] < 64)
	case "shr":
		return word(words[0]>>words[1], words[1] < 64)
	case "sqrt":
		return word(new(big.Int).Sqrt(new(big.Int).SetUint64(words[0])).Uint64(), true)
	case "exp":
		if words[0] < 2 && words[0]+words[1] > 0 {
			return word(max(words[0], 1-min(words[1], 1)), true)
		}
		if words[0] > 1 && words[1] < 64 {
			n := new(big.Int).Exp(new(big.Int).SetUint64(words[0]), new(big.Int).SetUint64(words[1]), nil)
			return word(n.Uint64(), n.IsUint64())
		}
	case "sha256":
		sum := sha256.Sum256([]byte(texts[0]))
		return text(string(sum[:]))
	case "sha512_256":
		sum := sha512.Sum512_256([]byte(texts[0]))
		return text(string(sum[:]))
	case "keccak256":
		sum := legacy.NewLegacyKeccak256()
		sum.Write([]byte(texts[0]))
		return text(string(sum.Sum(nil)))
	case "sha3_256":
		sum := sha3.Sum256([]byte(texts[0]))
		return text(string(sum[:]))
	case "b|", "b&", "b^", "b~":
		out := make([]byte, len(texts[0]))
		if len(texts) == 2 {
			out = make([]byte, max(len(texts[0]), len(texts[1])))
		}
		switch in.Op {
		case "b|":
			nums[0].Or(nums[0], nums[1])
		case "b&":
			nums[0].And(nums[0], nums[1])
		case "b^":
			nums[0].Xor(nums[0], nums[1])
		default:
			for i := range out {
				out[i] = ^texts[0][i]
			}
			return text(string(out))
		}
		return text(string(nums[0].FillBytes(out)))
	case "==", "!=":
		if len(texts) == 2 {
			return is(texts[0] == texts[1] == (in.Op == "=="))
		}
	case "b+", "b-", "b*", "b/", "b%", "bsqrt", "b==", "b!=", "b<", "b>", "b<=", "b>=":
		for _, x := range texts {
			if len(x) > 64 { // the limit of AVM 13
				return ir.Const{}, false
			}
		}
		if in.Op == "bsqrt" {
			return number(nums[0].Sqrt(nums[0]))
		}
		x, y := nums[0], nums[1]
		if (in.Op == "b/" || in.Op == "b%") && y.Sign() == 0 {
			return ir.Const{}, false
		}
		switch in.Op {
		case "b+":
			return number(x.Add(x, y))
		case "b-":
			return number(x.Sub(x, y))
		case "b*":
			return number(x.Mul(x, y))
		case "b/":
			return number(x.Quo(x, y))
		case "b%":
			return number(x.Rem(x, y))
		case "b==":
			return is(x.Cmp(y) == 0)
		case "b!=":
			return is(x.Cmp(y) != 0)
		case "b<":
			return is(x.Cmp(y) < 0)
		case "b>":
			return is(x.Cmp(y) > 0)
		case "b<=":
			return is(x.Cmp(y) <= 0)
		}
		return is(x.Cmp(y) >= 0)
	}
	if len(texts) == 0 {
		return word(ir.Fold(in.Op, words))
	}
	return ir.Const{}, false
}
