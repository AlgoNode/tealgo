package avm

import (
	"encoding/binary"
	"fmt"
	"strconv"
	"strings"
)

// reader consumes program bytes. The first problem sticks and later reads
// return zero.
type reader struct {
	b   []byte
	at  int
	err error
	ops map[string]*Op // by opcode bytes in hex
}

func (r *reader) take(n int) []byte {
	if r.err == nil && n > len(r.b)-r.at {
		r.err = fmt.Errorf("truncated")
	}
	if r.err != nil {
		return make([]byte, min(n, 8))
	}
	r.at += n
	return r.b[r.at-n : r.at]
}

// word reads seven bits at a time, lowest first. Like the node it takes a number
// with zeros behind it, and none of more than 64 bits or ten bytes.
func (r *reader) word() uint64 {
	if r.err != nil {
		return 0
	}
	n, size := binary.Uvarint(r.b[r.at:])
	if size <= 0 {
		if r.err = fmt.Errorf("truncated"); size < 0 {
			r.err = fmt.Errorf("bad varint")
		}
		return 0
	}
	r.at += size
	return n
}

// count reads a length that cannot exceed the remaining bytes.
func (r *reader) count() int {
	n := r.word()
	if r.err == nil && n > uint64(len(r.b)-r.at) {
		r.err = fmt.Errorf("truncated")
	}
	if r.err != nil {
		return 0
	}
	return int(n)
}

func (r *reader) bytes() string { return fmt.Sprintf("0x%x", r.take(r.count())) }

// Decode reads a program back into instructions, with a label Ln before each
// branch target n. It returns the program counter of every entry and the
// program length. It rejects truncated input, unknown codes, numbers of more than
// 64 bits and jumps that do not land on an instruction.
func (t *Target) Decode(program []byte) ([]Ins, []int, error) {
	r := &reader{b: program, ops: t.byCode}
	if v := r.word(); r.err == nil && v != uint64(t.Version) {
		return nil, nil, fmt.Errorf("program version %d", v)
	}
	var code []Ins
	var start []int
	targets := map[int]bool{}
	for r.err == nil && r.at < len(program) {
		pc := r.at
		in, to := r.instruction()
		if r.err != nil {
			return nil, nil, fmt.Errorf("pc %d: %w", pc, r.err)
		}
		for _, t := range to {
			targets[t] = true
			in.Imm = append(in.Imm, "L"+strconv.Itoa(t))
		}
		code, start = append(code, in), append(start, pc)
	}
	if r.err != nil {
		return nil, nil, r.err
	}
	start = append(start, len(program))
	var out []Ins
	var at []int
	for i, pc := range start {
		if targets[pc] {
			out, at = append(out, Ins{Label: "L" + strconv.Itoa(pc)}), append(at, pc)
			delete(targets, pc)
		}
		if i < len(code) {
			out, at = append(out, code[i]), append(at, pc)
		}
	}
	if len(targets) > 0 {
		return nil, nil, fmt.Errorf("%d targets are not instructions", len(targets))
	}
	return out, append(at, len(program)), nil
}

// instruction reads one operation and the targets it can jump to.
func (r *reader) instruction() (in Ins, to []int) {
	pc := r.at
	code := fmt.Sprintf("%02x", r.take(1))
	op := r.ops[code]
	if op == nil && r.at < len(r.b) {
		op = r.ops[code+fmt.Sprintf("%02x", r.take(1))]
	}
	if op == nil {
		r.err = fmt.Errorf("unknown opcode %s", code)
		return in, nil
	}
	in.Op = op.Name
	add := func(imm string) { in.Imm = append(in.Imm, imm) }
	if op.implied != "" {
		add(op.implied)
	}
	for _, shape := range op.Imm {
		switch shape {
		case "uint8":
			add(strconv.Itoa(int(r.take(1)[0])))
		case "int8":
			add(strconv.Itoa(int(int8(r.take(1)[0]))))
		case "field":
			n, name := r.take(1)[0], ""
			for f, c := range op.Codes {
				if c == n {
					name = f
				}
			}
			if r.err == nil && name == "" {
				r.err = fmt.Errorf("unknown field %d", n)
			}
			add(name)
		case "varuint":
			add(strconv.FormatUint(r.word(), 10))
		case "varuint_length_bytes":
			add(r.bytes())
		case "varuint_count_[varuint_...]":
			for n := r.count(); n > 0; n-- {
				add(strconv.FormatUint(r.word(), 10))
			}
		case "varuint_count_[varuint_length_bytes_...]":
			for n := r.count(); n > 0; n-- {
				add(r.bytes())
			}
		case "varint_(zigzag)":
			// Even numbers count forward from here, odd ones back from the opcode.
			if n := r.word(); n%2 == 0 {
				to = append(to, r.at+int(n/2))
			} else {
				to = append(to, pc-int(n/2)-1)
			}
		case "varuint_count_[int16_(big-endian)_...]":
			table := r.take(2 * int(r.take(1)[0]))
			for i := 0; r.err == nil && i < len(table); i += 2 {
				to = append(to, r.at+int(int16(binary.BigEndian.Uint16(table[i:]))))
			}
		default:
			r.err = fmt.Errorf("unknown immediate %s", shape)
		}
	}
	return in, to
}

// Verify decodes a program and compares every instruction, constant, program
// counter and branch target with the code it was made from.
func (t *Target) Verify(program []byte, code []Ins, at []int) error {
	got, gotAt, err := t.Decode(program)
	if err != nil {
		return err
	}
	a, b := places(code, at), places(got, gotAt)
	for i := range min(len(a), len(b)) {
		if a[i] != b[i] {
			return fmt.Errorf("encoded %.80q as %.80q", a[i], b[i])
		}
	}
	if len(a) != len(b) {
		return fmt.Errorf("encoded %d instructions as %d", len(a), len(b))
	}
	return nil
}

// places prints each instruction with its program counter and jump targets.
func places(code []Ins, at []int) []string {
	labels := map[string]int{}
	for i, in := range code {
		if in.Label != "" {
			labels[in.Label] = at[i]
		}
	}
	var out []string
	for i, in := range code {
		if in.Label != "" {
			continue
		}
		text := fmt.Sprintf("%d %s", at[i], in.Op)
		shape := strings.Join(Ops[in.Op].Imm, " ")
		for _, imm := range in.Imm {
			if strings.HasPrefix(shape, "varint") || strings.Contains(shape, "int16") {
				imm = fmt.Sprintf("@%d", labels[imm])
			}
			if n := HoleSize(imm); n > 0 {
				imm = zeros(n)
			}
			text += " " + imm
		}
		out = append(out, text)
	}
	return append(out, fmt.Sprint(at[len(code)], " end"))
}
