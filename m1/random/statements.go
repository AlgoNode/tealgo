package main

import (
	"encoding/hex"
	"fmt"
	"math/big"
	"math/rand"
	"slices"
	"strconv"
	"strings"
)

// lines joins statements. Their effects run in the same order.
func lines(list []stmt) stmt {
	src := ""
	for _, s := range list {
		src += s.src + "\n"
	}
	return stmt{src, func(e *env) {
		for _, s := range list {
			tick(e)
			s.exec(e)
		}
	}}
}

// block has names of its own. It reports whether it always ends its path.
func (m *maker) block(size, nest int, end bool) (s stmt, done bool) {
	m.in(func() { s, done = m.rest(size, nest, end) })
	return s, done
}

func (m *maker) rest(size, nest int, end bool) (stmt, bool) {
	var list []stmt
	for range size {
		s, over := m.stmt(nest)
		list = append(list, s)
		if over {
			return lines(list), true
		}
	}
	if end {
		list = append(list, m.leave())
	}
	return lines(list), end
}

func (m *maker) leave() stmt {
	if len(m.returns) > 0 && m.Intn(2) == 0 {
		names := m.returns
		return stmt{"return", func(e *env) {
			out := []any{}
			for _, n := range names {
				out = append(out, e.vars[n])
			}
			panic(leave{out})
		}}
	}
	var values []value
	var src []string
	for _, k := range m.results {
		v := m.value(k, 2)
		values, src = append(values, v), append(src, v.src)
	}
	return stmt{strings.TrimSpace("return " + strings.Join(src, ", ")), func(e *env) {
		out := []any{}
		for _, v := range values {
			out = append(out, v.eval(e))
		}
		panic(leave{out})
	}}
}

// failure is a call that never comes back, or one that does for its argument.
func (m *maker) failure() stmt {
	stop := func(*env) { panic(trap{}) }
	switch m.Intn(9) {
	case 0:
		return stmt{"fail()", stop}
	case 1:
		return stmt{"failLogged()", stop}
	case 2:
		v := m.value(u64, 1)
		return stmt{"failLate(" + v.src + ")", func(e *env) { v.eval(e); panic(trap{}) }}
	case 3:
		return stmt{"failDeep()", stop}
	case 4:
		return stmt{"refuse()", func(*env) { panic(reject{}) }}
	case 5:
		v := m.value(all[m.Intn(len(all))], 1)
		return stmt{"_ = failWith(" + v.src + ")", func(e *env) { v.eval(e); panic(trap{}) }}
	case 6:
		if v, ok := m.pickVar(func(v variable) bool { return v.of == pair && !v.bound }); ok {
			return stmt{v.name + ".Fail()", stop}
		}
	case 7:
		n, most := m.literal(u64, 0), m.literal(u64, 0)
		return stmt{"_ = checkBelow(" + n.src + ", " + most.src + ")", func(e *env) {
			if n.eval(e).(*big.Int).Cmp(most.eval(e).(*big.Int)) >= 0 {
				panic(reject{})
			}
		}}
	}
	v := m.literal(boolean, 0)
	return stmt{"check(" + v.src + ")", func(e *env) { must(v.eval(e).(bool)) }}
}

// end leaves the path for good.
func (m *maker) end() stmt {
	src := []string{"panic(\"end\")", "Trap()", "panic(ErrLogged)", "panic(ErrNamed)", "Reject()"}[m.Intn(5)]
	return stmt{src, func(*env) {
		if src == "Reject()" {
			panic(reject{})
		}
		panic(trap{})
	}}
}

func (m *maker) define() stmt {
	k := all[m.Intn(len(all))]
	form := m.Intn(6)
	v := m.value(k, 3)
	use := func(name string) string { return "\n_ = " + name }
	switch {
	case form == 0:
		name := m.declare(k, false)
		return stmt{"var " + name + " " + m.called(k) + use(name), func(e *env) { e.vars[name] = k.zero() }}
	case form == 1:
		name := m.declare(k, false)
		return stmt{"var " + name + " " + m.called(k) + " = " + v.src + use(name), func(e *env) { e.vars[name] = v.eval(e) }}
	case form == 2: // a value that nobody uses
		return stmt{"_ = " + v.src, func(e *env) { v.eval(e) }}
	case form == 3 && k.form != "array" && k.form != "list" && k.form != "record":
		c := m.literal(k, 0)
		if c.of.form == "text" { // a conversion is no constant
			c.src = quote(c.eval(nil).(string))
		}
		name := m.declare(k, true)
		last := m.scopes[len(m.scopes)-1]
		last[len(last)-1].fixed = true
		return stmt{"const " + name + " " + k.name + " = " + c.src, func(e *env) { e.vars[name] = c.eval(e) }}
	}
	name := m.declare(k, false)
	return stmt{name + " := " + v.src + use(name), func(e *env) { e.vars[name] = v.eval(e) }}
}

