package compiler

import (
	"slices"
	"strconv"

	"github.com/AlgoNode/tealgo/compiler/asm"
	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/internal/account"
)

// Assemble turns a TEAL file into a program and its source map, which has the
// format of the maps of a build. The rows point to the lines and bytes of the
// file. A constant block or a salt that the file does not write has a row
// without a line. A problem of the file is an asm.Errors.
func Assemble(name string, src []byte) (program, mapping []byte, err error) {
	p, err := asm.Parse(src)
	if err != nil {
		return nil, nil, err
	}
	layout := func(code []avm.Ins) ([]byte, []int, error) {
		program, at, err := p.Target.Encode(code)
		if err != nil {
			err = p.Refuse(err)
		}
		return program, at, err
	}
	program, at, err := layout(p.Code)
	if err != nil {
		return nil, nil, err
	}
	salted := !slices.ContainsFunc(p.Code, func(in avm.Ins) bool {
		return in.Label == "" && !p.Target.Ops[in.Op].Allows(avm.SignatureMode, nil)
	})
	if p.Salt != nil {
		salted = *p.Salt
	}
	// The salt of a build is always a block of its own at the end. Here it goes
	// to the constants if the assembler makes a block for them.
	for code, salt := p.Code, 0; salted && !account.Keyless(account.Of(program)); salt++ {
		value := strconv.Itoa(salt)
		if len(code) > 0 && code[0].Op == "intcblock" && code[0].Note != "" {
			p.Code = slices.Clone(code)
			p.Code[0].Imm = append(slices.Clone(code[0].Imm), value)
		} else {
			p.Code = append(slices.Clone(code), avm.Ins{Op: "intcblock", Imm: []string{value}, Note: "salt", Origin: "salt"})
		}
		if program, at, err = layout(p.Code); err != nil {
			return nil, nil, err
		}
	}
	if err = p.Target.Verify(program, p.Code, at); err != nil {
		return nil, nil, err
	}
	rows, origins := []object{}, map[any]int{}
	for i, in := range p.Code {
		if in.Label != "" {
			continue
		}
		if _, ok := origins[in.Origin]; !ok {
			origins[in.Origin] = len(origins)
		}
		row := object{"pc": at[i : i+2], "origin": origins[in.Origin]}
		if in.Note != "" {
			row["synthetic"] = in.Note
		} else {
			row["line"], _ = p.Place(in.Span.Start)
			row["start"], row["end"] = in.Span.Start, in.Span.End
		}
		rows = append(rows, row)
	}
	mapping, err = encode(object{"format": 1, "source": name, "instructions": rows})
	return program, mapping, err
}
