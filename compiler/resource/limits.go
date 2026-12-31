package resource

import (
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/avm"
)

// This file has what only Oversized needs: whether a program for a target with
// a limit on the operands of byte math does the same as for one without it. An
// instruction with a longer operand traps on the first and goes on on the
// second. The programs still do the same if the second fails in the end
// whenever the operand was longer. So a long operand is a debt, which a later
// check of the length of that same value pays. A debt that is open where the
// program can succeed is a difference.

// maxStrict replaces maxInputs. Debts and stored values make more states of one
// routine, and mixing them would forget who owes what.
const maxStrict = 1024

// debt is an operand above a limit. An identity of zero has no value left whose
// check could pay it.
type debt struct {
	id, limit int
	at        avm.Span
	reason    string
}

func (s *state) owe(d debt) {
	if !slices.Contains(s.owed, d) {
		s.owed = append(s.owed, d)
		slices.SortFunc(s.owed, func(a, b debt) int {
			if a.at != b.at {
				return a.at.Start - b.at.Start
			}
			if a.id != b.id {
				return a.id - b.id
			}
			return strings.Compare(a.reason, b.reason)
		})
	}
}

// settle pays the debts of a value that is now known to be short enough.
func (s *state) settle(v value) {
	if v.id != 0 && v.kind != avm.Word {
		s.owed = slices.DeleteFunc(s.owed, func(d debt) bool { return d.id == v.id && v.max <= d.limit })
	}
}

// lose keeps the debts of an identity that now belongs to another value.
func (s *state) lose(id int) {
	for i := range s.owed {
		if s.owed[i].id == id {
			s.owed[i].id = 0
		}
	}
}

func (s *state) loseAll() {
	for i := range s.owed {
		s.owed[i].id = 0
	}
}

// cell is a value in the global state of the application. Nothing but the
// program itself changes it while the program runs, because the AVM refuses
// calls that come back to an application, so it can be followed like a slot.
type cell struct {
	key string
	value
}

// global follows the instructions on the state of the application itself.
// Before the operands leave the stack, it puts what is known into the results.
func (s *state) global(op string, args, out []value) {
	switch op {
	case "app_global_get", "app_global_get_ex":
		if c := s.cell(op, args); c != nil {
			out[0] = c.value
			if len(out) > 1 && c.kind == avm.Bytes {
				out[1] = number(1) // a missing one gives the word 0
			}
		}
	case "app_global_put", "app_global_del":
		key := args[0]
		if !key.known() { // it can be any of them
			s.cells = nil
			return
		}
		s.cells = slices.DeleteFunc(slices.Clone(s.cells), func(c cell) bool { return c.key == key.data })
		if op == "app_global_put" {
			s.keep(key.data, args[1])
		}
	}
}

// remember ties a cell to the result of a read, which has an identity by now.
func (s *state) remember(op string, args, out []value) {
	if op != "app_global_get" && op != "app_global_get_ex" {
		return
	}
	if c := s.cell(op, args); c != nil {
		c.id = out[0].id
	} else if key := args[len(args)-1]; own(op, args) && key.known() {
		s.keep(key.data, out[0])
	}
}

func (s *state) keep(key string, v value) {
	s.cells = append(s.cells, cell{key, v})
	slices.SortFunc(s.cells, func(a, b cell) int { return strings.Compare(a.key, b.key) })
}

// own reports whether a read is one of the application itself.
func own(op string, args []value) bool {
	return op == "app_global_get" || args[0].fixed() && args[0].lo == 0 || args[0].from == "global CurrentApplicationID"
}

func (s *state) cell(op string, args []value) *cell {
	key := args[len(args)-1]
	if !own(op, args) || !key.known() {
		return nil
	}
	at := slices.IndexFunc(s.cells, func(c cell) bool { return c.key == key.data })
	if at < 0 {
		return nil
	}
	return &s.cells[at]
}

// meet joins the cells and debts of another path into s, which is new, and
// reports whether there is more to know than in the old state.
func (s *state) meet(old *state, widen bool) (changed bool) {
	var both []cell
	for _, c := range old.cells {
		at := slices.IndexFunc(s.cells, func(x cell) bool { return x.key == c.key })
		if at < 0 {
			changed = true
			continue
		}
		v := join(c.value, s.cells[at].value, widen)
		changed = changed || !same(c.value, v)
		both = append(both, cell{c.key, v})
	}
	now := s.owed
	s.cells, s.owed = both, slices.Clone(old.owed)
	for _, d := range now {
		s.owe(d)
	}
	return changed || len(s.owed) > len(old.owed)
}
