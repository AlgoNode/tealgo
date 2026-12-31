package client

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// words cannot be names in a client. Go allows many of them, such as from and
// in, and the generators write them as they are.
var words = map[string][]string{
	"python": strings.Fields("False None True and as assert async await break class continue def del elif else except finally for from " +
		"global if import in is lambda nonlocal not or pass raise return try while with yield"),
	// Only those that the name of an argument cannot be. All other places take any word.
	"typescript": strings.Fields("break case catch class const continue debugger default delete do else enum export extends finally for if " +
		"implements import in instanceof interface let package private protected public return static super switch throw try var while with yield"),
}

// rename adds something to each name of an ARC-56 file that is a word of the
// language, and tells what it changed. These names are only for people: selectors
// and keys stay. That of a method belongs to its selector, so it is an error.
func rename(text []byte, language string) ([]byte, []string, error) {
	var file map[string]any
	if err := json.Unmarshal(text, &file); err != nil {
		return nil, nil, err
	}
	var changed []string
	python := language == "python"
	is := func(name string) bool { return slices.Contains(words[language], name) }
	add := func(name, end string) string {
		if line := name + " is " + name + end; !slices.Contains(changed, line) {
			changed = append(changed, line)
		}
		return name + end
	}
	// The generators drop a line at the end, except for these names in Python.
	end := "Arg"
	if python {
		end = "_"
	}
	// fields are arguments or those of a struct, which can have more inside.
	var fields func(list any)
	fields = func(list any) {
		all, _ := list.([]any)
		for _, one := range all {
			field, _ := one.(map[string]any)
			if name, _ := field["name"].(string); is(name) {
				field["name"] = add(name, end)
			}
			fields(field["type"])
		}
	}
	keys := func(of any) {
		all, _ := of.(map[string]any)
		for _, scope := range all {
			names, _ := scope.(map[string]any)
			for _, name := range slices.Sorted(maps.Keys(names)) {
				if is(Snake(name)) { // as the generator writes methods and keys
					names[add(name, "_value")] = names[name]
					delete(names, name)
				}
			}
		}
	}
	// A client in TypeScript has its read-only methods beside members of its own.
	members := strings.Fields("algorand appaddress appclient appid appname appspec clone createtransaction newgroup params send state")
	methods, _ := file["methods"].([]any)
	for _, one := range methods {
		method, _ := one.(map[string]any)
		if name, _ := method["name"].(string); python && is(Snake(name)) {
			return nil, nil, fmt.Errorf("the method %s has the name of a word of Python, so it cannot be in a client for Python", name)
		}
		if name, _ := method["name"].(string); !python && method["readonly"] == true &&
			slices.Contains(members, strings.ToLower(strings.ReplaceAll(name, "_", ""))) {
			delete(method, "readonly")
			changed = append(changed, "the read-only method "+name+" is only at send and sends a transaction")
		}
		fields(method["args"])
	}
	if python {
		structs, _ := file["structs"].(map[string]any)
		for _, list := range structs {
			fields(list)
		}
		state, _ := file["state"].(map[string]any)
		keys(state["keys"])
		keys(state["maps"])
	}
	if changed == nil {
		return text, nil, nil
	}
	slices.Sort(changed)
	text, err := json.Marshal(file)
	return text, changed, err
}
