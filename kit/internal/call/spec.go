// Package call calls a method of a deployed application: it reads the interface
// of the build, finds what the call needs by a simulation of the node, sends it
// and reads the answer.
package call

import (
	"bytes"
	"cmp"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/algorand/go-algorand-sdk/v2/abi"
	"github.com/algorand/go-algorand-sdk/v2/types"

	"github.com/AlgoNode/tealgo/kit/internal/build"
	"github.com/AlgoNode/tealgo/kit/internal/client"
)

// Spec is what the ARC-56 file of a build says to somebody who calls it.
type Spec struct {
	Name        string
	Methods     []*Method
	Structs     map[string][]Field
	Events      []Event
	BareActions struct{ Call []string }
	SourceInfo  struct {
		Approval struct {
			SourceInfo []struct {
				PC           []int
				ErrorMessage string
			}
		}
	}
}

// Method is a method of the contract. Without a name it is a bare call.
type Method struct {
	Name     string
	Args     []Value
	Returns  Value
	Actions  struct{ Call []string }
	ReadOnly bool
	abi      abi.Method
}

// Value is an argument, a result or a part of an event.
type Value struct{ Name, Type, Struct string }

// Field is a part of a struct. Its type is that of ARC-4, the name of a struct
// or a list of fields.
type Field struct {
	Name string
	Type json.RawMessage
}

// Event is a record in the log, by ARC-28.
type Event struct {
	Name string
	Args []Value
	kind string
}

// Read reads the build in a directory, or takes the files that the compiler made
// for it in memory.
func Read(dir string, files map[string][]byte) (*Spec, error) {
	path := filepath.Join(dir, build.Interface)
	file, err := client.Read(path)
	if files != nil {
		file, err = client.Made(path, files)
	}
	if err != nil {
		return nil, err
	}
	s := &Spec{Structs: map[string][]Field{}}
	if err := json.Unmarshal(file.Text(), s); err != nil {
		return nil, err
	}
	for _, m := range s.Methods {
		if m.abi, err = abi.MethodFromSignature(m.Signature()); err != nil {
			return nil, err
		}
	}
	for i := range s.Events { // decode reads an event like a struct
		e := &s.Events[i]
		e.kind = fmt.Sprintf("event %d", i)
		for _, a := range e.Args {
			kind, err := json.Marshal(a.kind())
			if err != nil {
				return nil, err
			}
			s.Structs[e.kind] = append(s.Structs[e.kind], Field{a.Name, kind})
		}
	}
	return s, nil
}

// Signature is the text that the selector of a method comes from.
func (m *Method) Signature() string { return signature(m.Name, m.Args) + m.Returns.Type }

func signature(name string, args []Value) string {
	var all []string
	for _, a := range args {
		all = append(all, a.Type)
	}
	return name + "(" + strings.Join(all, ",") + ")"
}

// Usage shows a method with the names of its arguments. Transactions are no
// arguments of the command line.
func (m *Method) Usage() string {
	var all []string
	for _, a := range m.Args {
		all = append(all, a.Name+" "+a.shown())
	}
	return fmt.Sprintf("%s(%s) %s", m.Name, strings.Join(all, ", "), m.Returns.shown())
}

func (v Value) shown() string {
	if v.Struct != "" {
		return v.Struct + " " + v.Type
	}
	return v.Type
}

// Transaction reports whether the argument is a transaction before the call.
func (v Value) Transaction() bool { return abi.IsTransactionType(v.Type) }

// kind is the type for walk, which prefers the name of a struct.
func (v Value) kind() string {
	if v.Struct == "" {
		return v.Type
	}
	return v.Struct
}

// record is a struct as JSON with its fields in the order of the contract.
type record []struct {
	name  string
	value any
}

func (r record) MarshalJSON() ([]byte, error) {
	var out bytes.Buffer
	for i, f := range r {
		name, err := json.Marshal(f.name)
		if err != nil {
			return nil, err
		}
		value, err := json.Marshal(f.value)
		if err != nil {
			return nil, err
		}
		out.WriteString(map[bool]string{true: "{", false: ","}[i == 0])
		out.Write(append(append(name, ':'), value...))
	}
	return append(out.Bytes(), '}'), nil
}

