// Package deploy brings builds of tealgokit to a network: it finds what an
// account deployed before, decides what to do, and does it.
package deploy

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/algorand/go-algorand-sdk/v2/abi"
	"github.com/algorand/go-algorand-sdk/v2/client/v2/common/models"
	"github.com/algorand/go-algorand-sdk/v2/types"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/kit/internal/build"
)

// Build is what a build says about its application.
type Build struct {
	Name            string // of the contract
	Dir             string
	Source          *build.Source
	Files           map[string][]byte // of the compiler, or nil if nobody compared the build with its source
	AVM             int
	Approval, Clear []byte
	Pages           uint64 // the extra ones that both programs need
	Global, Local   types.StateSchema
	Templates       []Template
	routes          []route
	keys            [][]byte // of the global state, that the interface names
	prefixes        [][]byte // of its maps
	partial         bool     // the programs can use other keys
}

// Template is a value that is inside of the programs.
type Template struct{ Name, Value string }

type route struct {
	Call, Create        []string
	Selector, Signature string
}

type slots struct {
	Reserved struct{ Uint, Bytes uint64 } `json:"reserved"`
}

func (s slots) schema() types.StateSchema {
	return types.StateSchema{NumUint: s.Reserved.Uint, NumByteSlice: s.Reserved.Bytes}
}

// ErrSignature is the error for the build of a signature program.
var ErrSignature = errors.New("a signature program is not deployed")

// Read reads a build that nobody compared with its source. It only finds a file
// that does not fit the manifest beside it.
func Read(dir string) (*Build, error) {
	return parse(dir, func(name string) ([]byte, error) { return os.ReadFile(filepath.Join(dir, name)) })
}

// Made is the build in a directory, from the files that the compiler made in
// memory. So no file of the directory counts.
func Made(dir string, files map[string][]byte) (*Build, error) {
	b, err := parse(dir, func(name string) ([]byte, error) {
		if text, ok := files[name]; ok {
			return text, nil
		}
		return nil, fmt.Errorf("the compiler made no %s", name)
	})
	if err == nil {
		b.Files = files
	}
	return b, err
}

func parse(dir string, read func(string) ([]byte, error)) (*Build, error) {
	var m struct {
		AVM        int
		ExtraPages uint64
		Files      map[string]string
		Routes     []route
		Schema     struct{ Global, Local slots }
		Templates  []Template
		ARC56      struct{ Partial []string }
	}
	text, err := read("manifest.json")
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(text, &m); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Join(dir, "manifest.json"), err)
	}
	if m.Files["approval.bin"] == "" {
		return nil, ErrSignature
	}
	b := &Build{Dir: dir, AVM: m.AVM, Pages: m.ExtraPages, Global: m.Schema.Global.schema(), Local: m.Schema.Local.schema(), Templates: m.Templates, routes: m.Routes}
	var spec []byte
	for name, to := range map[string]*[]byte{"approval.bin": &b.Approval, "clear.bin": &b.Clear, build.Interface: &spec} {
		if *to, err = read(name); err != nil {
			return nil, err
		}
		if sum := sha256.Sum256(*to); hex.EncodeToString(sum[:]) != m.Files[name] {
			return nil, fmt.Errorf("%s is not the file that the compiler wrote. Build the contract again", build.Show(filepath.Join(dir, name)))
		}
	}
	var named struct {
		Name  string
		State struct {
			Keys struct {
				Global map[string]struct{ Key []byte }
			}
			Maps struct {
				Global map[string]struct{ Prefix []byte }
			}
		}
	}
	if err := json.Unmarshal(spec, &named); err != nil || named.Name == "" {
		return nil, fmt.Errorf("%s names no contract", build.Show(filepath.Join(dir, build.Interface)))
	}
	b.Name, b.partial = named.Name, slices.Contains(m.ARC56.Partial, "global")
	for _, k := range named.State.Keys.Global {
		b.keys = append(b.keys, k.Key)
	}
	for _, m := range named.State.Maps.Global {
		b.prefixes = append(b.prefixes, m.Prefix)
	}
	return b, nil
}

// state compares the global state of an application with the interface: what the
// new programs would not find, and what they do not know.
func (b *Build) state(has []models.TealKeyValue) (missing, unknown []string, err error) {
	show := func(key []byte) string {
		if text := string(key); utf8.ValidString(text) && !strings.ContainsFunc(text, func(r rune) bool { return !unicode.IsPrint(r) }) {
			return strconv.Quote(text)
		}
		return "0x" + hex.EncodeToString(key)
	}
	var there [][]byte
	for _, one := range has {
		key, err := base64.StdEncoding.DecodeString(one.Key)
		if err != nil {
			return nil, nil, fmt.Errorf("the node sent no key of the state: %w", err)
		}
		there = append(there, key)
		same := func(k []byte) bool { return bytes.Equal(k, key) }
		if !slices.ContainsFunc(b.keys, same) && !slices.ContainsFunc(b.prefixes, func(p []byte) bool { return bytes.HasPrefix(key, p) }) {
			unknown = append(unknown, show(key))
		}
	}
	for _, key := range b.keys {
		if !slices.ContainsFunc(there, func(k []byte) bool { return bytes.Equal(k, key) }) {
			missing = append(missing, show(key))
		}
	}
	slices.Sort(missing)
	slices.Sort(unknown)
	return missing, unknown, nil
}

// Call is a method with its arguments, as the project file has it. Without a
// method it is a bare call.
type Call struct {
	Method string // its name or signature
	Args   []any
}