func (m *maker) assign() (stmt, bool) {
	k := all[m.Intn(len(all))]
	if m.reads && m.Intn(4) == 0 {
		name := "total"
		k = u64
		if m.Intn(2) == 0 {
			name, k = "note", raw
		}
		v := m.value(k, 2)
		if k == u64 && m.Intn(3) == 0 {
			return stmt{"total ^= " + v.src, func(e *env) {
				old := e.vars["total"].(*big.Int) // read before the right side runs
				e.vars["total"] = new(big.Int).Xor(old, v.eval(e).(*big.Int))
			}}, true
		}
		src := name + " = " + v.src
		if m.Intn(3) == 0 {
			src = name + ".Set(" + v.src + ")"
		}
		return stmt{src, func(e *env) {
			x := v.eval(e)
			if text, ok := x.(string); ok {
				must(len("n")+len(text) <= 128) // the ledger's limit for key and value
			}
			e.vars[name] = x
		}}, true
	}
	p, ok := m.place(func(o *kind) bool { return o == k })
	if !ok {
		return stmt{}, false
	}
	switch m.Intn(6) {
	case 0: // an operator
		if k.form == "number" {
			op := []string{"&", "|", "^", "&^", "+", "<<", ">>", "/", "%", "*", "-"}[m.Intn(11)]
			v := m.value(k, 2)
			if n := map[string]int64{"<<": 2, ">>": 3, "/": 3, "%": 5, "*": 1, "-": 0}; strings.Contains("<<>>/%*-", op) {
				v = value{strconv.FormatInt(n[op], 10), k, true, func(*env) any { return big.NewInt(n[op]) }}
			}
			return stmt{p.src + " " + op + "= " + v.src, func(e *env) {
				p.at(e)
				old := p.get(e).(*big.Int)
				p.set(e, calculate(k, op, old, v.eval(e).(*big.Int)))
			}}, true
		}
		if k.form == "text" {
			v := m.value(k, 1)
			return stmt{p.src + " += " + v.src, func(e *env) {
				p.at(e)
				old := p.get(e).(string)
				p.set(e, limited(old+v.eval(e).(string)))
			}}, true
		}
	case 1:
		if k.form == "number" {
			op, n := "++", int64(1)
			if m.Intn(6) == 0 {
				op, n = "--", -1
			}
			return stmt{p.src + op, func(e *env) {
				p.at(e)
				p.set(e, k.inRange(new(big.Int).Add(p.get(e).(*big.Int), big.NewInt(n))))
			}}, true
		}
	case 2: // two at once
		a, okA := m.pickVar(func(v variable) bool { return !v.bound && v.of == k })
		b, okB := m.pickVar(func(v variable) bool { return !v.bound && v.of == k && v.name != a.name })
		if okA && okB {
			x, y := m.value(k, 2), m.value(k, 1)
			return stmt{a.name + ", " + b.name + " = " + x.src + ", " + y.src, func(e *env) {
				p := x.eval(e)
				q := y.eval(e)
				e.vars[a.name], e.vars[b.name] = p, q
			}}, true
		}
	}
	v := m.value(k, 3)
	return stmt{p.src + " = " + v.src, func(e *env) {
		p.at(e)
		x := v.eval(e)
		p.set(e, x)
	}}, true
}

// change calls a method with a pointer.
func (m *maker) change() (stmt, bool) {
	if m.Intn(2) == 0 {
		p, ok := m.place(func(o *kind) bool { return o == amount })
		if !ok {
			return stmt{}, false
		}
		name := m.declare(u64, false)
		return stmt{name + " := " + p.src + ".Flip()\n_ = " + name, func(e *env) {
			p.at(e)
			n := new(big.Int).Xor(p.get(e).(*big.Int), big.NewInt(3))
			p.set(e, n)
			e.vars[name] = n
		}}, true
	}
	p, ok := m.place(func(o *kind) bool { return o == pair })
	if !ok {
		return stmt{}, false
	}
	v := m.value(raw, 2)
	return stmt{"_ = " + p.src + ".Turn(" + v.src + ")", func(e *env) {
		p.at(e)
		b := v.eval(e)
		old := p.get(e).([]any)
		p.set(e, []any{old[0], b, !old[2].(bool)})
	}}, true
}

