package compiler

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

// builderState is what one real run of the builder looks like.
type builderState struct {
	members, view int // zero members mean that no group is open
	fee           bool
	set           [3]bool
}

// node is a builder step, or a branch or loop around other nodes.
type node struct {
	text      string
	n         int // operand of a step, turns of a loop or a negative form
	yes, no   []node
	step      func(s *builderState, n int) bool // false if the step is not legal
	loop, end string
}

var builderSteps = []node{
	{text: "InnerBegin(pay)", step: func(s *builderState, _ int) bool {
		ok := s.members == 0
		*s = builderState{members: 1}
		return ok
	}},
	{text: "InnerNext(pay)", step: func(s *builderState, _ int) bool {
		ok := s.members > 0 && s.fee
		*s = builderState{members: s.members + 1}
		return ok
	}},
	{text: "InnerFee(0)", step: func(s *builderState, _ int) bool {
		ok := s.members > 0 && !s.fee
		s.fee = true
		return ok
	}},
	{text: "InnerSet(%s, 1)", step: func(s *builderState, n int) bool {
		ok := s.members > 0 && !s.set[n]
		s.set[n] = true
		return ok
	}},
	{text: "InnerSubmit()", step: func(s *builderState, _ int) bool {
		ok := s.members > 0 && s.fee
		*s = builderState{view: s.members}
		return ok
	}},
	{text: "_ = InnerField(%d, Fee)", step: func(s *builderState, n int) bool { return s.members == 0 && n < s.view }},
	{text: "send()", step: func(s *builderState, _ int) bool { ok := s.members == 0; s.view = 0; return ok }},
}

// openLoops end at run time. Only a break ends the first.
var openLoops = []string{"for", "for on", "for i := 0; i < x; i ++", "for range x", "for x < 3"}

// grow writes statements that are mostly legal after s, as if every branch
// were taken and every loop ran once.
func grow(r *rand.Rand, s *builderState, depth int, inLoop bool) (list []node) {
	for range 1 + r.Intn(4) {
		kind := r.Intn(10)
		switch {
		case kind < 3 && depth > 0:
			before := *s
			b := node{text: "if on", yes: grow(r, s, depth-1, inLoop)}
			if inLoop && r.Intn(3) == 0 {
				b.end = []string{"break", "continue"}[r.Intn(2)]
				*s = before
			} else if r.Intn(2) == 0 {
				b.no = grow(r, &before, depth-1, inLoop)
			}
			list = append(list, b)
		case kind < 5 && depth > 0:
			b := node{loop: fmt.Sprintf("i%d", r.Int()), n: r.Intn(4), yes: grow(r, s, depth-1, true)}
			if r.Intn(2) == 0 {
				if b.n = -1 - r.Intn(len(openLoops)); b.n == -1 {
					b.yes = append(b.yes, node{text: "if on", end: "break"})
				}
			}
			list = append(list, b)
		default:
			for {
				b, next := builderSteps[r.Intn(len(builderSteps))], *s
				if b.n = r.Intn(3); b.step(&next, b.n) || r.Intn(200) == 0 {
					*s, list = next, append(list, b)
					break
				}
			}
		}
	}
	return list
}

func source(list []node, out *strings.Builder) {
	for _, b := range list {
		switch {
		case b.step != nil && strings.Contains(b.text, "%s"):
			fmt.Fprintf(out, b.text+"\n", []string{"Amount", "VoteFirst", "VoteLast"}[b.n])
		case b.step != nil && strings.Contains(b.text, "%d"):
			fmt.Fprintf(out, b.text+"\n", b.n)
		case b.step != nil:
			out.WriteString(b.text + "\n")
		default:
			if b.loop != "" && b.n < 0 {
				out.WriteString(strings.ReplaceAll(openLoops[-1-b.n], "i ", b.loop+" ") + " {\n")
			} else if b.loop != "" {
				fmt.Fprintf(out, "for %s := range %d {\n_ = %s\n", b.loop, b.n, b.loop)
			} else {
				out.WriteString(b.text + " {\n")
			}
			source(b.yes, out)
			out.WriteString(b.end + "\n}")
			if b.no != nil {
				out.WriteString(" else {\n")
				source(b.no, out)
				out.WriteString("}")
			}
			out.WriteString("\n")
		}
	}
}

// walk runs one random path. It returns the illegal step, if any, and how the
// path left the list.
func walk(r *rand.Rand, list []node, s *builderState) (bad, left string) {
	for _, b := range list {
		switch {
		case b.step != nil:
			if !b.step(s, b.n) {
				return b.text, ""
			}
		case b.loop != "":
			turns := b.n
			if turns == -1 {
				turns = 1000 // it breaks before
			} else if turns < 0 {
				turns = r.Intn(4)
			}
			for range turns {
				bad, left := walk(r, b.yes, s)
				if bad != "" {
					return bad, ""
				}
				if left == "break" {
					break
				}
			}
		default:
			arm, end := b.no, ""
			if r.Intn(2) == 0 {
				arm, end = b.yes, b.end
			}
			bad, left := walk(r, arm, s)
			if left == "" {
				left = end
			}
			if bad != "" || left != "" {
				return bad, left
			}
		}
	}
	return "", ""
}

// No path through an accepted program may take an illegal step. The model
// runs loops and branches for real and shares nothing with the compiler.
func TestInnerFlow(t *testing.T) {
	r := rand.New(rand.NewSource(60))
	accepted, strict := 0, 0
	const programs = 4000
	for i := range programs {
		s := builderState{}
		list := grow(r, &s, 3, false)
		for _, b := range []node{builderSteps[2], builderSteps[4]} { // finish what is open
			if next := s; b.step(&next, 0) {
				s, list = next, append(list, b)
			}
		}
		var out strings.Builder
		source(list, &out)
		_, err := Build("flow.go", []byte(head+"func send() {\nInnerBegin(pay)\nInnerFee(0)\nInnerSubmit()\n}\n//tealgo:method\nfunc Run(on bool, x uint64) {\n"+out.String()+"}\n"+tail))
		if err != nil && !strings.Contains(err.Error(), ": E_INNER: ") {
			t.Fatalf("%d: %v\n%s", i, err, out.String())
		}
		illegal := ""
		for range 100 {
			s := builderState{}
			if illegal, _ = walk(r, list, &s); illegal == "" && s.members > 0 {
				illegal = "open at the end"
			}
			if illegal != "" {
				break
			}
		}
		if err == nil {
			accepted++
			if illegal != "" {
				t.Fatalf("%d: accepted, but %s is illegal\n%s", i, illegal, out.String())
			}
		} else if illegal == "" {
			strict++
		}
	}
	t.Logf("%d programs, %d accepted, %d refused without an illegal path", programs, accepted, strict)
	if accepted < programs/10 {
		t.Fatal("too few accepted programs")
	}
}
