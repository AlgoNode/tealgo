// Command shapes writes contracts that take values of random nested types apart
// and build them again, together with a description of each type. It also writes
// contracts that call a method with a random signature.
package main

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type node struct {
	Kind string // bool, uint, address, bytes, string, array, list, record
	N    int    // bits or length
	Of   []*node
	Wire string
	name string // source spelling
	size int    // smallest encoding
}

// step is a record field, or the first or second index argument.
type step struct{ Field, Index int }

type generator struct {
	*rand.Rand
	source strings.Builder
	copies map[string]string // function that rebuilds a compound type
	wide   bool              // use all number types
}

func (g *generator) node(depth int) *node {
	switch n := g.Intn(10); {
	case depth == 0 || n < 3:
		return g.scalar()
	case n < 6:
		of := g.node(depth - 1)
		if of.Wire == "byte" && g.Intn(2) == 0 {
			return &node{Kind: "bytes", Wire: "byte[]", name: "bytes", size: 2}
		}
		if n == 5 && of.Wire != "byte" {
			return &node{Kind: "list", Of: []*node{of}, Wire: of.Wire + "[]", name: "[]" + of.name, size: 2}
		}
		length := 1 + g.Intn(5)
		if of.Kind == "bool" {
			length = 1 + g.Intn(20)
		}
		size := of.size * length
		if of.dynamic() {
			size += 2 * length
		}
		return &node{Kind: "array", N: length, Of: []*node{of}, Wire: fmt.Sprintf("%s[%d]", of.Wire, length), name: fmt.Sprintf("[%d]%s", length, of.name), size: size}
	}
	r := &node{Kind: "record", name: fmt.Sprintf("R%d", g.Intn(1<<30))}
	var wires []string
	body := ""
	for i := range 1 + g.Intn(5) {
		f := g.node(depth - 1)
		if g.Intn(4) == 0 {
			f = &node{Kind: "bool", Wire: "bool", name: "bool", size: 1}
		}
		r.Of, wires = append(r.Of, f), append(wires, f.Wire)
		r.size += f.size
		if f.dynamic() {
			r.size += 2
		}
		body += fmt.Sprintf("\tF%d %s\n", i, f.name)
	}
	r.Wire = "(" + strings.Join(wires, ",") + ")"
	fmt.Fprintf(&g.source, "type %s struct {\n%s}\n\n", r.name, body)
	return r
}

func (g *generator) scalar() *node {
	name := []string{"bool", "address", "bytes", "string", "byte", "uint8", "uint16", "uint32", "uint64", "uint128", "uint256", "uint512"}[g.Intn(12)]
	if g.wide && strings.HasPrefix(name, "uint") {
		bits := 8 + 8*g.Intn(64)
		if g.Intn(3) == 0 { // odd sizes below a word have their own code
			bits = []int{24, 40, 48, 56}[g.Intn(4)]
		}
		name = fmt.Sprintf("uint%d", bits)
		if g.Intn(3) == 0 {
			name = fmt.Sprintf("ufixed%sx%d", name[4:], 1+g.Intn(160))
		}
	}
	n := &node{Kind: name, Wire: name, name: name}
	switch name {
	case "bool":
		n.size = 1
	case "address":
		n.size = 32
	case "bytes":
		n.size, n.Wire = 2, "byte[]"
	case "string":
		n.size = 2
	case "byte":
		n.Kind, n.N, n.size = "uint", 8, 1
	default:
		fmt.Sscanf(strings.TrimPrefix(strings.TrimPrefix(name, "uint"), "ufixed"), "%d", &n.N)
		n.Kind, n.size = "uint", n.N/8
	}
	return n
}

func (n *node) dynamic() bool {
	switch n.Kind {
	case "bytes", "string", "list":
		return true
	case "array", "record":
		for _, m := range n.Of {
			if m.dynamic() {
				return true
			}
		}
	}
	return false
}