func (m *maker) stmt(nest int) (stmt, bool) {
	switch n := m.Intn(28); {
	case n < 5:
		return m.define(), false
	case n < 9:
		if s, ok := m.assign(); ok {
			return s, false
		}
	case n < 10:
		if s, ok := m.change(); ok {
			return s, false
		}
	case n < 11 && m.Intn(9) == 0:
		return m.failure(), false // and more statements behind it
	case n < 12 && len(m.loops) > 0:
		return m.jump(), true
	case n < 13 && nest > 0:
		return m.guard(), false
	case n < 16 && nest > 0:
		return m.branch(nest)
	case n < 18 && nest > 0:
		return m.choose(nest)
	case n < 20 && nest > 0:
		return m.loop(nest), false
	case n < 21:
		c, ok := m.call(func(r routine) bool { return len(r.out) == 0 }, nil, 1)
		if ok {
			return stmt{c.src, func(e *env) { c.eval(e) }}, false
		}
	case n < 22:
		var of routine
		c, ok := m.call(func(r routine) bool { of = r; return len(r.out) == 2 && !r.generic && of.name != "" }, nil, 1)
		if ok {
			var out []*kind
			for _, r := range m.routines {
				if strings.HasPrefix(c.src, r.name+"(") {
					out = r.out
				}
			}
			a, b := m.declare(out[0], false), m.declare(out[1], false)
			return stmt{a + ", " + b + " := " + c.src + "\n_, _ = " + a + ", " + b, func(e *env) {
				v := c.eval(e).([]any)
				e.vars[a], e.vars[b] = v[0], v[1]
			}}, false
		}
	case n < 23 && nest > 0:
		s, done := m.block(1+m.Intn(3), nest-1, m.Intn(6) == 0)
		return stmt{"{\n" + s.src + "}", s.exec}, done
	}
	if m.Intn(3) == 0 {
		if s, done, ok := m.later(nest); ok {
			return s, done
		}
	}
	if m.Intn(5) > 0 {
		if s, done, ok := m.more(nest); ok {
			return s, done
		}
	}
	return m.log(), false
}

func (m *maker) log() stmt {
	k := all[m.Intn(len(all))]
	v := m.value(k, 2)
	src := "Encode(" + v.src + ")"
	if k == raw {
		src = v.src
	}
	return stmt{"Log(" + src + ")", func(e *env) {
		x := v.eval(e)
		out := k.encode(x)
		if k == raw {
			out = x.(string)
		}
		*e.logs = append(*e.logs, out)
	}}
}

// encode gives the bytes of ARC-4.
func (k *kind) encode(v any) string {
	switch k.form {
	case "number":
		return string(v.(*big.Int).FillBytes(make([]byte, k.bits/8)))
	case "bool":
		return map[bool]string{false: "\x00", true: "\x80"}[v.(bool)]
	case "text":
		s := v.(string)
		return string([]byte{byte(len(s) >> 8), byte(len(s))}) + s
	}
	kinds := k.fields
	head, tail := "", ""
	all := v.([]any)
	if k.fields == nil {
		for range all {
			kinds = append(kinds, k.elem)
		}
	}
	count := ""
	if k.form == "list" {
		count = string([]byte{byte(len(all) >> 8), byte(len(all))})
	}
	size := 0
	for _, f := range kinds {
		size += f.width()
	}
	for i, f := range kinds {
		part := f.encode(all[i])
		if f.open() {
			at := size + len(tail)
			head += string([]byte{byte(at >> 8), byte(at)})
			tail += part
		} else {
			head += part
		}
	}
	return count + head + tail
}

// open reports a type whose encoding has no fixed length.
func (k *kind) open() bool {
	return k.form == "text" || k.form == "list" || slices.ContainsFunc(k.fields, (*kind).open)
}

