// Package avm describes the pinned AVM targets and checks emitted programs.
package avm

import (
	"bytes"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Hole reads a value that is filled in after the build. It is no operation of
// the AVM: the backend writes it as pushbytes, or its operand into a block of
// constants. The operand is TMPL_NAME/n, for n bytes that are zero until then.
// No pass can take it for a constant or for another value, because this operand
// is all that they see.
const Hole = "hole"

// HoleOf returns the operand for n bytes with a name.
func HoleOf(name string, n int) string { return "TMPL_" + name + "/" + strconv.Itoa(n) }

// HoleSize returns the number of bytes of such an operand, or zero for others.
func HoleSize(imm string) int {
	_, size, ok := strings.Cut(imm, "/")
	n, err := strconv.Atoi(size)
	if !ok || err != nil || !strings.HasPrefix(imm, "TMPL_") {
		return 0
	}
	return n
}

func zeros(n int) string { return "0x" + strings.Repeat("00", n) }

// Holes returns where the bytes of each hole stand in the program of this code.
// It writes other bytes into one at a time and looks where the program changes.
func (t *Target) Holes(code []Ins) (map[string][]int, error) {
	empty, _, err := t.Encode(code)
	if err != nil {
		return nil, err
	}
	places := map[string][]int{}
	for _, in := range code {
		for _, name := range in.Imm {
			n := HoleSize(name)
			if n == 0 || places[name] != nil {
				continue
			}
			full := slices.Clone(code)
			for i := range full {
				full[i].Imm = slices.Clone(full[i].Imm)
				for k := range full[i].Imm {
					if full[i].Imm[k] == name {
						full[i].Imm[k] = "0x" + strings.Repeat("ff", n)
					}
				}
			}
			program, _, err := t.Encode(full)
			if err != nil || len(program) != len(empty) {
				return nil, fmt.Errorf("%s changes the length of the program: %w", name, err)
			}
			for i := 0; i < len(program); i++ {
				if program[i] != empty[i] {
					if i+n > len(program) || !bytes.Equal(program[i:i+n], bytes.Repeat([]byte{0xff}, n)) || !bytes.Equal(empty[i:i+n], make([]byte, n)) {
						return nil, fmt.Errorf("%s changes other bytes than its own", name)
					}
					places[name] = append(places[name], i)
					i += n - 1
				}
			}
		}
	}
	return places, nil
}

// Kind is an AVM stack kind.
type Kind byte

const (
	Any   Kind = 'a'
	Word  Kind = 'u'
	Bytes Kind = 'b'
)

// Mode says what a program is evaluated for. The values are the table's bits.
type Mode int

const (
	SignatureMode Mode = 1
	AppMode       Mode = 2
)

// Op describes the operand kinds of one instruction.
type Op struct {
	Name     string
	Code     string // hex, including any prefix byte
	In, Out  []Kind
	Imm      []string
	Fields   map[string]Kind   // results of the fields an application may read, or operand of itxn_field
	Types    map[string]string // documented type of each field, such as address or bool
	Codes    map[string]byte   // numbers of all fields
	Operands []string          // documented types of In
	Results  []string          // documented types of Out
	Limit    int               // most bytes of each operand, or zero for any value
	prices   map[string]price  // by field, or under "" for all of them
	modes    Mode              // that allow the instruction
	limits   map[string]Mode   // modes of the fields, zero for any
	implied  string            // the only field of an instruction that has no byte for it
}

// Allows reports whether a program of this mode can run the instruction with
// its field, if it has one. A signature can read no field that an application
// cannot, so Fields serves both.
func (op *Op) Allows(m Mode, imm []string) bool {
	limit := Mode(0)
	if at := op.field(); at >= 0 && at < len(imm) {
		limit = op.limits[imm[at]]
	}
	return op.modes&m != 0 && (limit == 0 || limit&m != 0)
}

// written returns the immediates that a program of this target contains.
func (op *Op) written(imm []string) []string {
	if op.implied != "" && len(imm) == 1 && imm[0] == op.implied {
		return nil
	}
	return imm
}

// Implied is the only field of an instruction that has no byte for it, or empty.
// An Ins names it, a listing does not.
func (op *Op) Implied() string { return op.implied }

// field is the position of the immediate that names a field, or negative.
func (op *Op) field() int { return slices.Index(op.Imm, "field") }

// Field returns the kind of the field that an instruction names, if any.
func (op *Op) Field(imm []string) (Kind, bool) {
	at := op.field()
	if at < 0 || at >= len(imm) {
		return 0, false
	}
	k, ok := op.Fields[imm[at]]
	return k, ok
}

// Type returns the documented type of the field that an instruction reads or
// sets, and nothing if the field does not decide it.
func (op *Op) Type(imm []string) string {
	if at := op.field(); at >= 0 && at < len(imm) {
		return op.Types[imm[at]]
	}
	return ""
}

// Pure reports whether an instruction can neither fail on operands of the right
// kind nor touch or observe anything that the program can change. Everything
// that is not listed here must run exactly where the source puts it.
func Pure(op string, imm []string) bool {
	list, ok := pure[op]
	return ok && (list == "" || slices.Contains(strings.Fields(list), imm[0]))
}

// pure lists the constant fields of an instruction, or nothing without fields.
var pure = map[string]string{
	"!": "", "~": "", "&": "", "|": "", "^": "", "&&": "", "||": "", "<": "", ">": "", "<=": "", ">=": "",
	"==": "", "!=": "", "len": "", "itob": "", "sqrt": "", "addw": "", "mulw": "", "select": "", Hole: "",
	"txn": "Sender Fee FirstValid LastValid GroupIndex TypeEnum TxID ApplicationID OnCompletion NumAppArgs NumAccounts NumAssets NumApplications RekeyTo",
	"global": "MinTxnFee MinBalance MaxTxnLife ZeroAddress GroupSize Round LatestTimestamp CurrentApplicationID " +
		"CreatorAddress CurrentApplicationAddress GroupID CallerApplicationID CallerApplicationAddress GenesisHash",
}

// bigint is the most bytes of an operand that the tables call a bigint. It is
// maxByteMathSize of the pinned evaluator.
const bigint = 64

func kindOf(s string) Kind {
	switch s {
	case "any":
		return Any
	case "uint64", "bool":
		return Word
	}
	return Bytes
}

func kinds(s string) []Kind {
	if s == "-" {
		return nil
	}
	var out []Kind
	for _, t := range strings.Split(s, ",") {
		out = append(out, kindOf(t))
	}
	return out
}

func load(source string) map[string]*Op {
	ops := map[string]*Op{}
	number := func(s string) int {
		n, err := strconv.Atoi(s)
		if err != nil {
			panic(err)
		}
		return n
	}
	for _, line := range strings.Split(strings.TrimRight(source, "\n"), "\n") {
		f := strings.Split(line, "\t")
		switch f[0] {
		case "op":
			op := &Op{Name: f[1], Code: f[2], In: kinds(f[4]), Out: kinds(f[5]), Fields: map[string]Kind{}, Types: map[string]string{},
				Codes: map[string]byte{}, modes: Mode(number(f[3])), limits: map[string]Mode{}, prices: map[string]price{"": priceOf(f[7])}}
			if f[4] != "-" {
				op.Operands = strings.Split(f[4], ",")
			}
			if f[5] != "-" {
				op.Results = strings.Split(f[5], ",")
			}
			if strings.HasPrefix(f[4], "bigint") {
				op.Limit = bigint
			}
			if f[6] != "-" {
				op.Imm = strings.Split(f[6], ",")
			}
			ops[op.Name] = op
		case "field":
			ops[f[1]].Codes[f[2]] = byte(number(f[3]))
			ops[f[1]].prices[f[2]] = priceOf(f[6])
			// Mode zero means the field has no restriction of its own.
			m := number(f[5])
			ops[f[1]].limits[f[2]] = Mode(m)
			if m == 0 || m&2 != 0 {
				op := ops[f[1]]
				op.Fields[f[2]], op.Types[f[2]] = kindOf(f[4]), f[4]
				if f[4] == "" || f[4] == "any" { // a curve, key size or alphabet, which leaves the result alone
					op.Fields[f[2]], op.Types[f[2]] = op.Out[0], ""
				}
			}
		}
	}
	return ops
}