// rebuild returns an expression for the same value made from its parts.
func (g *generator) rebuild(n *node, x string) string {
	switch n.Kind {
	case "bool":
		return "!(!" + x + ")"
	case "bytes":
		return "Extract(" + x + ", 0, Len(" + x + "))"
	case "uint":
		if strings.HasPrefix(n.name, "ufixed") {
			return "FromScaled[" + n.name + "](Scaled(" + x + "))"
		}
		if n.N > 64 {
			return "Narrow[" + n.name + "](Big(" + x + "))"
		}
		return x
	case "address", "string":
		return x
	}
	f := g.copies[n.name]
	if f == "" {
		body := ""
		switch {
		case n.Kind == "record":
			var parts []string
			for i, m := range n.Of {
				parts = append(parts, fmt.Sprintf("F%d: %s", i, g.rebuild(m, fmt.Sprintf("x.F%d", i))))
			}
			body = "\treturn " + n.name + "{" + strings.Join(parts, ", ") + "}\n"
		case n.Kind == "array" && n.N < 4:
			var parts []string
			for i := range n.N {
				parts = append(parts, g.rebuild(n.Of[0], fmt.Sprintf("x[%d]", i)))
			}
			body = "\treturn " + n.name + "{" + strings.Join(parts, ", ") + "}\n"
		case n.Kind == "array":
			body = "\tfor i, v := range x {\n\t\tx[i] = " + g.rebuild(n.Of[0], "v") + "\n\t}\n\treturn x\n"
		default:
			body = "\tfor i := range 40 {\n\t\tif i >= Len(x) {\n\t\t\tbreak\n\t\t}\n\t\tx[i] = " + g.rebuild(n.Of[0], "x[i]") + "\n\t}\n\treturn x\n"
		}
		f = fmt.Sprintf("copy%d", len(g.copies))
		g.copies[n.name] = f
		fmt.Fprintf(&g.source, "func %s(x %s) %s {\n%s}\n\n", f, n.name, n.name, body)
	}
	return f + "(" + x + ")"
}

func (g *generator) path(n *node) (steps []step, text string) {
	index := 0
	for n.Kind == "array" || n.Kind == "list" || n.Kind == "record" {
		if len(steps) > 0 && g.Intn(4) == 0 {
			break
		}
		if n.Kind == "record" {
			f := g.Intn(len(n.Of))
			steps, text, n = append(steps, step{f, 0}), fmt.Sprintf("%s.F%d", text, f), n.Of[f]
			continue
		}
		steps, text, n = append(steps, step{0, 1 + index%2}), text+"["+[]string{"i", "j"}[index%2]+"]", n.Of[0]
		index++
	}
	return steps, text
}

