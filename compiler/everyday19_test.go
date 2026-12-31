package compiler

import (
	"bytes"
	"testing"
)

// Methods, generic functions, storage forms and named errors work together.
// Each source has the programs of its long form.
func TestStorageWithMethods(t *testing.T) {
	const top = "//tealgo:app global=8,8 local=4,4\npackage p\ntype State uint64\ntype Row struct { N uint64; At State }\n" +
		"var ErrNone = errors.New(\"none\")\nvar words = BoxMap[State, uint64](\"w\")\nvar rows = BoxMap[uint64, Row](\"r\")\nvar now = Global[State](\"n\")\nvar sum = Global[uint64](\"t\")\n"
	const methods = "func (s *State) Next() uint64 { *s += 1; return 7 }\nfunc (s State) Double() State { return s * 2 }\n" +
		"func (r *Row) Add(n uint64) uint64 { r.N += n; return r.N }\nfunc (r Row) Full() bool { return r.N > 9 }\n" +
		"func need[T uint64 | State | Row](v T, ok bool) T { if !ok { panic(ErrNone) }; return v }\n"
	const functions = "func next(s State) (uint64, State) { s = s + 1; return 7, s }\nfunc double(s State) State { return s * 2 }\n" +
		"func add(r Row, n uint64) (uint64, Row) { r.N = r.N + n; return r.N, r }\nfunc full(r Row) bool { return r.N > 9 }\n" +
		"func needWord(v uint64, ok bool) uint64 { if !ok { panic(\"none\") }; return v }\nfunc needRow(v Row, ok bool) Row { if !ok { panic(\"none\") }; return v }\n"
	source := func(helpers, body string) string {
		return top + helpers + "//tealgo:method\nfunc Run(s State, k, x uint64) {\n" + body + "\nLog(Itob(uint64(s)) + Itob(x))\n}\n" + tail
	}
	for _, c := range []struct{ name, short, long string }{
		{"key that the value changes", "words[s] += s.Next()", "key := s\nold := words.Must(key)\nv, t := next(s)\ns = t\nwords.Set(key, old + v)"},
		{"key and value of an assignment", "words[s] = s.Next()", "key := s\nv, t := next(s)\ns = t\nwords.Set(key, v)"},
		{"parallel assignment", "words[s], x = s.Next(), k", "key := s\nv, t := next(s)\ns = t\ny := k\nwords.Set(key, v)\nx = y"},
		{"key that another key changes", "words[s], words[s.Double()+State(s.Next())] = k, x", "a := s\nd := double(s)\nv, t := next(s)\ns = t\nb := d + State(v)\ny, z := k, x\nwords.Set(a, y)\nwords.Set(b, z)"},
		{"method on what is stored", "if rows[k].Full() { x = 1 }\nnow = now.Double()", "if full(rows.Must(k)) { x = 1 }\nnow.Set(double(now.Must()))"},
		{"copy, change, write back", "row := rows[k]\nx = row.Add(5)\nrows[k] = row", "row := rows.Must(k)\nn, changed := add(row, 5)\nrow = changed\nx = n\nrows.Set(k, row)"},
		{"generic function over a lookup", "v, ok := words[s]\nx = need(v, ok)\nr, found := rows[k]\nx += need(r, found).N", "v, ok := words.Get(s)\nx = needWord(v, ok)\nr, found := rows.Get(k)\nx = x + needRow(r, found).N"},
	} {
		for _, avm := range []int{14, 13} { // the locals have another order without the optimizer
			a, err := BuildWith("p.go", []byte(source(methods, c.short)), Options{AVM: avm})
			if err != nil {
				t.Errorf("%s: %v", c.name, err)
				continue
			}
			b, err := BuildWith("p.go", []byte(source(functions, c.long)), Options{AVM: avm})
			if err != nil {
				t.Errorf("%s, long form: %v", c.name, err)
				continue
			}
			if !bytes.Equal(a.Files["approval.bin"], b.Files["approval.bin"]) {
				t.Errorf("%s, AVM %d:\n%s\n--- long form\n%s", c.name, avm, a.Files["approval.teal"], b.Files["approval.teal"])
			}
		}
	}
	says(t, source(methods, "rows.Double()"), "rows has no method Double")
	says(t, source(methods, "rows[k].Add(5)"), "Add changes its receiver, but rows is in storage: copy the value to a variable, change that and write it back")
	says(t, source(methods, "x = now.Next()"), "Next changes its receiver, but now is in storage: copy the value to a variable, change that and write it back")
}
