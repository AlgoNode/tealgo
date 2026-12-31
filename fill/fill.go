// Package fill puts values into a finished signature program, without the
// compiler. A source marks such a value with Later:
//
//	var customer = Later[uint64]("CUSTOMER")
//
// tealgo build then writes program.unfilled and a manifest that tells where the
// values belong. A service keeps these two files and makes a program and its
// account for each customer:
//
//	p, err := fill.Open(manifest, unfilled)
//	one, err := p.Fill(map[string]string{"CUSTOMER": "4711"})
//	// one.Program, one.Address
//	values, err := p.Values(one.Program) // CUSTOMER is 4711
//
// See https://github.com/AlgoNode/tealgo/blob/main/docs/TealGo.md#values-after-the-build.
package fill

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/internal/account"
)

// invalid is the first byte of an unfilled program, see the build.
const invalid = 127

// Unfilled is a program that waits for its values. It never changes, so several
// goroutines can use it.
type Unfilled struct {
	version byte
	empty   []byte
	values  []value
}

type value struct {
	Name, Type string
	Bytes      int
	At         []int
}

// Filled is a program that can sign, with its contract account.
type Filled struct {
	Program []byte
	Address string // 58 characters. No private key can exist for it
	// Salted is the other account of the same program, which AVM 14 comes with.
	// It is nil for AVM 13.
	Salted *Salted
}

// Salted is an account of the signature scheme ls. The transaction names the
// salt beside the program.
type Salted struct {
	Address string
	Salt    byte
}

// Open reads the files manifest.json and program.unfilled of one build.
func Open(manifest, program []byte) (*Unfilled, error) {
	var m struct {
		AVM   int
		Later []value
		Salt  int
		Check string
	}
	if err := json.Unmarshal(manifest, &m); err != nil {
		return nil, fmt.Errorf("the manifest cannot be read: %w", err)
	}
	if len(m.Later) == 0 || m.Check == "" {
		return nil, errors.New("the manifest has no values to fill in, so the program of its build is finished")
	}
	if len(program) == 0 || program[0] != invalid {
		return nil, errors.New("the program is no program.unfilled: it has its values already, or belongs to another build")
	}
	text := fmt.Sprintf("avm %d salt %d\n", m.AVM, m.Salt)
	for _, v := range m.Later {
		text += fmt.Sprintf("%s %s %d %s\n", v.Name, v.Type, v.Bytes, strings.Trim(fmt.Sprint(v.At), "[]"))
	}
	if sum := sha256.Sum256(append(slices.Clone(program), text...)); hex.EncodeToString(sum[:]) != m.Check {
		return nil, errors.New("the program and the manifest are not of one build, or one of them was changed")
	}
	u := &Unfilled{version: byte(m.AVM), empty: slices.Clone(program), values: m.Later}
	if err := u.sound(m.AVM, m.Salt); err != nil {
		return nil, err
	}
	return u, nil
}

// sound checks what every build keeps, so that no manifest leads out of the
// program.
func (u *Unfilled) sound(version, salt int) error {
	n := len(u.empty)
	if version < 1 || version >= invalid || salt != n-1 || n < 4 || !bytes.Equal(u.empty[n-3:], []byte{0x20, 1, 0}) {
		return errors.New("the manifest is of another format than this version of package fill knows")
	}
	used := make([]bool, n)
	for _, v := range u.values {
		if size, err := sizeOf(v.Type); err != nil || size != v.Bytes || len(v.At) == 0 {
			return fmt.Errorf("%s has a type that this version of package fill does not know", v.Name)
		}
		for _, at := range v.At {
			if at < 1 || at > n-3-v.Bytes {
				return fmt.Errorf("the place of %s is outside of the program", v.Name)
			}
			for i := range v.Bytes {
				if used[at+i] || u.empty[at+i] != 0 {
					return fmt.Errorf("the place of %s is not empty", v.Name)
				}
				used[at+i] = true
			}
		}
	}
	return nil
}

// Fill returns the program with these values. Each has the text that a template
// of its type takes after -D: "4711", "1.25", "true", the 58 characters of an
// address, or 0x and hex digits. An error names the value and never shows it.
func (u *Unfilled) Fill(values map[string]string) (*Filled, error) {
	program := slices.Clone(u.empty)
	program[0] = u.version
	left := maps.Clone(values)
	var missing []string
	for _, v := range u.values {
		text, ok := values[v.Name]
		if !ok {
			missing = append(missing, v.Name)
			continue
		}
		delete(left, v.Name)
		data, err := parse(v.Type, text)
		if err != nil {
			return nil, fmt.Errorf("the value of %s: %w", v.Name, err)
		}
		for _, at := range v.At {
			copy(program[at:], data)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("no value for %s", strings.Join(missing, ", "))
	}
	if len(left) > 0 {
		return nil, fmt.Errorf("the program has no value named %s", strings.Join(slices.Sorted(maps.Keys(left)), ", "))
	}
	if err := account.Move(program); err != nil {
		return nil, err
	}
	f := &Filled{Program: program, Address: account.Text(account.Of(program))}
	if u.version >= 14 {
		address, salt, err := account.Salted(program)
		if err != nil {
			return nil, err
		}
		f.Salted = &Salted{account.Text(address), salt}
	}
	return f, nil
}

// Values reads the values of a filled program, for example of one from the
// chain. It fails for every program that Fill cannot have made.
func (u *Unfilled) Values(program []byte) (map[string]string, error) {
	other := errors.New("this is another program, or it has values that Fill does not write")
	if len(program) != len(u.empty) {
		return nil, other
	}
	values := map[string]string{}
	for _, v := range u.values {
		values[v.Name] = text(v.Type, program[v.At[0]:v.At[0]+v.Bytes])
	}
	// All other bytes, all places of a value and the salt have to be the same.
	if again, err := u.Fill(values); err != nil || !bytes.Equal(again.Program, program) {
		return nil, other
	}
	return values, nil
}