// caller writes one contract that passes its arguments on to a remote method.
// A nil node stands for a reference or a transaction, whose kind is in names.
func (g *generator) caller(base string) error {
	var plan struct {
		Args    []*node
		Names   []string
		Results []*node
	}
	special := map[string]string{"account": "who", "asset": "coin", "application": "id",
		"pay":   "itxn.Payment{Receiver: who, Amount: 7, Fee: 0}",
		"axfer": "itxn.AssetTransfer{Asset: coin, Receiver: who, Amount: 0, Fee: 0}",
		"txn":   "itxn.Payment{Receiver: who, Amount: 8, Fee: 0}"}
	kinds := []string{"account", "asset", "application", "pay", "axfer", "txn"}
	small := func(room *int) *node {
		for {
			if n := g.node(2); n.size <= max(64, *room) {
				*room -= n.size
				return n
			}
		}
	}
	var want, own, give []string
	room, references := 300, 0
	for i := range g.Intn(21) {
		x := fmt.Sprintf("a%d", i)
		if g.Intn(4) == 0 && references < 6 {
			kind := kinds[g.Intn(len(kinds))]
			references++
			plan.Args, plan.Names = append(plan.Args, nil), append(plan.Names, kind)
			want, give = append(want, x+" "+kind), append(give, special[kind])
			continue
		}
		n := small(&room)
		plan.Args, plan.Names = append(plan.Args, n), append(plan.Names, n.Wire)
		want, own, give = append(want, x+" "+n.name), append(own, x+" "+n.name), append(give, x)
	}
	var results []string
	room = 200
	for range g.Intn(4) {
		n := small(&room)
		plan.Results, results = append(plan.Results, n), append(results, n.name)
	}
	out, back := "", ""
	if len(results) > 0 {
		out, back = " ("+strings.Join(results, ", ")+")", "return "
	}
	src := "//tealgo:app extra=3\npackage call\n\n//tealgo:bare create NoOp\n//tealgo:bare call NoOp\nfunc Idle() {}\n\n" + g.source.String() +
		"type Remote interface {\n\tProbe(" + strings.Join(want, ", ") + ")" + out + "\n}\n\n" +
		"//tealgo:method\nfunc Forward(" + strings.Join(append([]string{"id uint64", "answer bytes", "who address", "coin uint64"}, own...), ", ") + ")" + out +
		" {\n\t" + back + "Remote{ApplicationID: id, Note: answer, Fee: 0}.Probe(" + strings.Join(give, ", ") + ")\n}\n\n//tealgo:clear\nfunc Clear() bool { return true }\n"
	data, err := json.Marshal(plan)
	if err == nil {
		err = os.WriteFile(base+".json", data, 0o644)
	}
	if err == nil {
		err = os.WriteFile(base+".go", []byte(src), 0o644)
	}
	return err
}

func main() {
	check := func(err error) {
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	count, err := strconv.Atoi(os.Args[3])
	check(err)
	for seed := range int64(count) {
		g := &generator{Rand: rand.New(rand.NewSource(seed)), copies: map[string]string{}}
		check(g.caller(filepath.Join(os.Args[1], fmt.Sprintf("call%04d", seed))))
	}
	count, err = strconv.Atoi(os.Args[2])
	check(err)
	wide := count / 3 // more programs, with all number types
	for seed := int64(1); count > -wide; seed++ {
		g := &generator{Rand: rand.New(rand.NewSource(seed)), copies: map[string]string{}, wide: count <= 0}
		n := g.node(3)
		if len(n.Of) == 0 || n.size > 300 {
			continue
		}
		count--
		out := struct {
			Type  *node
			Paths [][]step
		}{Type: n}
		copied := g.rebuild(n, "x")
		s := &g.source
		fmt.Fprintf(s, "//tealgo:method\nfunc Copied(x %s) %s {\n\treturn %s\n}\n\n", n.name, n.name, copied)
		fmt.Fprintf(s, "//tealgo:method\nfunc Several(x %s, on bool) (%s, bool, bool, %s) {\n\treturn %s, on, !on, Decode[%s](Encode(x))\n}\n\n", n.name, n.name, n.name, copied, n.name)
		for i := range 3 {
			steps, text := g.path(n)
			out.Paths = append(out.Paths, steps)
			fmt.Fprintf(s, "//tealgo:method\nfunc Swap%d(x %s, y %s, i uint64, j uint64) %s {\n\told := x\n\tx%s = y%s\n\tAssert(Encode(old) == txn.ApplicationArgs[1])\n\treturn x\n}\n\n", i, n.name, n.name, n.name, text, text)
		}
		name := "shape"
		if g.wide {
			name = "shapewide" // sorts behind the others
		}
		src := "//tealgo:app extra=3\npackage shape\n\n//tealgo:bare create NoOp\n//tealgo:bare call NoOp\nfunc Idle() {}\n\n" + s.String() + "//tealgo:clear\nfunc Clear() bool { return true }\n"
		base := filepath.Join(os.Args[1], fmt.Sprintf("%s%04d", name, seed))
		check(os.WriteFile(base+".go", []byte(src), 0o644))
		data, err := json.Marshal(out)
		check(err)
		check(os.WriteFile(base+".json", data, 0o644))
	}
}
