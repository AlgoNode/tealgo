package compiler

import (
	"fmt"
	"strings"
	"testing"
)

// Every form of assignment to a part of a box, and literals without field
// names, give the programs of their long form. TestStoragePairs builds them.
var partPairs = []struct{ form, long string }{
	{"small.Part(x).Leg.A = y", "small.Part(x).Leg.A = y"},
	{"small.Part(x).Leg.A += y", "small.Part(x).Leg.A = small.Part(x).Leg.A + y"},
	{"small.Part(x).Leg.A -= y", "small.Part(x).Leg.A = small.Part(x).Leg.A - y"},
	{"small.Part(x).Leg.A <<= 3", "small.Part(x).Leg.A = small.Part(x).Leg.A << 3"},
	{"small.Part(x).Leg.A &^= y", "small.Part(x).Leg.A = small.Part(x).Leg.A & ^y"},
	{"small.Part(x).Leg.A++", "small.Part(x).Leg.A = small.Part(x).Leg.A + 1"},
	{"small.Part(x).Leg.A--", "small.Part(x).Leg.A = small.Part(x).Leg.A - 1"},
	{"small.Part(x).Leg.A *= y + 2", "small.Part(x).Leg.A = small.Part(x).Leg.A * (y + 2)"},
	{"small.Part(x).Key |= 6", "small.Part(x).Key = small.Part(x).Key | 6"},
	{"small.Part(x).Key &^= big", "small.Part(x).Key = small.Part(x).Key &^ big.Must()"},
	{"table.Part(x).N += total", "table.Part(x).N = table.Part(x).N + total.Must()"},
	{"fixed.Part().N += y", "fixed.Part().N = fixed.Part().N + y"},
	{"grid.Part()[x].Leg.B += y", "grid.Part()[x].Leg.B = grid.Part()[x].Leg.B + y"},
	{"grid.Part()[(x)].Leg.B += grid.Part()[y].Leg.A", "grid.Part()[(x)].Leg.B = grid.Part()[(x)].Leg.B + grid.Part()[y].Leg.A"},
	{"cells.Part(State(x))[1][y] += 5", "k := State(x)\ncells.Part(k)[1][y] = cells.Part(k)[1][y] + 5"},
	{"small.Part(7).Leg.A += next(y)", "small.Part(7).Leg.A = small.Part(7).Leg.A + next(y)"},
	{"small.Other(1234).Part(x).Leg.A += y", "small.Other(1234).Part(x).Leg.A = small.Other(1234).Part(x).Leg.A + y"},
	// Any operand but a name or a number is evaluated once, in order.
	{"small.Part(next(x)).Leg.A += y", "k := next(x)\nsmall.Part(k).Leg.A = small.Part(k).Leg.A + y"},
	{"cells.Part(3)[next(x)][next(y)] += next(1)", "i := next(x)\nj := next(y)\ncells.Part(3)[i][j] = cells.Part(3)[i][j] + next(1)"},
	{"cells.Other(next(1)).Part(State(next(2)))[next(3)][x+1]--",
		"a := next(1)\nk := State(next(2))\ni := next(3)\nj := x + 1\ncells.Other(a).Part(k)[i][j] = cells.Other(a).Part(k)[i][j] - 1"},
	{"small.Part(total).Leg.A += y", "k := total.Must()\nsmall.Part(k).Leg.A = small.Part(k).Leg.A + y"},
	{"if small.Part(x).Leg.A += y; on { x = 1 }", "small.Part(x).Leg.A = small.Part(x).Leg.A + y\nif on { x = 1 }"},
	{"for i := range 3 { grid.Part()[i].Leg.A += i }", "for i := range 3 { grid.Part()[i].Leg.A = grid.Part()[i].Leg.A + i }"},

	// Several targets.
	{"small.Part(x).Rate, y = 5, 1", "v, w := uint16(5), 1\nsmall.Part(x).Rate = v\ny = w"},
	{"small.Part(x).On, small.Part(x).Flags[y] = on, true", "v, w := on, true\nsmall.Part(x).On = v\nsmall.Part(x).Flags[y] = w"},
	{"grid.Part()[x].Leg, grid.Part()[y].Leg = grid.Part()[y].Leg, grid.Part()[x].Leg",
		"v, w := grid.Part()[y].Leg, grid.Part()[x].Leg\ngrid.Part()[x].Leg = v\ngrid.Part()[y].Leg = w"},
	{"small.Part(next(1)).Marks[next(2)], funds[who], x = 7, next(3), 9",
		"k := next(1)\ni := next(2)\nu, v, w := uint32(7), next(3), 9\nsmall.Part(k).Marks[i] = u\nfunds.Set(who, v)\nx = w"},
	{"x, small.Part(x).Leg.A = y, 7", "k := x\nv, w := y, 7\nx = v\nsmall.Part(k).Leg.A = w"},
	{"small.Part(x).Leg.A, on = found(y)", "v, w := found(y)\nsmall.Part(x).Leg.A = v\non = w"},
	{"small.Part(x).Leg.A, on = votes[y]", "v, w := votes.Get(y)\nsmall.Part(x).Leg.A = v\non = w"},
	{"small.Part(x).Leg.A, _ = found(y)", "v, _ := found(y)\nsmall.Part(x).Leg.A = v"},

	// Literals.
	{"long.Part()[x] = Row2{x, y}", "long.Part()[x] = Row2{A: x, B: y}"},
	{"row = Row{who, x, on, [2]Leg{Leg{1, text}, Leg{y, text + text}}}", "row = Row{Who: who, N: x, On: on, Legs: [2]Leg{Leg{N: 1, Tag: text}, Leg{N: y, Tag: text + text}}}"},
	{"small.Part(x).Leg = Row2{next(1), next(2)}", "small.Part(x).Leg = Row2{A: next(1), B: next(2)}"},
	{"Emit(Row2{x, y})", "Emit(Row2{A: x, B: y})"},
	{"Emit(One{y})", "Emit(One{N: y})"},
}