func (k *kind) width() int {
	n := 0
	switch {
	case k.open():
		return 2
	case k.form == "number":
		return int(k.bits / 8)
	case k.form == "bool":
		return 1
	case k.form == "array":
		return k.n * k.elem.width()
	}
	for _, f := range k.fields {
		n += f.width()
	}
	return n
}

// guard fails behind a condition, sometimes with work that nobody sees.
func (m *maker) guard() stmt {
	c := m.value(boolean, 2)
	if m.Intn(15) > 0 { // seldom true
		of := m.value(u64, 1)
		c = value{"(" + of.src + " > 18446744073709551000)", boolean, false, func(e *env) any {
			return of.eval(e).(*big.Int).Cmp(number(18446744073709551000)) > 0
		}}
	}
	if m.Intn(4) == 0 {
		return stmt{"Assert(!" + c.src + ", \"guard\")", func(e *env) { must(!c.eval(e).(bool)) }}
	}
	var s stmt
	m.in(func() {
		var list []stmt
		for range m.Intn(3) {
			list = append(list, m.define())
		}
		if m.Intn(3) > 0 {
			list = append(list, m.failure())
		} else {
			list = append(list, m.end())
		}
		s = lines(list)
	})
	if m.Intn(4) == 0 {
		return stmt{"if !" + c.src + " {\n} else {\n" + s.src + "}", func(e *env) {
			if c.eval(e).(bool) {
				s.exec(e)
			}
		}}
	}
	return stmt{"if " + c.src + " {\n" + s.src + "}", func(e *env) {
		if c.eval(e).(bool) {
			s.exec(e)
		}
	}}
}

func (m *maker) branch(nest int) (out stmt, done bool) {
	m.in(func() {
		first, start := "", func(*env) {}
		if m.Intn(3) == 0 {
			k := all[m.Intn(len(all))]
			v := m.value(k, 2)
			name := m.declare(k, false)
			first, start = name+" := "+v.src+"; ", func(e *env) { e.vars[name] = v.eval(e) }
			w := m.value(k, 0)
			if k != list {
				first += "alike(" + name + ", " + w.src + ") || "
				old := start
				start = func(e *env) { old(e); e.vars["if"] = equal(e.vars[name], w.eval(e)) }
			} else {
				first += "len(" + name + ") > 2 || "
				old := start
				start = func(e *env) { old(e); e.vars["if"] = len(e.vars[name].([]any)) > 2 }
			}
		}
		c := m.value(boolean, 2)
		a, doneA := m.block(1+m.Intn(3), nest-1, m.Intn(6) == 0)
		if m.Intn(12) == 0 && !doneA {
			f := m.end()
			old := a
			a, doneA = stmt{old.src + f.src + "\n", func(e *env) { old.exec(e); f.exec(e) }}, true
		}
		on := func(e *env) bool {
			start(e)
			if first != "" && e.vars["if"].(bool) {
				return true
			}
			return c.eval(e).(bool)
		}
		if m.Intn(2) == 0 {
			out = stmt{"if " + first + c.src + " {\n" + a.src + "}", func(e *env) {
				if on(e) {
					a.exec(e)
				}
			}}
			return
		}
		if m.Intn(3) == 0 {
			d := m.value(boolean, 1)
			b, _ := m.block(1+m.Intn(2), nest-1, m.Intn(6) == 0)
			out = stmt{"if " + first + c.src + " {\n" + a.src + "} else if " + d.src + " {\n" + b.src + "}", func(e *env) {
				if on(e) {
					a.exec(e)
				} else if d.eval(e).(bool) {
					b.exec(e)
				}
			}}
			return
		}
		b, doneB := m.block(1+m.Intn(3), nest-1, m.Intn(6) == 0)
		out, done = stmt{"if " + first + c.src + " {\n" + a.src + "} else {\n" + b.src + "}", func(e *env) {
			if on(e) {
				a.exec(e)
			} else {
				b.exec(e)
			}
		}}, doneA && doneB
	})
	return out, done
}

