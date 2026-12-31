package front

import (
	"slices"
	"strconv"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// This file has what the sender of a transaction can do to a test. The sender
// chooses the arguments of the signature, all fields and the whole group, and has
// seen every earlier signature. A risky field is checked in two ways only:
//
//   - By a test that is computed from this field and from known values, see chosen.
//   - By a signature over txn.TxID, which stands for all fields, with a known key.
//
// A value of the sender is known if it is equal to a known one, or if its hash is,
// see agree. So the source has fixed it, on every way that asks for this. Nothing
// else counts, also where a longer argument would show that it is safe: neither
// the parts of a hashed value nor what a key signs besides txn.TxID. The way out
// for such a program is allow=.

// everything stands for all risks. The ID of a transaction holds all its fields.
var everything = uint(1)<<len(risks) - 1

// paced is the risk of the place in the group for reads at a fixed distance from
// it. Such a member serves one transaction only, see decisions.
var paced = repeats << 1

// secured maps a check of a signature to the places of the key and of what it is
// for. The data comes first. Proofs that are no consent of a holder are not here.
var secured = map[string][]int{"ed25519verify": {2}, "ed25519verify_bare": {2}, "falcon_verify": {2}, "mldsa_verify": {2, 3}, "ecdsa_verify": {3, 4}}

// digests are the hashes that fix what they are of, with their lengths. The sums of
// sumhash512 and the hashes for proofs, mimc and poseidon2, are not here.
var digests = map[string]uint64{"sha256": 32, "keccak256": 32, "sha512_256": 32, "sha3_256": 32, "sha512": 64}

// strong is the least number of bytes of a hash that nobody finds by trying.
const strong = 16

// grouped are the fields of global that the sender chooses with the group.
var grouped = map[string]bool{"GroupID": true, "GroupSize": true, "OpcodeBudget": true}

// given reports an operation whose result does not follow from its operands.
func given(op string) bool {
	return op == "any" || op == ir.OpCall || op == "global" || op == "block" ||
		slices.ContainsFunc([]string{"arg", "txn", "gtxn", "load", "gload", "gaid"}, func(s string) bool { return strings.HasPrefix(op, s) })
}

// judge answers questions about terms at one place of a path.
type judge struct {
	fixed  map[*term]bool // the known values of the sender
	signed bool           // a known key has signed the transaction
	known  map[*term]*term
}

func (p *route) judge() *judge { return &judge{p.fixed, p.signed, map[*term]*term{}} }

// moreThanOne stands for more than one value of the sender.
var moreThanOne = &term{op: "several"}

// chosen returns the only value of the sender that t is computed from, nil if
// there is none and t is known, or moreThanOne.
func (j *judge) chosen(t *term) *term {
	if !t.open || j.fixed[t] {
		return nil
	}
	of, done := j.known[t]
	if done {
		return of
	} else if given(t.op) && (t.op != "any" || len(t.args) == 0) {
		return t
	}
	for _, a := range t.args {
		if c := j.chosen(a); of == nil {
			of = c
		} else if c != nil && c != of {
			of = moreThanOne
		}
	}
	j.known[t] = of
	return of
}

// isID reports the ID of the transaction.
func (t *term) isID() bool { return t.op == "txn" && t.risks&everything == everything }

// own returns the risks of a field that is known or tested itself. Of the ID only
// a signature counts, a test of it says little about the fields.
func (t *term) own() uint {
	if (t.op == "txn" || strings.HasPrefix(t.op, "gtxn")) && !t.isID() {
		return t.risks
	}
	return 0
}

// counts returns the risks that a test on t settles if it fails, and those that
// it settles if it holds. They differ for openRepeats only.
func (j *judge) counts(t *term) (ways [2]uint) {
	if t.risks&repeats != 0 {
		if ways = ends(t); ways == [2]uint{} && !t.argued {
			ways = [2]uint{repeats, repeats}
		}
	}
	if of := j.chosen(t); of != nil {
		for i := range ways {
			ways[i] |= of.own() & t.risks &^ repeats
		}
	}
	return ways
}

// learn notes what follows from the answer yes to t.
func (j *judge) learn(t *term) {
	if keys := secured[t.op]; keys != nil && t.args[0].isID() {
		j.signed = j.signed || !slices.ContainsFunc(keys, func(k int) bool { return j.chosen(t.args[k]) != nil })
	}
	if t.op != "==" {
		return
	}
	for i, a := range t.args {
		if other := t.args[1-i]; j.chosen(other) == nil {
			// Only a hash that the source has: with a chain of them the sender
			// could take one of its values for the next one.
			j.agree(a, !other.open)
		} else if other.op == "bmodexp" && other.args[1].word != nil && other.args[1].word.Data == "\x01\x00\x01" && j.chosen(other.args[2]) == nil && padded(a) {
			j.signed = true
		}
	}
}

// agree notes that t is known, and the value that it is the number or, with
// opens, the hash of. Joined values stay open: their borders can move.
func (j *judge) agree(t *term, opens bool) {
	if !t.open || t.op == "concat" {
		return
	}
	j.fixed[t] = true
	switch {
	case t.op == "itob":
		j.agree(t.args[0], opens)
	case t.op == "ecdsa_pk_recover" && t.args[0].isID():
		j.signed = true
	case opens && t.width >= strong:
		j.agree(t.hash.args[0], false)
	}
}

// padded reports the encoding of the ID that VerifyRSA1024 and larger ones compare:
// 0x01, bytes of ones, a header and a hash, which are as long as the key.
func padded(t *term) bool {
	if t.op != "concat" || len(t.args[1].args) == 0 || !t.args[1].args[0].isID() {
		return false
	}
	hash, text := rsaHash[t.args[1].op], t.args[0].text()
	ones, ok := strings.CutPrefix(text, "\x01")
	ones, end := strings.CutSuffix(ones, hash.header)
	return ok && end && hash.size > 0 && strings.Trim(ones, "\xff") == "" && len(text)+hash.size >= 127
}

// text returns the bytes of a constant in the forms of that encoding.
func (t *term) text() string {
	switch {
	case t.word != nil:
		return t.word.Data
	case t.op == "concat":
		return t.args[0].text() + t.args[1].text()
	case t.op == "b~" && t.args[0].op == "bzero" && t.args[0].args[0].word != nil:
		return strings.Repeat("\xff", int(min(t.args[0].args[0].word.Word, avm.MaxValue)))
	}
	return "?"
}

// prove notes the tests with the answer yes and what follows from all of them.
// What comes later, such as the hash of a key, can settle more of what was before.
func (p *route) prove(facts map[*term]bool) {
	p.facts, p.fixed, p.signed = facts, map[*term]bool{}, false
	for {
		before := len(p.fixed)
		j := p.judge()
		for t := range facts {
			j.learn(t)
		}
		if p.signed = j.signed; len(p.fixed) == before {
			return
		}
	}
}

// settled returns the risks that all answers on the path to an approval settle.
func (p *route) settled() (risks uint) {
	if p.signed {
		return everything | repeats | paced
	}
	for t := range p.fixed {
		risks |= t.own()
	}
	return risks
}

// joined returns a term for one of two values. If the sender has chosen the way,
// this chooses the value too, such as a limit that grows with each turn of a loop.
// Otherwise the program has one way only, and each run gives the same value.
func (x *explorer) joined(name string, a, b *route, s, t *term) *term {
	risks, one, two := s.risks&t.risks, a.judge().chosen(s), b.judge().chosen(t)
	if one == nil || one == two {
		one, two = two, nil
	}
	of := []*term{}
	switch {
	case a.steered || b.steered || two != nil || one != nil && (one.op == "any" || one.op == moreThanOne.op):
		of, name = nil, name+" free"
	case one != nil:
		of = append(of, one)
	}
	v := x.make("any", name, risks, true, of...)
	v.open = of == nil || len(of) > 0
	return v
}

// measure notes the length of a hash or of a piece of it from a fixed place, and
// which hash it is.
func (t *term) measure(in *ir.Instr) {
	if n := digests[t.op]; n > 0 {
		t.width, t.hash = n, t
	}
	if len(t.args) == 0 || t.args[0].hash == nil {
		return
	}
	var at []uint64 // the two numbers of the instruction
	for _, s := range in.Imm {
		n, _ := strconv.ParseUint(s, 10, 64)
		at = append(at, n)
	}
	for _, a := range t.args[1:] {
		if a.word == nil {
			return
		}
		at = append(at, a.word.Word)
	}
	whole := t.args[0].width
	switch t.op {
	case "extract", "extract3":
		if at[1] += at[0]; at[1] == at[0] && t.op == "extract" { // no bytes are all that follow
			at[1] = whole
		}
	case "substring", "substring3":
	default:
		return
	}
	if at[0] < at[1] && at[1] <= whole {
		t.width, t.hash = at[1]-at[0], t.args[0].hash
	}
}
