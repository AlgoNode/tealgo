package avm

import (
	"crypto/sha256"
	_ "embed"
	"fmt"
	"maps"
	"slices"
	"sync"
)

// Tables of the pinned node, made by gen.
var (
	//go:embed v13.tsv
	table13 string
	//go:embed v14.tsv
	table14 string
)

// Target is a program version with its instructions, prices and limits. An
// instruction that two targets share takes the same operands and has the same
// encoding in both, except for falcon_verify, whose only key size AVM 13 does
// not write down.
type Target struct {
	Version int
	Profile string // consensus parameters of the pinned node that run it
	Table   string // SHA-256 of its generated table
	Ops     map[string]*Op
	Limited bool // some operands have a limit that newer versions do not have
	byCode  map[string]*Op
}

// V14 is the default target. V13 is for the current
// consensus version of the pinned node.
var V14 = target(14, "ConsensusFuture", table14)

// V13 reads its table only when a build asks for it.
var V13 = sync.OnceValue(func() *Target {
	t := target(13, "ConsensusV43", table13)
	t.Ops["falcon_verify"].implied = "FalconDet1024"
	return t
})

// MainNet is the newest version that MainNet and TestNet accept.
const MainNet = 13

// Versions lists the program versions that For knows.
var Versions = []int{13, 14}

// For returns the target of a program version, or nil.
func For(version int) *Target {
	switch version {
	case 13:
		return V13()
	case 14:
		return V14
	}
	return nil
}

func target(version int, profile, table string) *Target {
	t := &Target{Version: version, Profile: profile, Table: fmt.Sprintf("%x", sha256.Sum256([]byte(table))), Ops: load(table), byCode: map[string]*Op{}}
	for _, op := range t.Ops {
		t.byCode[op.Code] = op
		t.Limited = t.Limited || op.Limit > 0
	}
	return t
}

// Has reports whether the target has an instruction in its present form and the
// field that it names.
func (t *Target) Has(op string, imm []string) bool {
	if op == Hole {
		return true // the backend makes a constant of it
	}
	o := t.Ops[op]
	if o != nil && o.implied != "" {
		return slices.Equal(imm, []string{o.implied})
	}
	if o == nil || !slices.Equal(o.Imm, Ops[op].Imm) {
		return false
	}
	if at := o.field(); at >= 0 && at < len(imm) {
		_, ok := o.Codes[imm[at]]
		return ok
	}
	return true
}

// Ops holds the instructions of the newest target, which has all of them, and
// Hole for the passes in front of the backend. No target has that one, so
// neither the assembler nor a source can name it.
var Ops = func() map[string]*Op {
	ops, push := maps.Clone(V14.Ops), V14.Ops["pushbytes"]
	ops[Hole] = &Op{Name: Hole, Code: push.Code, Out: push.Out, Imm: push.Imm, Results: push.Results, Fields: push.Fields, prices: push.prices, modes: push.modes}
	return ops
}()