// choose writes a switch. Its subject is of any width or a text, and is often
// known, or there is none.
func (m *maker) choose(nest int) (stmt, bool) {
	kinds := []*kind{u64, u8, u40, u128, u256, amount, rights, raw, raw, text, label, nil}
	k := kinds[m.Intn(len(kinds))]
	type arm struct {
		values []value
		body   stmt
	}
	var subject value
	src := "switch {\n"
	if k != nil {
		subject = m.value(k, m.Intn(3))
		src = "switch " + subject.src + " {\n"
		if m.Intn(4) == 0 {
			m.scopes = append(m.scopes, nil)
			defer func() { m.scopes = m.scopes[:len(m.scopes)-1] }()
			old, name := subject, m.declare(k, false)
			src = "switch " + name + " := " + old.src + "; " + name + " {\n"
			subject.eval = func(e *env) any { e.vars[name] = old.eval(e); return e.vars[name] }
		}
	}
	name := ""
	if m.Intn(3) == 0 {
		m.labels++
		name = fmt.Sprintf("at%d", m.labels)
		src = name + ":\n" + src
	}
	here := &target{name: name, choice: true}
	m.loops = append(m.loops, here)
	var arms []arm
	seen := map[string]bool{}
	all := true
	for range 1 + m.Intn(4) {
		var a arm
		var list []string
		for range 1 + m.Intn(2) {
			if k == nil {
				v := m.value(boolean, 1)
				if v.fixed {
					v = known(v)
				}
				a.values, list = append(a.values, v), append(list, v.src)
				continue
			}
			v := m.literal(k, 0)
			key := fmt.Sprint(v.eval(nil))
			if k.form == "text" { // a conversion is no constant
				v.src = quote(key)
			}
			if seen[key] {
				continue
			}
			seen[key] = true
			a.values, list = append(a.values, v), append(list, v.src)
		}
		if len(list) == 0 {
			continue
		}
		body, done := m.block(1+m.Intn(2), nest-1, m.Intn(5) == 0)
		if m.Intn(9) == 0 && !done {
			f := m.failure()
			old := body
			body = stmt{old.src + f.src + "\n", func(e *env) { old.exec(e); f.exec(e) }}
		}
		all = all && done
		a.body = body
		arms = append(arms, a)
		src += "case " + strings.Join(list, ", ") + ":\n" + body.src
	}
	var last stmt
	other := m.Intn(3) > 0 || len(arms) == 0
	if other {
		var done bool
		last, done = m.block(1+m.Intn(2), nest-1, m.Intn(5) == 0)
		all = all && done
		src += "default:\n" + last.src
	}
	m.loops = m.loops[:len(m.loops)-1]
	src += "}"
	if name != "" {
		if !strings.Contains(src, "break "+name+"\n") {
			src = strings.TrimPrefix(src, name+":\n")
		}
	}
	all = all && !here.left
	run := func(e *env) {
		var x any
		if k != nil {
			x = subject.eval(e)
		}
		for _, a := range arms {
			for _, v := range a.values {
				if k == nil && v.eval(e).(bool) || k != nil && equal(x, v.eval(e)) {
					a.body.exec(e)
					return
				}
			}
		}
		if other {
			last.exec(e)
		}
	}
	return stmt{src, func(e *env) { turn(name, true, func() { run(e) }) }}, all && other
}

// turn runs a body and reports whether the loop around it goes on. A switch
// passes every continue on.
func turn(name string, choice bool, body func()) (more bool) {
	defer func() {
		if p := recover(); p != nil {
			x, ok := p.(exit)
			if !ok || x.label != "" && x.label != name || choice && x.word == "continue" {
				panic(p)
			}
			more = x.word == "continue"
		}
	}()
	body()
	return true
}

func (m *maker) jump() stmt {
	var ways []exit
	var of []*target
	for i := len(m.loops) - 1; i >= 0; i-- {
		name, choice := m.loops[i].name, m.loops[i].choice
		near := i == len(m.loops)-1
		if near || name != "" {
			at := name
			if near && m.Intn(2) == 0 {
				at = ""
			}
			ways, of = append(ways, exit{"break", at}), append(of, m.loops[i])
			if !choice {
				ways, of = append(ways, exit{"continue", at}), append(of, m.loops[i])
			}
		}
	}
	if len(ways) == 0 {
		return m.log()
	}
	n := m.Intn(len(ways))
	x := ways[n]
	if x.word == "break" {
		of[n].left = true
	}
	return stmt{strings.TrimSpace(x.word + " " + x.label), func(*env) { panic(x) }}
}

