package avm

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// PageBytes is the size of one program page.
const PageBytes = 2048

// MaxLabels is the most targets one match instruction can carry.
const MaxLabels = 255

const (
	maxBytes  = 4096 // longest AVM byte string
	maxBranch = 3    // bytes of a branch offset in the pinned assembler
)

// ErrFar reports a target that no offset can reach. Such a program is always
// larger than eight pages.
var ErrFar = errors.New("is too far away")

// InsError is a problem of one entry of the code. Its text is that of Err.
type InsError struct {
	Index int
	Err   error
}

func (e *InsError) Error() string { return e.Err.Error() }
func (e *InsError) Unwrap() error { return e.Err }

// Immediate shapes of the tables. The table calls the label count a varuint, but
// it is one byte.
const (
	immField  = "field"
	immInt8   = "int8"
	immBranch = "varint_(zigzag)"
	immLabels = "varuint_count_[int16_(big-endian)_...]"
	immWord   = "varuint"
	immBytes  = "varuint_length_bytes"
	immWords  = "varuint_count_[varuint_...]"
	immBytess = "varuint_count_[varuint_length_bytes_...]"
)

func (op *Op) shape() string {
	if len(op.Imm) == 0 {
		return ""
	}
	return op.Imm[0]
}

// Many reports whether an instruction takes any number of immediates.
func (op *Op) Many() bool {
	return op.shape() == immLabels || op.shape() == immWords || op.shape() == immBytess
}

// Branches reports whether an instruction has one target, and Targets whether
// its immediates are targets.
func (op *Op) Branches() bool { return op.shape() == immBranch }
func (op *Op) Targets() bool  { return op.Branches() || op.shape() == immLabels }

// Encode assembles a program. It returns the bytes and the program counter of
// each entry of code, followed by the program length. Branch offsets shrink
// from three bytes to a fixed point as in the pinned assembler.
func (t *Target) Encode(code []Ins) ([]byte, []int, error) {
	fixed := make([][]byte, len(code)) // opcode and constants
	shape := make([]string, len(code)) // of the first immediate
	offsets := make([]int, len(code))  // bytes of label offsets
	at := make([]int, len(code)+1)
	labels := map[string]int{}
	for i, in := range code {
		if in.Label != "" {
			if _, dup := labels[in.Label]; dup {
				return nil, nil, fmt.Errorf("duplicate label %s", in.Label)
			}
			labels[in.Label] = i
			continue
		}
		var err error
		if fixed[i], err = in.fixed(t.Ops); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", in.Op, err)
		}
		switch shape[i] = t.Ops[in.Op].shape(); shape[i] {
		case immBranch:
			offsets[i] = maxBranch
		case immLabels:
			offsets[i] = 2 * len(in.Imm)
		}
	}
	for i, in := range code {
		for _, name := range in.Imm {
			if _, ok := labels[name]; offsets[i] > 0 && !ok {
				return nil, nil, fmt.Errorf("missing label %s", name)
			}
		}
	}
	// jump measures forward from the end of a branch and backward from its start.
	jump := func(i int) int64 {
		to := at[labels[code[i].Imm[0]]]
		if to < at[i] {
			return int64(to - at[i])
		}
		return int64(to - at[i+1])
	}
	for again := true; again; {
		again = false
		at[0] = 1 // the version byte
		for i := range code {
			at[i+1] = at[i] + len(fixed[i]) + offsets[i]
		}
		for i := range code {
			if shape[i] != immBranch {
				continue
			}
			if n := len(binary.AppendVarint(nil, jump(i))); n < offsets[i] {
				offsets[i], again = n, true
			}
		}
	}
	out := []byte{byte(t.Version)}
	for i, in := range code {
		out = append(out, fixed[i]...)
		switch shape[i] {
		case immBranch:
			if at[labels[in.Imm[0]]] == at[i] {
				return nil, nil, fmt.Errorf("%s %s jumps to itself", in.Op, in.Imm[0])
			}
			if out = binary.AppendVarint(out, jump(i)); len(out) != at[i+1] {
				return nil, nil, &InsError{i, fmt.Errorf("%s %s %w", in.Op, in.Imm[0], ErrFar)}
			}
		case immLabels:
			for _, name := range in.Imm {
				n := at[labels[name]] - at[i+1]
				if n < math.MinInt16 || n > math.MaxInt16 {
					return nil, nil, &InsError{i, fmt.Errorf("%s %s %w", in.Op, name, ErrFar)}
				}
				out = binary.BigEndian.AppendUint16(out, uint16(n))
			}
		}
	}
	return out, at, nil
}

// Size returns the bytes of an instruction without its label offsets. They are
// the same for every target.
func (in Ins) Size() (int, error) {
	b, err := in.fixed(Ops)
	return len(b), err
}

// fixed encodes everything except label offsets.
func (in Ins) fixed(ops map[string]*Op) ([]byte, error) {
	op := ops[in.Op]
	if op == nil {
		return nil, fmt.Errorf("unknown instruction")
	}
	in.Imm = op.written(in.Imm)
	out, err := hex.DecodeString(op.Code)
	if err != nil {
		return nil, err
	}
	want := len(op.Imm)
	if op.Many() {
		want = len(in.Imm)
	}
	if len(in.Imm) != want {
		return nil, fmt.Errorf("%d immediates, want %d", len(in.Imm), want)
	}
	switch op.shape() {
	case immBranch:
		return out, nil
	case immLabels:
		if len(in.Imm) > MaxLabels {
			return nil, fmt.Errorf("%d labels", len(in.Imm))
		}
		return append(out, byte(len(in.Imm))), nil
	case immWords, immBytess:
		out = binary.AppendUvarint(out, uint64(len(in.Imm)))
	}
	// The assembler turns arg 0 into arg_0, and so on.
	if want == 1 && ops[in.Op+"_"+in.Imm[0]] != nil {
		return nil, fmt.Errorf("use %s_%s", in.Op, in.Imm[0])
	}
	for i, imm := range in.Imm {
		switch op.Imm[min(i, len(op.Imm)-1)] {
		case immField:
			n, ok := op.Codes[imm]
			if !ok {
				return nil, fmt.Errorf("unknown field %s", imm)
			}
			out = append(out, n)
		case immInt8:
			n, err := strconv.ParseInt(imm, 10, 8)
			if err != nil {
				return nil, err
			}
			out = append(out, byte(n))
		case immWord, immWords:
			n, err := strconv.ParseUint(imm, 10, 64)
			if err != nil {
				return nil, err
			}
			out = binary.AppendUvarint(out, n)
		case immBytes, immBytess:
			if n := HoleSize(imm); n > 0 {
				imm = zeros(n)
			}
			digits, ok := strings.CutPrefix(imm, "0x")
			b, err := hex.DecodeString(digits)
			if err != nil || !ok || len(b) > maxBytes {
				return nil, fmt.Errorf("bad byte constant %.20s of %d characters", imm, len(imm))
			}
			out = append(binary.AppendUvarint(out, uint64(len(b))), b...)
		default:
			n, err := strconv.ParseUint(imm, 10, 8)
			if err != nil {
				return nil, err
			}
			out = append(out, byte(n))
		}
	}
	return out, nil
}
