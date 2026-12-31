//go:build js && wasm

package main

import (
	"encoding/json"
	"syscall/js"
)

func main() {
	examples, err := catalog()
	if err != nil {
		panic(err)
	}
	data, err := json.Marshal(examples)
	if err != nil {
		panic(err)
	}
	js.Global().Set("compileExample", js.FuncOf(func(_ js.Value, args []js.Value) any {
		source := args[1].String()
		output, err := json.Marshal(struct {
			result
			Highlight []fragment
		}{compile(args[0].String(), source), highlight(source)})
		if err != nil {
			panic(err)
		}
		return string(output)
	}))
	js.Global().Call("ready", string(data))
	select {}
}