// may reports whether the build has a route for an action after the creation.
// The template of AlgoKit for it can switch it off.
func (b *Build) may(action, template string) bool {
	for _, t := range b.Templates {
		if t.Name == template && (t.Value == "0" || t.Value == "false") {
			return false
		}
	}
	return len(b.routes) == 0 || slices.ContainsFunc(b.routes, func(r route) bool { return slices.Contains(r.Call, action) })
}

const create = "create"

// call returns the action and the arguments of a transaction: for the creation,
// an update or a deletion. Without a given call it takes the bare one, or else
// the only method without arguments.
func (b *Build) call(action string, given *Call) (does string, args [][]byte, err error) {
	var fits []route
	for _, r := range b.routes {
		actions := r.Call
		if action == create {
			actions = r.Create
		}
		if action == create && len(actions) > 0 || slices.Contains(actions, action) {
			fits = append(fits, r)
		}
	}
	does = action
	verb := map[string]string{create: "create", "UpdateApplication": "update", "DeleteApplication": "delete"}[action]
	first := func(r route) string {
		if action != create {
			return action
		}
		if slices.Contains(r.Create, "NoOp") {
			return "NoOp"
		}
		return r.Create[0]
	}
	bare := slices.IndexFunc(fits, func(r route) bool { return r.Selector == "" })
	if given == nil {
		if bare >= 0 {
			return first(fits[bare]), nil, nil
		}
		if len(fits) == 0 { // the deployed program can know more
			if action == create {
				does = "NoOp"
			}
			return does, nil, nil
		}
		if len(fits) == 1 && strings.Contains(fits[0].Signature, "()") {
			given = &Call{Method: fits[0].Signature}
		}
	}
	var names []string
	for _, r := range fits {
		if r.Selector == "" {
			continue
		}
		names = append(names, r.Signature)
		name, _, _ := strings.Cut(r.Signature, "(")
		if given == nil || given.Method != r.Signature && given.Method != name {
			continue
		}
		if args, err = encode(r.Signature, given.Args); err != nil {
			return "", nil, fmt.Errorf("%s: %w", verb, err)
		}
		return first(r), args, nil
	}
	return "", nil, fmt.Errorf(`the methods to %s it are %s. Name one with its arguments in the project file: [project.deploy.contracts.%s] %s = ["name", 1, "text"]`,
		verb, strings.Join(names, ", "), b.Name, verb)
}

// encode makes the arguments of a method call from the values of a project file.
func encode(signature string, values []any) ([][]byte, error) {
	method, err := abi.MethodFromSignature(signature)
	if err != nil {
		return nil, err
	}
	if len(values) != len(method.Args) {
		return nil, fmt.Errorf("%s takes %d arguments and got %d", signature, len(method.Args), len(values))
	}
	all := [][]byte{method.GetSelector()}
	var tail []abi.Type
	var rest []any
	for i, arg := range method.Args {
		if arg.IsTransactionArg() || arg.IsReferenceArg() {
			return nil, fmt.Errorf("%s takes the argument %s, which a project file cannot give. Deploy it with a client", signature, arg.Type)
		}
		kind, err := arg.GetTypeObject()
		if err != nil {
			return nil, err
		}
		text, err := json.Marshal(values[i])
		if err != nil {
			return nil, err
		}
		value, err := kind.UnmarshalFromJSON(text)
		if err != nil {
			return nil, fmt.Errorf("argument %d of %s is no %s", i+1, signature, arg.Type)
		}
		if len(method.Args) > 15 && i >= 14 { // the last ones share an argument
			tail, rest = append(tail, kind), append(rest, value)
			continue
		}
		one, err := kind.Encode(value)
		if err != nil {
			return nil, fmt.Errorf("argument %d of %s: %w", i+1, signature, err)
		}
		all = append(all, one)
	}
	if len(tail) > 0 {
		kind, err := abi.MakeTupleType(tail)
		if err != nil {
			return nil, err
		}
		one, err := kind.Encode(rest)
		if err != nil {
			return nil, err
		}
		all = append(all, one)
	}
	return all, nil
}

// constants reports whether two programs differ only in their constants, as they
// do after a change of a template value.
func constants(a, b []byte) bool {
	if bytes.Equal(a, b) || len(a) == 0 || len(b) == 0 || a[0] != b[0] {
		return false
	}
	spec := avm.For(int(a[0]))
	if spec == nil {
		return false
	}
	one, _, err := spec.Decode(a)
	if err != nil {
		return false
	}
	two, _, err := spec.Decode(b)
	if err != nil || len(one) != len(two) {
		return false
	}
	place := func(code []avm.Ins) map[string]string { // labels are named after their byte
		at := map[string]string{}
		for i, in := range code {
			if in.Label != "" {
				at[in.Label] = fmt.Sprint("label ", i)
			}
		}
		return at
	}
	from, to := place(one), place(two)
	imm := func(in avm.Ins, at map[string]string) (all []string) {
		for _, one := range in.Imm {
			all = append(all, cmp.Or(at[one], one))
		}
		return all
	}
	for i := range one {
		if one[i].Op != two[i].Op || (one[i].Label == "") != (two[i].Label == "") {
			return false
		}
		if !slices.Equal(imm(one[i], from), imm(two[i], to)) && !strings.HasPrefix(one[i].Op, "push") && !strings.HasSuffix(one[i].Op, "cblock") {
			return false
		}
	}
	return true
}
