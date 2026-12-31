// Command gen reduces the pinned langspec_v14.json to the facts the compiler
// needs. Usage: go run ./compiler/avm/gen langspec_v14.json > compiler/avm/v14.tsv
// The table v13.tsv comes the same way from langspec_v13.json.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type spec struct {
	Version int
	Ops     []struct {
		Opcode        json.RawMessage
		Name, DocCost string
		Args, Returns []string
		Modes         int
		ImmediateNote []struct{ Encoding, Reference string }
		ArgDetails    []struct {
			Name, Type   string
			ByteEncoding int
			Modes        int
		}
	}
}

// Prices in the pinned documentation. A letter names an operand.
var (
	perField = regexp.MustCompile(`^\w+=[^;]+(; \w+=[^;]+)*$`)
	perBytes = regexp.MustCompile(`^(\d+) \+ (\d+) per (\d+) bytes of (?:the longer of )?([A-D])(?: and ([A-D])|, or 1 if [A-D] is a uint64)?$`)
	perLabel = regexp.MustCompile(`^(\d+) \+ (\d+) per label$`)
	formulas = regexp.MustCompile(`^(b/|b%|b\*|bsqrt|bmodexp)$`)
)

// price shortens a documented cost: "8" is flat, "8+1/64:A" adds 1 for each 64
// bytes of A or a part of them, and "1+2:labels" adds 2 for each label. The
// costs in "formula" are written out in cost.go.
func price(op, doc string) string {
	if _, err := strconv.Atoi(doc); err == nil {
		return doc
	}
	if m := perBytes.FindStringSubmatch(doc); m != nil {
		return m[1] + "+" + m[2] + "/" + m[3] + ":" + m[4] + m[5]
	}
	if m := perLabel.FindStringSubmatch(doc); m != nil {
		return m[1] + "+" + m[2] + ":labels"
	}
	if formulas.MatchString(op) {
		return "formula"
	}
	panic(op + " has an unknown cost: " + doc)
}

// code spells a one-byte or prefixed opcode in hex.
func code(raw json.RawMessage) string {
	var one int
	if json.Unmarshal(raw, &one) == nil {
		return fmt.Sprintf("%02x", one)
	}
	var many []int
	if err := json.Unmarshal(raw, &many); err != nil {
		panic(err)
	}
	s := ""
	for _, b := range many {
		s += fmt.Sprintf("%02x", b)
	}
	return s
}

func list(s []string) string {
	if len(s) == 0 {
		return "-"
	}
	return strings.Join(s, ",")
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: gen langspec_vNN.json")
		os.Exit(2)
	}
	data, err := os.ReadFile(os.Args[1])
	var s spec
	if err == nil {
		err = json.Unmarshal(data, &s)
	}
	if want := map[int]int{13: 197, 14: 200}; err == nil && (want[s.Version] == 0 || len(s.Ops) != want[s.Version]) {
		err = fmt.Errorf("want %v operations by version, got %d for v%d", want, len(s.Ops), s.Version)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	sort.Slice(s.Ops, func(i, j int) bool { return code(s.Ops[i].Opcode) < code(s.Ops[j].Opcode) })
	out := bufio.NewWriter(os.Stdout)
	defer out.Flush()
	fmt.Fprintln(out, "# op opcode mode inputs outputs immediates cost; field op name number type mode cost")
	for _, op := range s.Ops {
		var imm []string
		for _, n := range op.ImmediateNote {
			if n.Reference != "" {
				imm = append(imm, "field") // one byte, named by the rows below
				continue
			}
			imm = append(imm, strings.NewReplacer(" ", "_", ",", "").Replace(n.Encoding))
		}
		cost, byField := "field", map[string]string{}
		if perField.MatchString(op.DocCost) {
			for _, each := range strings.Split(op.DocCost, "; ") {
				name, doc, _ := strings.Cut(each, "=")
				byField[name] = price(op.Name, doc)
			}
		} else {
			cost = price(op.Name, op.DocCost)
		}
		fmt.Fprintf(out, "op\t%s\t%s\t%d\t%s\t%s\t%s\t%s\n", op.Name, code(op.Opcode), op.Modes, list(op.Args), list(op.Returns), list(imm), cost)
		for _, f := range op.ArgDetails {
			fmt.Fprintf(out, "field\t%s\t%s\t%d\t%s\t%d\t%s\n", op.Name, f.Name, f.ByteEncoding, f.Type, f.Modes, byField[f.Name])
		}
	}
}
