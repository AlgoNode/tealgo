package compiler

import (
	"encoding/json"
	"fmt"
)

// ClientSpec merges the files of one application build into a single ARC-56
// file for client generators. It adds the two programs and the message of
// each assertion by program counter. An assertion that the optimizer removed
// has none and cannot fail, so it is left out. ARC-56 wants compilerInfo beside them,
// but its schema knows only "algod" and "puya", and neither made these
// programs. The field is therefore absent.
func ClientSpec(files map[string][]byte) ([]byte, error) {
	need := func(name string) ([]byte, error) {
		if data, ok := files[name]; ok {
			return data, nil
		}
		return nil, fmt.Errorf("the build has no %s", name)
	}
	text, err := need("manifest.json")
	if err != nil {
		return nil, err
	}
	var manifest struct{ Files map[string]string }
	if err := json.Unmarshal(text, &manifest); err != nil {
		return nil, fmt.Errorf("manifest.json: %w", err)
	}
	read := func(name string, into any) error {
		data, err := need(name)
		if err != nil {
			return err
		}
		if manifest.Files[name] != digest(data) {
			return fmt.Errorf("%s does not belong to this build", name)
		}
		if raw, ok := into.(*[]byte); ok {
			*raw = data
			return nil
		}
		return json.Unmarshal(data, into)
	}
	spec := map[string]json.RawMessage{}
	if err := read("contract.arc56.json", &spec); err != nil {
		return nil, err
	}
	programs, sources := map[string][]byte{}, object{}
	for _, part := range []string{"approval", "clear"} {
		var program []byte
		if err := read(part+".bin", &program); err != nil {
			return nil, err
		}
		programs[part] = program
		var m struct {
			Instructions []struct {
				PC      []int // absent for an assertion without code
				Line    int
				Message string
			}
		}
		if err := read(part+".map.json", &m); err != nil {
			return nil, err
		}
		rows := []object{}
		for _, in := range m.Instructions {
			if in.Message != "" && len(in.PC) > 0 {
				rows = append(rows, object{"pc": in.PC[:1], "teal": in.Line, "errorMessage": in.Message})
			}
		}
		sources[part] = object{"pcOffsetMethod": "none", "sourceInfo": rows}
	}
	for name, v := range map[string]any{"byteCode": programs, "sourceInfo": sources} {
		if spec[name], err = encode(v); err != nil {
			return nil, err
		}
	}
	return encode(spec)
}
