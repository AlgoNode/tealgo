// Package arc56 checks the contract.arc56.json of every build of ../ledger.sh against the
// published JSON schema and against the manifest beside it. It is a module of
// its own because the compiler and the pinned node have no schema validator.
package arc56

import (
	"bytes"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

type actions struct{ Create, Call []string }

type value struct{ Name, Desc, Type, Struct string }

type event struct {
	Name, Desc string
	Args       []value
}

type key struct{ Desc, Key, KeyType, ValueType string }

type mapping struct{ Desc, Prefix, KeyType, ValueType string }

type scopes[T any] struct{ Global, Local, Box map[string]T }

type size struct{ Ints, Bytes int }

// contract has every field that the compiler may write and no other.
type contract struct {
	Arcs       []int
	Name, Desc string
	Networks   map[string]any
	Structs    map[string][]struct{ Name, Type string }
	Methods    []struct {
		Name, Desc string
		Args       []value
		Returns    value
		Actions    actions
		Readonly   bool
		Events     []event
	}
	BareActions actions
	Events      []event
	State       struct {
		Schema struct{ Global, Local size }
		Keys   scopes[key]
		Maps   scopes[mapping]
	}
	TemplateVariables map[string]struct{ Type, Value string }
}

type manifest struct {
	Kind   string // signature, or empty for an application
	Files  map[string]string
	Routes []struct {
		actions
		Signature, Selector string
		Readonly            bool
	}
	Schema struct {
		Global, Local struct{ Reserved struct{ Uint, Bytes int } }
	}
	Slots []struct {
		Name, Scope, KeyHex, Type, KeyType string
		Other                              bool
	}
	Templates []struct{ Name, Type, Value string }
	Events    []struct{ Signature, Selector string }
}

var stored = map[string]string{"uint64": "AVMUint64", "bytes": "AVMBytes", "address": "address"}

// examine reports the first problem of one description.
func examine(schema *jsonschema.Schema, text []byte, m *manifest) error {
	any, err := jsonschema.UnmarshalJSON(bytes.NewReader(text))
	if err != nil {
		return err
	}
	if err := schema.Validate(any); err != nil {
		return err
	}
	var canonical bytes.Buffer
	e := json.NewEncoder(&canonical)
	e.SetEscapeHTML(false)
	if err := e.Encode(any); err != nil || !bytes.Equal(canonical.Bytes(), text) {
		return errors.New("not in canonical form")
	}
	var c contract
	d := json.NewDecoder(bytes.NewReader(text))
	d.DisallowUnknownFields()
	if err := d.Decode(&c); err != nil {
		return err
	}
	// tuple spells a struct as its wire type.
	var tuple func(name string) string
	tuple = func(name string) string {
		var parts []string
		for _, f := range c.Structs[name] {
			if c.Structs[f.Type] != nil {
				f.Type = tuple(f.Type)
			}
			parts = append(parts, f.Type)
		}
		return "(" + strings.Join(parts, ",") + ")"
	}
	spell := func(v value) (string, error) {
		if v.Struct != "" && tuple(v.Struct) != v.Type {
			return "", fmt.Errorf("struct %s is %s, not %s", v.Struct, tuple(v.Struct), v.Type)
		}
		return v.Type, nil
	}
	// signed returns the arguments as they appear in a signature.
	signed := func(args []value) (string, error) {
		var in []string
		for _, a := range args {
			t, err := spell(a)
			if err != nil {
				return "", err
			}
			in = append(in, t)
		}
		return "(" + strings.Join(in, ",") + ")", nil
	}
	if len(c.Events) != len(m.Events) {
		return errors.New("wrong number of events")
	}
	events := map[string]event{}
	for i, e := range c.Events {
		in, err := signed(e.Args)
		if err != nil {
			return err
		}
		hash := sha512.Sum512_256([]byte(e.Name + in))
		if want := m.Events[i]; e.Name+in != want.Signature || hex.EncodeToString(hash[:4]) != want.Selector {
			return fmt.Errorf("event %s, manifest %v", e.Name+in, want)
		}
		events[e.Name] = e
	}
	var bare actions
	next := 0
	for _, r := range m.Routes {
		if r.Signature == "" {
			bare.Create, bare.Call = append(bare.Create, r.Create...), append(bare.Call, r.Call...)
			continue
		}
		if next == len(c.Methods) {
			return errors.New("missing method " + r.Signature)
		}
		x := c.Methods[next]
		next++
		in, err := signed(x.Args)
		if err != nil {
			return err
		}
		for _, e := range x.Events {
			if !reflect.DeepEqual(e, events[e.Name]) {
				return fmt.Errorf("%s logs %s, which the contract does not list", x.Name, e.Name)
			}
		}
		out, err := spell(x.Returns)
		if err != nil {
			return err
		}
		signature := x.Name + in + out
		hash := sha512.Sum512_256([]byte(signature))
		if signature != r.Signature || hex.EncodeToString(hash[:4]) != r.Selector {
			return fmt.Errorf("method %s, manifest %s %s", signature, r.Signature, r.Selector)
		}
		if !reflect.DeepEqual(x.Actions, r.actions) || x.Readonly != r.Readonly {
			return fmt.Errorf("%s runs on %v, manifest %v", signature, x.Actions, r.actions)
		}
	}
	if next != len(c.Methods) {
		return errors.New("more methods than routes")
	}
	var arcs []int
	for _, r := range m.Routes {
		if r.Readonly {
			arcs = []int{22}
		}
	}
	if len(m.Events) > 0 {
		arcs = append(arcs, 28)
	}
	if !slices.Equal(c.Arcs, arcs) {
		return fmt.Errorf("arcs %v, manifest %v", c.Arcs, arcs)
	}
	if !slices.Equal(c.BareActions.Create, bare.Create) || !slices.Equal(c.BareActions.Call, bare.Call) {
		return fmt.Errorf("bare actions %v, manifest %v", c.BareActions, bare)
	}
	global, local := m.Schema.Global.Reserved, m.Schema.Local.Reserved
	if c.State.Schema.Global != (size{global.Uint, global.Bytes}) || c.State.Schema.Local != (size{local.Uint, local.Bytes}) {
		return errors.New("wrong schema")
	}
	keys := map[string]map[string]key{"global": c.State.Keys.Global, "local": c.State.Keys.Local, "box": c.State.Keys.Box}
	maps := map[string]map[string]mapping{"global": c.State.Maps.Global, "local": c.State.Maps.Local, "box": c.State.Maps.Box}
	own := m.Slots[:0:0] // ARC-56 describes only the application's own storage
	for _, s := range m.Slots {
		if !s.Other {
			own = append(own, s)
		}
	}
	found := 0
	for scope := range keys {
		found += len(keys[scope]) + len(maps[scope])
	}
	if found != len(own) {
		return errors.New("wrong number of keys")
	}
	for _, s := range own {
		name := shown(s.Name)
		k, form := keys[s.Scope][name], "key"
		text, valueType := k.Key, k.ValueType
		if s.KeyType != "" {
			x := maps[s.Scope][name]
			if text, valueType, form = x.Prefix, x.ValueType, "map"; x.KeyType == "" {
				return fmt.Errorf("%s map %s has no key type", s.Scope, name)
			}
		}
		raw, err := base64.StdEncoding.Strict().DecodeString(text)
		want := stored[s.Type] // boxes hold ABI values, and so does state for all other types
		if s.Scope == "box" || want == "" {
			if want = valueType; strings.HasPrefix(want, "AVM") {
				want = "an ABI type"
			}
		}
		if err != nil || hex.EncodeToString(raw) != s.KeyHex || valueType != want || want == "" {
			return fmt.Errorf("%s %s %s has %q and %s, manifest %s %s", s.Scope, form, s.Name, text, valueType, s.KeyHex, s.Type)
		}
	}
	if len(c.TemplateVariables) != len(m.Templates) {
		return errors.New("wrong number of templates")
	}
	for _, t := range m.Templates {
		if c.TemplateVariables[t.Name].Type == "" {
			return errors.New("missing template " + t.Name)
		}
	}
	return nil
}

// shown is the name of stored state for clients. The manifest has the name of
// the source.
func shown(name string) string {
	capital := func(at int) bool { return at < len(name) && 'A' <= name[at] && name[at] <= 'Z' }
	if !capital(0) || capital(1) {
		return name
	}
	return string(name[0]+'a'-'A') + name[1:]
}

// clientSpec checks the output of tealgo clientspec against the same schema
// and against the programs of the build.
func clientSpec(schema *jsonschema.Schema, build, name string) error {
	text, err := os.ReadFile(filepath.Join(os.Getenv("M1_SPECS"), name+".json"))
	if err != nil {
		return err
	}
	any, err := jsonschema.UnmarshalJSON(bytes.NewReader(text))
	if err != nil {
		return err
	}
	if err := schema.Validate(any); err != nil {
		return err
	}
	var spec struct{ ByteCode map[string][]byte }
	if err := json.Unmarshal(text, &spec); err != nil {
		return err
	}
	for _, part := range []string{"approval", "clear"} {
		if want, err := os.ReadFile(filepath.Join(build, part+".bin")); err != nil || !bytes.Equal(want, spec.ByteCode[part]) {
			return fmt.Errorf("wrong %s program: %v", part, err)
		}
	}
	return nil
}

func TestInterfaces(t *testing.T) {
	builds := os.Getenv("M1_BUILD")
	if builds == "" {
		t.Skip("m1/run.sh sets M1_BUILD")
	}
	schema, err := jsonschema.NewCompiler().Compile("testdata/arc56.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	load := func(name string) ([]byte, *manifest) {
		t.Helper()
		text, err := os.ReadFile(filepath.Join(builds, name, "manifest.json"))
		if err != nil {
			t.Fatal(err)
		}
		m := &manifest{}
		if err := json.Unmarshal(text, m); err != nil {
			t.Fatal(err)
		}
		text, err = os.ReadFile(filepath.Join(builds, name, "contract.arc56.json"))
		if errors.Is(err, fs.ErrNotExist) && len(m.Routes) == 0 {
			return nil, m
		}
		if err != nil {
			t.Fatal(err)
		}
		if m.Files["contract.arc56.json"] != fmt.Sprintf("%x", sha256.Sum256(text)) {
			t.Error(name, "has another digest in its manifest")
		}
		return text, m
	}
	dirs, err := os.ReadDir(builds)
	if err != nil || len(dirs) < 400 {
		t.Fatal(len(dirs), err)
	}
	// These have no method with a selector to declare. The argument of stamps is
	// data, and some ported contracts take the name of the method as text.
	plain := regexp.MustCompile(`^(stamps|(mutant-)?(daily|talgo|tiny)[a-z]*(-[a-z0-9-]+)?)$`)
	programs, unnamed, methods, events := 0, 0, 0, 0
	for _, dir := range dirs {
		text, m := load(dir.Name())
		if m.Kind == "signature" && text == nil {
			continue
		}
		if text == nil && plain.MatchString(dir.Name()) {
			unnamed++
			continue
		}
		programs++
		if text == nil {
			t.Error(dir.Name(), "has no declared routes")
			continue
		}
		if err := examine(schema, text, m); err != nil {
			t.Errorf("%s: %v", dir.Name(), err)
		}
		if err := clientSpec(schema, filepath.Join(builds, dir.Name()), dir.Name()); err != nil {
			t.Errorf("%s for clients: %v", dir.Name(), err)
		}
		methods += strings.Count(string(text), `"returns":`)
		events += len(m.Events)
	}

	for _, b := range []struct{ name, old, new, want string }{
		{"counter", `"key":"bg=="`, `"key":"n"`, "key count"},
		{"counter", `"key":"bg=="`, `"key":"6e"`, "key count"},
		{"counter", `"valueType":"AVMUint64"`, `"valueType":"AVMBytes"`, "key count"},
		{"arrays", `,"type":"(uint64)[4]"}`, `,"type":"Row[4]"}`, "method scaled(Row[4]"},
		{"arrays", `"Note":[`, `"Other":[`, "struct Note is ()"},
		{"arrays", `{"name":"Closed","type":"bool"},`, ``, "struct Note is "},
		{"boxes", `"prefix":"cDo="`, `"prefix":"cA=="`, "box map positions"},
		{"maps", `"prefix":"bzo="`, `"prefix":"bzo"`, "global map owners"},
		{"maps", `"keyType":"uint64","prefix":"djo=","valueType":"AVMUint64"}},`, `"keyType":"uint64","prefix":"djo=","valueType":"uint64"}},`, "global map votes"},
		{"maps", `"scores":{"keyType":"uint64","prefix":"djo="`, `"scores":{"keyType":"uint64","prefix":"dg=="`, "local map scores"},
		{"maps", `"count":{"key":"Y291bnQ=","keyType":"AVMString","valueType":"uint64"}`, `"count":{"key":"Y291bnQ=","keyType":"AVMString","valueType":"AVMUint64"}`, "box key count"},
		{"maps", `"count":{"key":"Y291bnQ=","keyType":"AVMString","valueType":"uint64"},`, ``, "wrong number of keys"},
		{"lifecycle", `"call":[],"create":["NoOp","DeleteApplication"]`, `"call":["NoOp","DeleteApplication"],"create":[]`, "make(string,bool)void runs on"},
		{"lifecycle", `{"call":["CloseOut","UpdateApplication","DeleteApplication"],"create":["NoOp","OptIn"]}`, `{"call":["NoOp","OptIn"],"create":["NoOp","OptIn"]}`, "bare actions"},
		{"lifecycle", `"create":["NoOp","OptIn"]`, `"create":["NoOp","CloseOut"]`, "value must be one of"},
		{"lifecycle", `"bytes":1,"ints":2`, `"bytes":2,"ints":1`, "wrong schema"},
		{"lifecycle", `"readonly":true,`, ``, "status(address)"},
		{"lifecycle", `"arcs":[22],`, ``, "missing property 'arcs'"},
		{"lifecycle", `"networks":{},`, `"networks":{},"readOnly":true,`, "unknown field"},
		{"lifecycle", `"networks":{},`, `"networks": {},`, "canonical"},
		{"events", `,28]`, `]`, "arcs [22], manifest [22 28]"},
		{"events", `"name":"Left"`, `"name":"Gone"`, "event Gone(address), manifest"},
		{"events", `"events":[{"args":[{"name":"Who","type":"address"}],"desc":"Left is only logged when an account leaves.","name":"Left"},`, `"events":[`, "wrong number of events"},
		{"events", `"struct":"Point","type":"(uint16,uint16)"`, `"struct":"Point","type":"(uint16,uint32)"`, "struct Point is"},
		{"events", `"name":"B","type":"uint64"}],"desc":"Swapped`, `"name":"C","type":"uint64"}],"desc":"Swapped`, "the contract does not list"},
	} {
		text, m := load(b.name)
		broken := strings.Replace(string(text), b.old, b.new, 1)
		if broken == string(text) {
			t.Errorf("%s: %s changes nothing", b.name, b.old)
		} else if err := examine(schema, []byte(broken), m); err == nil || !strings.Contains(err.Error(), b.want) {
			t.Errorf("%s with %s: %v", b.name, b.new, err)
		}
	}
	if unnamed == 0 {
		t.Error("no program without a method was found")
	}
	t.Logf("%d programs, %d methods and %d events agree with their ARC-56 files", programs, methods, events)
}
