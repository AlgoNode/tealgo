package compiler

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/front"
	"github.com/AlgoNode/tealgo/internal/account"
	"github.com/AlgoNode/tealgo/internal/laters"
)

// This file has the end of a build whose program gets values later, see
// front.Later and package fill.

// unfilledFile is the program before its values are filled in.
const unfilledFile = "program.unfilled"

// invalid is the first byte of an unfilled program, where a program has its
// version. A node takes no version above the one of its network, so nobody can
// use an unfilled program, or an account that it seems to have.
const invalid = 127

// places adds what an unfilled program has behind its last instruction: a value
// that no instruction reads, because it still has to change the address, and
// always the block with the salt, see salted. A program that runs into them ends
// as before: they only set constants that nothing reads any more.
func places(values []front.Later, code []avm.Ins) []avm.Ins {
	code = slices.Clip(code)
	for _, l := range values {
		hole := avm.HoleOf(l.Name, l.Bytes)
		if !slices.ContainsFunc(code, func(in avm.Ins) bool { return slices.Contains(in.Imm, hole) }) {
			code = append(code, avm.Ins{Op: "bytecblock", Imm: []string{hole}, Note: "later", Origin: hole})
		}
	}
	return append(code, avm.Ins{Op: "intcblock", Imm: []string{"0"}, Note: "salt", Origin: "salt"})
}

// tested fills the values that a test asked for into a program, see package
// laters.
func tested(values []front.Later, at map[string][]int, program []byte, signs bool) error {
	for _, l := range values {
		for _, i := range at[avm.HoleOf(l.Name, l.Bytes)] {
			if copy(program[i:], l.Data) != l.Bytes || len(l.Data) != l.Bytes {
				return fmt.Errorf("%d bytes for %s", len(l.Data), l.Name)
			}
			laters.Filled++
		}
	}
	if signs {
		return account.Move(program)
	}
	return nil
}

// unfilled adds the values and their places to the manifest. The digest under
// check covers them and the program, so that a damaged manifest cannot send a
// value to a wrong place.
func (a *Artifact) unfilled(m object) {
	program := a.Files[unfilledFile]
	rows, text := []object{}, fmt.Sprintf("avm %d salt %d\n", a.Target.Version, len(program)-1)
	for _, l := range a.App.Later {
		at := a.places[avm.HoleOf(l.Name, l.Bytes)]
		rows = append(rows, object{"name": l.Name, "type": l.Type, "bytes": l.Bytes, "at": at})
		text += fmt.Sprintf("%s %s %d %s\n", l.Name, l.Type, l.Bytes, strings.Trim(fmt.Sprint(at), "[]"))
	}
	m["later"], m["salt"] = rows, len(program)-1
	m["check"] = fmt.Sprintf("%x", sha256.Sum256(append(slices.Clip(program), text...)))
}