// walk goes through a value of JSON along its type and gives each single value
// to leaf. In one direction structs become the lists that the SDK takes, in the
// other they get the names of their fields.
func (s *Spec) walk(kind string, v any, named bool, leaf func(kind string, v any) (any, error)) (any, error) {
	each := func(kinds []string) ([]any, error) {
		list, ok := v.([]any)
		if !ok || len(kinds) != len(list) {
			return nil, fmt.Errorf("a value of type %s is a list with %d values", kind, len(kinds))
		}
		out := make([]any, len(list))
		for i, one := range list {
			var err error
			if out[i], err = s.walk(kinds[i], one, named, leaf); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
	if at := strings.LastIndexByte(kind, '['); at > 0 && strings.HasSuffix(kind, "]") && kind[:at] != "byte" {
		list, ok := v.([]any)
		if !ok {
			return nil, fmt.Errorf("a value of type %s is a list", kind)
		}
		return each(slices.Repeat([]string{kind[:at]}, len(list)))
	}
	if strings.HasPrefix(kind, "(") {
		return each(parts(kind))
	}
	fields, ok := s.Structs[kind]
	if !ok {
		return leaf(kind, v)
	}
	var kinds []string
	for _, f := range fields {
		var name string
		if json.Unmarshal(f.Type, &name) != nil {
			return nil, fmt.Errorf("%s.%s is a struct without a name, which this command cannot read", kind, f.Name)
		}
		kinds = append(kinds, name)
	}
	if given, ok := v.(map[string]any); ok {
		list := []any{}
		for _, f := range fields {
			one, ok := given[f.Name]
			if !ok {
				return nil, fmt.Errorf("%s has no field %s", kind, f.Name)
			}
			list = append(list, one)
		}
		if len(given) > len(fields) {
			return nil, fmt.Errorf("%s has only the fields %s", kind, strings.Join(names(fields), ", "))
		}
		v = list
	}
	list, err := each(kinds)
	if err != nil || !named {
		return list, err
	}
	out := make(record, len(fields))
	for i, f := range fields {
		out[i].name, out[i].value = f.Name, list[i]
	}
	return out, nil
}

func names(fields []Field) (all []string) {
	for _, f := range fields {
		all = append(all, f.Name)
	}
	return all
}

// parts splits the type of a tuple at its own commas.
func parts(kind string) (all []string) {
	depth, start := 0, 1
	for i, c := range kind {
		switch c {
		case '(':
			depth++
		case ')':
			depth--
		}
		if (c == ',' && depth == 1 || depth == 0) && i > start {
			all, start = append(all, kind[start:i]), i+1
		}
	}
	return all
}

// Argument turns a text of the command line into the value of a type. An address
// can be a name, which find knows.
func (s *Spec) Argument(a Value, text string, find func(string) (string, error)) (any, error) {
	wire := map[string]string{abi.AccountReferenceType: "address", abi.AssetReferenceType: "uint64", abi.ApplicationReferenceType: "uint64"}[a.Type]
	kind := a.kind()
	if wire == "" {
		wire = a.Type
	} else {
		kind = wire
	}
	var v any = text
	if kind != "string" && kind != "address" && !strings.HasPrefix(kind, "byte[") {
		d := json.NewDecoder(strings.NewReader(text))
		d.UseNumber()
		if err := d.Decode(&v); err != nil || d.More() {
			return nil, fmt.Errorf("%q is no %s", text, a.shown())
		}
	}
	v, err := s.walk(kind, v, false, func(kind string, v any) (any, error) {
		text, ok := v.(string)
		switch {
		case ok && kind == "address":
			return find(text)
		case ok && strings.HasPrefix(kind, "byte["):
			return binary(text)
		}
		return v, nil
	})
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	of, err := abi.TypeOf(wire)
	if err != nil {
		return nil, err
	}
	value, err := of.UnmarshalFromJSON(encoded)
	if err != nil {
		return nil, fmt.Errorf("%q is no %s", text, a.shown())
	}
	return value, nil
}

// binary reads bytes, which could be meant in three ways.
func binary(text string) ([]byte, error) {
	if rest, ok := strings.CutPrefix(text, "0x"); ok {
		return hex.DecodeString(rest)
	}
	if rest, ok := strings.CutPrefix(text, "b64:"); ok {
		return base64.StdEncoding.DecodeString(rest)
	}
	if rest, ok := strings.CutPrefix(text, "str:"); ok {
		return []byte(rest), nil
	}
	return nil, fmt.Errorf("%q does not say how to read it as bytes: 0x and hex digits, b64: and base64, or str: and a text", text)
}

// decode makes JSON from an encoded value.
func (s *Spec) decode(v Value, data []byte) (json.RawMessage, error) {
	of, err := abi.TypeOf(v.Type)
	if err != nil {
		return nil, err
	}
	value, err := of.Decode(data)
	if err != nil {
		return nil, err
	}
	text, err := of.MarshalToJSON(value)
	if err != nil {
		return nil, err
	}
	d := json.NewDecoder(bytes.NewReader(text))
	d.UseNumber()
	var plain any
	if err := d.Decode(&plain); err != nil {
		return nil, err
	}
	plain, err = s.walk(v.kind(), plain, true, func(kind string, v any) (any, error) {
		if text, ok := v.(string); ok && strings.HasPrefix(kind, "byte[") {
			data, err := base64.StdEncoding.DecodeString(text)
			return "0x" + hex.EncodeToString(data), err
		}
		return v, nil
	})
	if err != nil {
		return nil, err
	}
	return json.Marshal(plain)
}

// Seen is an event that a call logged.
type Seen struct {
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
}

// event reads a log, or returns nil if no event of the interface begins so.
func (s *Spec) event(log []byte) *Seen {
	for _, e := range s.Events {
		text := signature(e.Name, e.Args)
		sum := sha512.Sum512_256([]byte(text))
		data, ok := bytes.CutPrefix(log, sum[:4])
		if !ok {
			continue
		}
		if args, err := s.decode(Value{Type: strings.TrimPrefix(text, e.Name), Struct: e.kind}, data); err == nil {
			return &Seen{e.Name, args}
		}
	}
	return nil
}

var actions = map[types.OnCompletion]string{types.NoOpOC: "NoOp", types.OptInOC: "OptIn", types.CloseOutOC: "CloseOut"}

// Choose finds the method by its name or signature, the first of the words, and
// checks that it goes with the action. Without a word it is the bare call.
func (c *Call) Choose(words []string) error {
	s, bare := c.Spec, &Method{Returns: Value{Type: abi.VoidReturnType}}
	bare.Actions.Call = s.BareActions.Call
	var found, all []string
	for _, m := range s.Methods {
		if len(m.Actions.Call) > 0 {
			all = append(all, "  "+m.Usage())
		}
		if len(words) > 0 && (m.Name == words[0] || m.Signature() == words[0]) {
			c.Method, found = m, append(found, m.Signature())
		}
	}
	list := s.Name + " has the methods\n" + strings.Join(all, "\n")
	switch {
	case len(words) == 0:
		c.Method = bare
	case len(found) == 0:
		return fmt.Errorf("There is no method %s. %s", words[0], list)
	case len(found) > 1:
		return fmt.Errorf("There are several methods %s. Take one of the signatures %s", words[0], strings.Join(found, " "))
	}
	can := c.Method.Actions.Call
	switch {
	case slices.Contains(can, actions[c.Action]):
		return nil
	case len(words) == 0:
		return fmt.Errorf("Missing argument 'METHOD'. %s", list)
	case slices.Contains(can, "OptIn"):
		return fmt.Errorf("%s needs --opt-in", words[0])
	case slices.Contains(can, "CloseOut"):
		return fmt.Errorf("%s needs --close-out, which deletes the local state of the account", words[0])
	case slices.Contains(can, "NoOp"):
		return fmt.Errorf("%s takes no --opt-in and no --close-out", words[0])
	}
	return fmt.Errorf("%s creates, changes or deletes the application. That is the work of project deploy", words[0])
}

// Values reads the arguments that are no transactions.
func (c *Call) Values(texts []string, find func(string) (string, error)) (all []any, err error) {
	want := slices.DeleteFunc(slices.Clone(c.Method.Args), Value.Transaction)
	if len(want) != len(texts) {
		return nil, fmt.Errorf("%s takes %d arguments and got %d. It is %s", cmp.Or(c.Method.Name, "A bare call"), len(want), len(texts), c.Method.Usage())
	}
	for i, a := range want {
		v, err := c.Spec.Argument(a, texts[i], find)
		if err != nil {
			return nil, fmt.Errorf("Invalid value for '%s': %w", a.Name, err)
		}
		all = append(all, v)
	}
	return all, nil
}