func (m *maker) loop(nest int) (out stmt) {
	name := ""
	if m.Intn(3) == 0 {
		m.labels++
		name = fmt.Sprintf("at%d", m.labels)
	}
	form := m.Intn(8)
	m.in(func() {
		body := func() stmt {
			m.loops = append(m.loops, &target{name: name})
			s, _ := m.block(1+m.Intn(3), nest-1, false)
			m.loops = m.loops[:len(m.loops)-1]
			return s
		}
		turns := func(head string, s stmt, all func(*env) []func()) {
			out = stmt{head + " {\n" + s.src + "}", func(e *env) {
				for _, start := range all(e) {
					start()
					if !turn(name, false, func() { tick(e); s.exec(e) }) {
						return
					}
				}
			}}
		}
		count := func(n uint64, set func(uint64)) (list []func()) {
			for i := range n {
				list = append(list, func() { set(i) })
			}
			return list
		}
		switch form {
		case 0, 1:
			n := uint64(m.Intn(4))
			src := fmt.Sprint(n)
			if m.Intn(2) == 0 {
				src = "id[uint64](" + src + ")"
			}
			if m.Intn(3) == 0 {
				turns("for range "+src, body(), func(e *env) []func() { return count(n, func(uint64) {}) })
				return
			}
			i := m.declare(u64, true)
			s := body()
			s.src = "_ = " + i + "\n" + s.src
			turns("for "+i+" := range "+src, s, func(e *env) []func() {
				return count(n, func(k uint64) { e.vars[i] = number(k) })
			})
		case 2:
			from, to, step := uint64(m.Intn(3)), uint64(m.Intn(6)), uint64(1+m.Intn(2))
			i := m.declare(u64, true)
			next := i + "++"
			if step > 1 {
				next = i + " += 2"
			}
			turns(fmt.Sprintf("for %s := id[uint64](%d); %s < %d; %s", i, from, i, to, next), body(), func(e *env) (list []func()) {
				for k := from; k < to; k += step {
					list = append(list, func() { e.vars[i] = number(k) })
				}
				return list
			})
		case 3, 4: // the elements of an array or the bytes of a text
			of := []*kind{three, small, list, raw}[m.Intn(4)]
			xs := m.value(of, 1)
			elem := of.elem
			if of == raw {
				elem = u8
				xs = known(xs) // a text in quotes has no range
			}
			i, v := m.declare(u64, true), m.declare(elem, true)
			s := body()
			s.src = "_, _ = " + i + ", " + v + "\n" + s.src
			turns("for "+i+", "+v+" := range "+xs.src, s, func(e *env) (list []func()) {
				var all []any
				x := xs.eval(e) // once, it can log and change state
				if b, ok := x.(string); ok {
					for _, c := range []byte(b) {
						all = append(all, number(uint64(c)))
					}
				} else {
					all = x.([]any)
				}
				if len(all) > 5 {
					panic(skip{})
				}
				for k, x := range all {
					list = append(list, func() { e.vars[i], e.vars[v] = number(uint64(k)), x })
				}
				return list
			})
		default: // the turns left stand in a variable
			left := m.declare(u64, true)
			c := m.value(boolean, 2)
			s := body()
			n := uint64(m.Intn(4))
			head := fmt.Sprintf("%s := id[uint64](%d)\n", left, n)
			mark := ""
			if name != "" {
				mark = name + ":\n"
			}
			src := head + mark + "for " + left + " > 0 && " + c.src + " {\n" + left + "--\n" + s.src + "}"
			if form == 7 {
				src = head + mark + "for {\nif " + left + " == 0 || !" + c.src + " {\nbreak\n}\n" + left + "--\n" + s.src + "}"
			}
			out = stmt{"{\n" + src + "\n}", func(e *env) {
				e.vars[left] = number(n)
				for e.vars[left].(*big.Int).Sign() > 0 && c.eval(e).(bool) {
					e.vars[left] = new(big.Int).Sub(e.vars[left].(*big.Int), big.NewInt(1))
					if !turn(name, false, func() { tick(e); s.exec(e) }) {
						return
					}
				}
			}}
		}
	})
	if name != "" {
		if !strings.Contains(out.src, "break "+name+"\n") && !strings.Contains(out.src, "continue "+name+"\n") {
			out.src = strings.Replace(out.src, name+":\n", "", 1)
		} else if form < 5 {
			out.src = name + ":\n" + out.src
		}
	}
	return out
}

