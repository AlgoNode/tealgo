package front

import (
	"go/ast"
	"maps"
	"slices"

	"github.com/AlgoNode/tealgo/compiler/ir"
)

// Event is one ARC-28 event that the programs can log.
type Event struct {
	Name, Signature, Selector string
	of                        ir.Type
}

// emit logs a record as an ARC-28 event. The record names the event and its
// arguments.
func (b *body) emit(e *ast.CallExpr) {
	b.arity(e, "Emit", 1)
	v := b.expr(e.Args[0])
	l := b.layout(v.Type)
	if l == nil || l.names == nil || hidden(v.Type) {
		b.fail(e.Args[0].Pos(), "E_TYPE", "an event is a record, not %s", v.Type)
	}
	name := l.name
	if !methodName(name) {
		b.fail(e.Args[0].Pos(), "E_ABI", "%s is not a valid event name", name)
	}
	event := Event{name, name + l.wire, selector(name + l.wire), v.Type}
	for _, other := range b.events {
		if other.Selector == event.Selector && other.Signature != event.Signature {
			b.fail(e.Args[0].Pos(), "E_ABI", "%s and %s start with the same four bytes", event.Signature, other.Signature)
		} else if other.Signature == event.Signature && other.of != event.of {
			b.fail(e.Args[0].Pos(), "E_ABI", "the interface cannot describe both %s and %s as event %s, rename one", other.of, event.of, event.Signature)
		}
	}
	b.op("log", nil, nil, b.one("concat", ir.Bytes, b.raw(event.Selector), b.one(ir.OpView, ir.Bytes, v)))
	b.events[b.cur.Code[len(b.cur.Code)-1]] = event
}

// emitted lists the events of code by name.
func (u *unit) emitted(code []*ir.Instr) []Event {
	found := map[string]Event{}
	for _, in := range code {
		if e, ok := u.events[in]; ok {
			found[e.Signature] = e
		}
	}
	var list []Event
	for _, signature := range slices.Sorted(maps.Keys(found)) {
		list = append(list, found[signature])
	}
	return list
}

// eventObjects describes events for ARC-56.
func (u *unit) eventObjects(events []Event, docs map[string]string, structs object) []object {
	list := []object{}
	for _, e := range events {
		l, args := u.layout(e.of), []object{}
		for i, t := range l.types {
			arg := object{"name": l.names[i], "type": u.layout(t).wire}
			set(arg, "struct", u.structOf(t, structs))
			args = append(args, arg)
		}
		row := object{"name": e.Name, "args": args}
		set(row, "desc", docs[l.symbol])
		list = append(list, row)
	}
	return list
}
