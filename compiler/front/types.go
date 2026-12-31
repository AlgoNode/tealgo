package front

import (
	"cmp"
	"fmt"
	"go/ast"
	"slices"
	"strconv"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// layout describes a type that has an ARC-4 encoding. Records and arrays live
// on the stack in that encoding, everything else in its own form.
type layout struct {
	shape
	wire  string
	loose bool     // contains bools, whose padding needs a check
	list  bool     // an array
	n     uint64   // length of a fixed array, zero for a dynamic one
	of    ir.Type  // element type of an array
	name  string   // of a record, as declared
	names []string // its fields
	types []ir.Type

	symbol string // the unique name of a record
	levels int    // of types inside of each other
}

// The text of a type repeats that of its parts, so 30 records that have two
// lists of the one before would need gigabytes. These limits stop them.
const (
	maxLevels = 1000
	maxWire   = 1 << 20 // bytes
)

// within checks the limits of a type.
func (l *layout) within() error {
	if l.levels > maxLevels {
		return fmt.Errorf("the type has more than %d levels", maxLevels)
	}
	if len(l.wire) > maxWire {
		return errWire
	}
	return nil
}

var errWire = fmt.Errorf("the ARC-4 type has more than %d bytes of text", maxWire)

func (l *layout) compound() bool { return l.list || l.types != nil }

// scalar returns nil for a type that is not a single value.
func scalar(t ir.Type) *layout {
	t = base(t) // no declared name leaves the compiler
	if t == ir.Bytes {
		return &layout{shape: shape{size: 2, dynamic: true}, wire: "byte[]"}
	}
	s, ok := scalarShape(string(t))
	if !ok {
		return nil
	}
	return &layout{shape: s, wire: string(t), loose: s.flag}
}

// recordType keeps a record apart from the number type of the same name. A
// contract may declare the names of number types.
func recordType(name string) ir.Type {
	if _, number := width(ir.Type(name)); number {
		return ir.Type("record " + name)
	}
	return ir.Type(name)
}

// layout returns nil for a type without a wire encoding.
func (u *unit) layout(t ir.Type) *layout {
	if l := scalar(t); l != nil {
		return l
	}
	return u.layouts[t]
}

// wireType resolves e and requires a wire encoding.
func (u *unit) wireType(e ast.Expr) ir.Type {
	t := u.typeOf(e)
	if u.layout(t) == nil {
		u.fail(e.Pos(), "E_ABI", "%s has no wire encoding", t)
	}
	return t
}

// boxType resolves the value type of a box. It can be a fixed
// array that only fits the box, whose elements still fit an AVM value.
func (u *unit) boxType(e ast.Expr) ir.Type {
	if array, ok := e.(*ast.ArrayType); ok {
		return u.arrayType(array, avm.MaxBox)
	}
	return u.wireType(e)
}

func (u *unit) arrayType(e *ast.ArrayType, limit uint64) ir.Type {
	of := u.wireType(e.Elt)
	from := u.layout(of)
	l := &layout{list: true, of: of, loose: from.loose, levels: from.levels + 1}
	name := ""
	if e.Len != nil {
		l.n = u.length(e.Len)
		name = strconv.FormatUint(l.n, 10)
	} else if of == "byte" && u.standsForByte(e.Elt) {
		return ir.Bytes // []T for T = byte
	} else if base(of) == "byte" && !u.standsForByte(e.Elt) {
		u.fail(e.Pos(), "E_TYPE", "use bytes for a dynamic byte array")
	}
	l.wire = from.wire + "[" + name + "]"
	var err error
	if l.shape, err = from.array(l.n); err != nil && (l.dynamic || l.size > limit) {
		u.fail(e.Pos(), "E_ABI", "%s", err)
	}
	if err := l.within(); err != nil {
		u.fail(e.Pos(), "E_ABI", "%s", err)
	}
	t := ir.Type("[" + name + "]" + string(of))
	u.layouts[t] = l
	return t
}

// standsForByte reports a type parameter that is byte. Then []T is bytes. A
// trial keeps a list, so that nothing is mixed that differs for other types.
func (u *unit) standsForByte(e ast.Expr) bool {
	id, ok := e.(*ast.Ident)
	return ok && u.behind(u.bound[u.sym(id)]) == "byte"
}

// binds reports whether a type parameter of the function in work is t.
func (u *unit) binds(t ir.Type) bool {
	for _, of := range u.bound {
		if of == t {
			return true
		}
	}
	return false
}

// listOf returns the dynamic array of a type with a wire encoding.
func (u *unit) listOf(of ir.Type) ir.Type {
	from := u.layout(of)
	l := &layout{list: true, of: of, loose: from.loose, wire: from.wire + "[]"}
	l.shape, _ = from.array(0) // always two bytes in a head
	t := "[]" + of
	u.layouts[t] = l
	return t
}

// record resolves a declared record on its first use.
func (u *unit) record(id *ast.Ident) ir.Type {
	symbol := u.sym(id)
	switch u.types[symbol].Type.(type) {
	case *ast.Ident:
		return u.defined(id)
	case *ast.ArrayType:
		return u.namedArray(id)
	}
	t := recordType(symbol)
	if u.layouts[t] != nil {
		return t
	}
	if u.open[symbol] {
		u.fail(id.Pos(), "E_CYCLE", "record %s contains itself", id.Name)
	}
	if u.broken[symbol] {
		panic(bail{})
	}
	u.open[symbol] = true
	defer delete(u.open, symbol)
	ok := u.guard(func() {
		spec := u.types[symbol]
		var names []string
		var types []ir.Type
		for _, f := range spec.Type.(*ast.StructType).Fields.List {
			ft := u.wireType(f.Type)
			for _, n := range f.Names {
				if n.Name == "_" || slices.Contains(names, n.Name) {
					u.fail(n.Pos(), "E_NAME", "field %s is blank or repeated", n.Name)
				}
				names, types = append(names, n.Name), append(types, ft)
			}
		}
		if len(types) == 0 {
			u.fail(spec.Pos(), "E_ABI", "a record needs a field")
		}
		l, err := u.tupleLayout(types)
		if err != nil {
			u.fail(spec.Pos(), "E_ABI", "%s", err)
		}
		l.name, l.symbol, l.names = spec.Name.Name, symbol, names
		u.layouts[t] = l
	})
	if !ok {
		u.broken[symbol] = true
		panic(bail{})
	}
	return t
}

func (u *unit) tupleLayout(types []ir.Type) (*layout, error) {
	l := &layout{types: types}
	var wires []string
	size := 0
	for _, t := range types {
		m := u.layout(t)
		l.loose = l.loose || m.loose
		l.levels = max(l.levels, m.levels+1)
		if size += len(m.wire); size <= maxWire { // else see within
			wires = append(wires, m.wire)
		}
	}
	l.wire = "(" + strings.Join(wires, ",") + ")"
	var err error
	if l.shape, _, err = tupleShape(u.shapes(types)); err == nil && size > maxWire {
		return l, errWire
	}
	return l, cmp.Or(err, l.within())
}

func (u *unit) shapes(types []ir.Type) []shape {
	var out []shape
	for _, t := range types {
		out = append(out, u.layout(t).shape)
	}
	return out
}

// array gives the shape of n elements, or of a dynamic array when n is zero.
func (s shape) array(n uint64) (shape, error) {
	switch {
	case n == 0:
		s = shape{size: 2, dynamic: true}
	case s.flag:
		s = shape{size: (n + 7) / 8}
	case s.dynamic:
		s.size = n * (s.size + 2)
	default:
		s.size *= n
	}
	return s, s.check()
}

// place is where the head of a tuple member starts.
type place struct{ at, bit uint64 }

// head returns the size of all heads, which is where the first tail starts.
func head(members []shape, places []place) uint64 {
	last := len(members) - 1
	switch m := members[last]; {
	case m.flag:
		return places[last].at + 1
	case m.dynamic:
		return places[last].at + 2
	default:
		return places[last].at + m.size
	}
}