func (m *maker) routine(name string, in, out []*kind, size int) routine {
	r := routine{name: name, in: in, out: out}
	r.generic = slices.Contains(in, open)
	m.scopes, m.count, m.left, m.results, m.returns, m.loops, m.labels = [][]variable{nil}, 0, 3, out, nil, nil, 0
	var params, results []string
	for _, p := range in {
		params = append(params, m.declare(p, false)+" "+p.name)
	}
	named := !slices.Contains(out, open) && len(out) > 0 && m.Intn(3) == 0
	for _, k := range out {
		if named {
			n := m.declare(k, false)
			r.names = append(r.names, n)
			results = append(results, n+" "+k.name)
		} else {
			results = append(results, k.name)
		}
	}
	m.returns = r.names
	head := "func " + name
	if r.generic {
		head += "[T " + []string{"any", "comparable"}[m.Intn(2)] + "]"
	}
	head += "(" + strings.Join(params, ", ") + ") (" + strings.Join(results, ", ") + ")"
	body, done := m.rest(size, 2, false)
	if !done && len(out) > 0 {
		s := m.leave()
		if m.Intn(30) == 0 {
			s = m.end()
		}
		body = lines([]stmt{{strings.TrimSuffix(body.src, "\n"), body.exec}, s})
	}
	r.body = stmt{head + " {\n" + body.src + "}\n", body.exec}
	return r
}

// formsProgram is like program.
func formsProgram(seed int64) (string, []call) {
	m := &maker{gen: &gen{Rand: rand.New(rand.NewSource(seed))}, reads: true}
	m.lists = m.Intn(10) == 0
	src := formsHead + moreHead + laterHead + "//tealgo:bare create NoOp\n//tealgo:bare call NoOp\nfunc Idle() {}\n\n"
	for i := range 4 {
		var in, out []*kind
		for range m.Intn(4) {
			in = append(in, all[m.Intn(len(all))])
		}
		for range []int{0, 1, 1, 1, 2}[m.Intn(5)] {
			out = append(out, all[m.Intn(len(all))])
		}
		if i == 2 { // one with a type parameter
			in = append(in, open)
			if out = []*kind{open}; m.Intn(3) == 0 {
				out = []*kind{u64}
			}
		}
		r := m.routine(fmt.Sprintf("f%d", i), in, out, 1+m.Intn(4))
		src += r.body.src + "\n"
		m.routines = append(m.routines, r)
	}
	run := m.routine("Run", []*kind{u64, u64, boolean}, []*kind{u64, boolean}, 3+m.Intn(4))
	if seed%4 == 0 { // enough methods for the cheaper lookups
		for i := range 20 {
			src += fmt.Sprintf("//tealgo:method\nfunc M%d(n uint64) uint64 { return checkBelow(n, %d) }\n\n", i, i)
		}
	}
	src += "//tealgo:method\n" + strings.Replace(run.body.src, " {\n", " {\ntotal, note = 0, \"\"\ndelete(seats, 0)\ndelete(seats, 1)\ndelete(seats, 2)\n", 1) + "\n//tealgo:clear\nfunc Clear() bool { return true }\n"
	if len(src) > 11_000 {
		return "", nil // it can take more than four pages without the optimizer
	}
	var calls []call
	for i := range 6 {
		a, b, on := uint64(i), m.Uint64()>>m.Intn(64), i%2 == 1
		c := call{Args: []string{hex.EncodeToString([]byte(word(a))), hex.EncodeToString([]byte(word(b))), hex.EncodeToString([]byte(boolean.encode(on)))}}
		var logs []string
		over := false
		func() {
			defer func() {
				if p := recover(); p != nil {
					switch p.(type) {
					case trap:
						c.Trap = true
					case reject:
						c.Reject = true
					case skip:
						over = true
					default:
						panic(p)
					}
					logs = nil
				}
			}()
			e := &env{map[string]any{"total": new(big.Int), "note": "", "steps": 0}, &logs}
			out := run.run([]any{number(a), number(b), on}, e)
			logs = append(logs, "\x15\x1f\x7c\x75"+u64.encode(out[0])+boolean.encode(out[1]))
		}()
		size := 0
		for _, l := range logs {
			size += len(l)
			c.Logs = append(c.Logs, hex.EncodeToString([]byte(l)))
		}
		if over || len(logs) > 32 || size > 1024 {
			return "", nil
		}
		calls = append(calls, c)
	}
	return src, calls
}
