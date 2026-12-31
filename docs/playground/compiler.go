package main

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io/fs"
	"strconv"
	"strings"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/compiler/front"
	"github.com/AlgoNode/tealgo/examples/golden"
)

type example struct {
	Source  string
	Profile map[string]measurement
}

type measurement struct {
	Units, Budget, Fee int
}

func catalog() (map[string]example, error) {
	files, err := fs.Glob(golden.Files, "testdata/*/*.go")
	if err != nil {
		return nil, err
	}
	examples := make(map[string]example)
	for _, file := range files {
		source, err := golden.Files.ReadFile(file)
		if err != nil {
			return nil, err
		}
		id := strings.TrimSuffix(strings.TrimPrefix(file, "testdata/"), ".go")
		examples[id] = example{string(source), make(map[string]measurement)}
	}
	f, err := golden.Files.Open("profile.tsv")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.Comma = '\t'
	rows, err := r.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(rows) < 2 || strings.Join(rows[0], " ") != "example method approval_bytes clear_bytes units budget group_fee_microalgos" {
		return nil, fmt.Errorf("unexpected profile.tsv header")
	}
	for _, row := range rows[1:] {
		p := examples[row[0]].Profile
		if _, duplicate := p[row[1]]; p == nil || duplicate {
			return nil, fmt.Errorf("unexpected profile entry %s.%s", row[0], row[1])
		}
		var m measurement
		for i, val := range []*int{&m.Units, &m.Budget, &m.Fee} {
			*val, err = strconv.Atoi(row[i+4])
			if err != nil {
				return nil, err
			}
		}
		p[row[1]] = m
	}
	return examples, nil
}

// Give Program the same module-relative paths as the CLI. The factory always
// embeds the original counter, independent of the reader's other drafts.
type sources struct{}

const prefix = "examples/golden/"

func (sources) Open(name string) (fs.File, error) {
	if !strings.HasPrefix(name, prefix+"testdata/") {
		return nil, fs.ErrNotExist
	}
	return golden.Files.Open(strings.TrimPrefix(name, prefix))
}

type result struct {
	Approval, Clear string
	Manifest        json.RawMessage
	Error           string
}

func compile(id, source string) result {
	file := prefix + "testdata/" + id + ".go"
	module := &front.Module{Path: "github.com/AlgoNode/tealgo", Files: sources{}, File: file}
	a, err := compiler.BuildWith(file, []byte(source), compiler.Options{AVM: 14, Module: module})
	if err != nil {
		return result{Error: err.Error()}
	}
	if len(a.Files["approval.teal"]) == 0 {
		return result{Error: "Choose an application program for this playground."}
	}
	return result{Approval: string(a.Files["approval.teal"]), Clear: string(a.Files["clear.teal"]), Manifest: a.Files["manifest.json"]}
}