// A part that a statement changes is written, so a readonly method cannot.
func TestPartEffects(t *testing.T) {
	for _, body := range []string{"small.Part(x).Leg.A += 1", "small.Part(x).Leg.A--", "small.Part(x).On, x = on, 1"} {
		src := strings.Replace(keptIn("readonly", body), "work(x, y, on, who, data, text, row)", body, 1)
		want(t, "E_READONLY", body, src, strings.LastIndex(src, body))
		mustBuild(t, strings.Replace(src, "//tealgo:readonly", "//tealgo:method", 1))
	}
}

// refusals checks the whole message and place of the only error of each body.
func refusals(t *testing.T, list []struct{ at, body, reason string }, source func(string) string) {
	t.Helper()
	for _, tc := range list {
		src := source(tc.body)
		at := strings.Index(tc.body, tc.at)
		if tc.at == "" {
			at = len(tc.body)
		}
		_, err := Build("p.go", []byte(src))
		if err == nil {
			t.Errorf("accepted\n%s", tc.body)
			continue
		}
		offset := strings.Index(src, tc.body) + at
		line := strings.Count(src[:offset], "\n") + 1
		if got, need := err.Error(), fmt.Sprintf("p.go:%d:%d: %s", line, offset-strings.LastIndex(src[:offset], "\n"), tc.reason); got != need {
			t.Errorf("%s\n got %s\nwant %s", tc.body, got, need)
		}
	}
}

func TestRejectParts(t *testing.T) {
	const both = "literal mixes values with and without field names: name every field that it sets, or none"
	refusals(t, []struct{ at, body, reason string }{
		{"small.Part(x).Leg.A", "small.Part(x).Leg.A := 1", "E_TYPE: expected a name: assign to storage with ="},
		{"small.Part(x).Leg.A", "small.Part(x).Leg.A = 1, 2", "E_TYPE: 1 names for 2 values"},
		{"small.Part(x).Leg.A", "small.Part(x).Leg.A, y = 1", "E_TYPE: 2 names for 1 values"},
		{"on", "small.Part(x).Leg.A = on", "E_TYPE: want uint64, got bool"},
		{"+=", "small.Part(x).Leg.A += on", "E_TYPE: operator + on uint64 and bool"},
		{"on)", "small.Part(on).Leg.A += 1", "E_TYPE: want uint64, got bool"},
		{"on]", "small.Part(x).Marks[on] = 1", "E_TYPE: want uint64, got bool"},
		{"on]", "small.Part(x).Marks[on], y = 1, 2", "E_TYPE: want uint64, got bool"},
		{"300", "small.Part(x).Kind, y = 300, 2", "E_TYPE: literal does not fit uint8"},
		{"small", "small.Part().Leg.A += 1", "E_TYPE: small.Part takes 1 arguments, got 0"},
		{"long", "long.Part(x)[1].A += 1", "E_TYPE: long.Part takes 0 arguments, got 1"},
		{"small", "small.Part(x) += 1", "E_TYPE: Part needs a field or an index behind it"},
		{"small", "small.Part(x) = 1", "E_TYPE: Part needs a field or an index behind it"},
		{"small", "small.Part(x), y = 1, 2", "E_TYPE: Part needs a field or an index behind it"},
		{"table", "table.Part(x).Legs += 1", "E_TYPE: this part of a Row has no fixed place"},
		{"total", "total.Part(x).N += 1", "E_TYPE: total is in storage and this is a copy: compute the new value and write it with Set"},
		{"table", "table.Must(x).N += 1", "E_TYPE: table is in storage and this is a copy: compute the new value and write it with Set, or name the part with Part"},
		{"funds", "funds.Must(who) -= 1", "E_TYPE: funds is in storage and this is a copy: compute the new value and write it with Set, or name the value itself, as in funds[k] -= x"},

		{"}", "_ = Row2{x}", "E_TYPE: too few values in Row2 literal: 1 of 2 fields missing (B), list all of them or name those that it sets"},
		{"}", "_ = Row{who}", "E_TYPE: too few values in Row literal: 3 of 4 fields missing (N, On, Legs), list all of them or name those that it sets"},
		{"3", "_ = Row2{1, 2, 3, 4}", "E_TYPE: too many values in Row2 literal: it has 2 fields, got 4"},
		{"y", "Emit(One{x, y})", "E_TYPE: too many values in One literal: it has 1 field, got 2"},
		{"y", "_ = Row2{A: x, y}", "E_TYPE: Row2 " + both},
		{"B: y", "_ = Row2{x, B: y}", "E_TYPE: Row2 " + both},
		{"on", "_ = Row2{x, on}", "E_TYPE: want uint64, got bool"},
	}, func(body string) string { return keptIn("method", body) })
}
