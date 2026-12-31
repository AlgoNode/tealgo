package resource

import (
	"maps"
	"slices"

	"github.com/AlgoNode/tealgo/compiler/avm"
)

// finish adds up the longest path through all nodes, for each quantity on its
// own, once their states have settled.
func (r *routine) finish(start int) *passed {
	p := &passed{usage: usage{slots: map[string]bool{}, uses: map[use]bool{}}}
	// A node before the first one lets a loop begin right at the start.
	all := []int{-1}
	r.nodes[-1] = &node{to: []int{start}}
	for _, at := range slices.Sorted(maps.Keys(r.nodes)) {
		n := r.nodes[at]
		if at < 0 {
			continue
		}
		all = append(all, at)
		p.include(&n.usage)
		if n.leaves != nil {
			if p.exit == nil {
				p.exit = n.leaves
				continue
			}
			for i, v := range n.leaves.stack {
				p.exit.stack[i] = join(p.exit.stack[i], v, false)
			}
			for i, v := range n.leaves.slots {
				p.exit.slots[i] = join(p.exit.slots[i], v, false)
			}
			p.exit.meet(n.leaves, false)
		}
	}
	for i := range p.sums {
		sum := &p.sums[i]
		sum.out = -1
		arrive, why := r.arrivals(i, all, -1)
		sum.why = why
		for _, at := range all {
			from, ok := arrive[at]
			if !ok {
				continue
			}
			here := total{out: from}
			here.add(r.nodes[at].sums[i])
			sum.peak = max(sum.peak, here.peak)
			if sum.why == nil {
				sum.why = here.why
			}
			if r.nodes[at].leaves != nil {
				sum.out = max(sum.out, here.out)
			}
		}
	}
	return p
}

// arrivals returns the most of one quantity on any path from the start of
// entry to the start of each reachable node. It ignores jumps back to entry.
func (r *routine) arrivals(which int, nodes []int, entry int) (map[int]int64, *Unknown) {
	out := map[int]int64{entry: 0}
	var unknown *Unknown
	among := map[int]bool{}
	for _, at := range nodes {
		among[at] = true
	}
	next := func(at int) []int {
		return slices.DeleteFunc(slices.Clone(r.nodes[at].to), func(to int) bool { return to == entry || !among[to] })
	}
	for _, part := range components(nodes, next) {
		if len(part) > 1 || slices.Contains(next(part[0]), part[0]) {
			var heads []int
			before := int64(0)
			for _, at := range part {
				if from, ok := out[at]; ok {
					heads, before = append(heads, at), max(before, from)
				}
			}
			if len(heads) == 0 {
				continue
			}
			head := heads[0]
			inside, why := r.arrivals(which, part, head)
			if unknown == nil {
				unknown = why
			}
			// The most that one turn adds, from the head back to it.
			turn, busy := int64(0), false
			for _, at := range part {
				sum := r.nodes[at].sums[which]
				busy = busy || sum.peak > 0
				if from, ok := inside[at]; ok && sum.out >= 0 && slices.Contains(r.nodes[at].to, head) {
					turn = max(turn, from+sum.out)
				}
			}
			if turns := r.nodes[head].most(part); busy && len(heads) > 1 || turn > 0 && (turns == 0 || turns == avm.Unbounded) {
				if unknown == nil {
					unknown = &Unknown{Reason: "a loop without a known bound", At: r.where(head)}
				}
			} else {
				// The last visit of a head that tests whether to go on ends there.
				rest := turns
				if to := r.nodes[head].to; turns > 0 && len(to) == 2 && slices.Contains(part, to[0]) != slices.Contains(part, to[1]) {
					rest--
				}
				for at, more := range inside {
					if out[at] = sum(sum(before, product(rest, turn)), more); at == head {
						out[at] = sum(before, product(turns, turn))
					}
				}
			}
		}
		for _, at := range part {
			from, ok := out[at]
			if n := r.nodes[at]; ok && n.sums[which].out >= 0 {
				for _, to := range next(at) {
					if !slices.Contains(part, to) {
						out[to] = max(out[to], sum(from, n.sums[which].out))
					}
				}
			}
		}
	}
	return out, unknown
}

// most bounds the turns of a loop by what the compiler says, and by the word
// that counts them down if it does.
func (n *node) most(loop []int) uint64 {
	if !n.falls || n.turns == 0 {
		return n.turns
	}
	turns, known := uint64(1), false // the caller takes zero for unknown
	for from, high := range n.starts {
		if !slices.Contains(loop, from) {
			turns, known = max(turns, high), true
		}
	}
	if !known {
		return n.turns
	}
	return min(n.turns, turns)
}

// components splits a graph into the largest parts in which every node can
// reach every other, each before the parts that it leads to.
func components(nodes []int, next func(int) []int) [][]int {
	var parts [][]int
	var stack []int
	index, low, on := map[int]int{}, map[int]int{}, map[int]bool{}
	var visit func(at int)
	visit = func(at int) {
		index[at] = len(index) + 1
		low[at] = index[at]
		stack, on[at] = append(stack, at), true
		for _, to := range next(at) {
			if index[to] == 0 {
				visit(to)
				low[at] = min(low[at], low[to])
			} else if on[to] {
				low[at] = min(low[at], index[to])
			}
		}
		if low[at] == index[at] {
			cut := slices.Index(stack, at)
			part := slices.Clone(stack[cut:])
			for _, x := range part {
				on[x] = false
			}
			stack = stack[:cut]
			slices.Sort(part)
			parts = append(parts, part)
		}
	}
	for _, at := range nodes {
		if index[at] == 0 {
			visit(at)
		}
	}
	slices.Reverse(parts)
	return parts
}
