package compiler

import (
	"errors"
	"fmt"
	"math/bits"
	"strconv"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/resource"
	"github.com/AlgoNode/tealgo/internal/account"
)

// Limits of the pinned consensus parameters. Program bytes beyond the
// allowance of the whole group cost a fee for each byte.
const (
	maxSignature = 16000 // MaxAbsoluteLogicSigProgramSize
	allowance    = 1000  // LogicSigMaxSize, for each transaction of the group
)

func text(address [32]byte) string { return account.Text(address) }

// salted makes sure that the account address is no point of Ed25519's curve,
// so that no private key can exist for it. Nodes refuse to submit for others.
// About half of all programs need a constant block after their last
// instruction. It never runs.
func salted(target *avm.Target, code []avm.Ins) ([]avm.Ins, error) {
	try := code
	for salt := range 128 {
		program, _, err := target.Encode(try)
		if err != nil {
			return nil, err
		}
		if account.Keyless(account.Of(program)) {
			return try, nil
		}
		try = append(code[:len(code):len(code)], avm.Ins{Op: "intcblock", Imm: []string{strconv.Itoa(salt)}, Note: "salt", Origin: "salt"})
	}
	return nil, errors.New("no salt moves the address off the curve")
}

// readsAll requires that no path of the code can approve before it has read all
// n arguments. From the consensus version of AVM 14 on, the node refuses a
// signature with an argument that was not read, also for programs of version 13.
// Consensus v43 does not look. So no pass may drop such a read for either
// target, even if nothing uses the value. A path that fails needs no reads:
// decoding an argument can take branches, loops and calls before the next one is
// read. What a subroutine reads does not count.
func readsAll(code []avm.Ins, n int) error {
	type set [4]uint64 // of arguments, at most 255
	var all set
	for i := range n {
		all[i/64] |= 1 << (i % 64)
	}
	labels := map[string]int{}
	for i, in := range code {
		if in.Label != "" {
			labels[in.Label] = i
		}
	}
	before := make([]*set, len(code)+1) // what every known path to an instruction has read
	var todo []int
	flow := func(to int, read set) {
		if old := before[to]; old != nil {
			for i := range read {
				read[i] &= old[i]
			}
			if read == *old {
				return
			}
		}
		before[to], todo = &read, append(todo, to)
	}
	flow(0, set{})
	for len(todo) > 0 {
		at := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		read := *before[at]
		if at == len(code) || code[at].Op == "return" {
			if read != all {
				count := 0
				for _, word := range read {
					count += bits.OnesCount64(word)
				}
				return fmt.Errorf("the program can approve after reads of %d arguments, not %d", count, n)
			}
			continue
		}
		switch in := code[at]; in.Op {
		case "err", "retsub":
			continue
		case "b", "bz", "bnz", "match", "switch", "callsub":
			for _, name := range in.Imm {
				to, ok := labels[name]
				if !ok {
					return fmt.Errorf("%s to an unknown label %s", in.Op, name)
				}
				flow(to, read)
			}
			if in.Op == "b" {
				continue
			}
		default:
			name, ok := strings.CutPrefix(in.Op, "arg_")
			if in.Op == "arg" {
				name, ok = in.Imm[0], true
			}
			if i, err := strconv.ParseUint(name, 10, 8); ok && err == nil {
				read[i/64] |= 1 << (i % 64)
			}
		}
		flow(at+1, read)
	}
	return nil
}

func signatureManifest(name string, src []byte, a *Artifact) ([]byte, error) {
	sig := a.App.Signature
	args := []object{}
	for _, x := range sig.Args {
		row := object{"name": x.Name, "type": x.Type, "encoding": "raw"}
		if x.Wire != "" {
			row["encoding"] = x.Wire
		}
		args = append(args, row)
	}
	size := a.Size["program"]
	m := object{
		"format": 1, "kind": "signature", "language": language(a.App), "compiler": Version, "target": a.profile(), "avm": a.Target.Version, "table": a.Target.Table,
		"input": object{"name": name, "sha256": digest(src)},
		"bytes": a.Size, "allowance": allowance, "transactions": (size + allowance - 1) / allowance,
		"signs": sig.Signs, "allow": append([]string{}, sig.Allow...), "arguments": args,
		"templates": templates(a.App), "files": digests(a),
		"resources": resource.Analyze(a.Target, a.code["program"], nil, avm.SignatureMode, text),
	}
	if a.App.Language != "" {
		m["language"] = a.App.Language
	}
	if a.App.Unfilled() {
		a.unfilled(m)
		a.common(m)
		return encode(m)
	}
	m["address"] = text(account.Of(a.Files["program.bin"]))
	if a.Target.Version >= 14 {
		address, salt, err := account.Salted(a.Files["program.bin"])
		if err != nil {
			return nil, err
		}
		m["salted"] = object{"scheme": "ls", "salt": salt, "address": text(address)}
	}
	a.common(m)
	return encode(m)
}
