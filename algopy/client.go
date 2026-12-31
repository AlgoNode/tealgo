package algopy

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/algopy/check"
)

// field is one part of a struct in ARC-56. Its type is a text, or a list of
// more fields.
type field struct {
	Name string
	Type json.RawMessage
}

type arc56 struct {
	Name    string
	Desc    string
	Structs map[string][]field
	Methods []struct {
		Name     string
		Desc     string
		Readonly bool
		Args     []struct{ Name, Type, Struct string }
		Returns  struct{ Type, Struct string }
		Actions  struct{ Create, Call []string }
	}
}

// actions are those of ARC-56.
var actions = []string{"NoOp", "OptIn", "CloseOut", "ClearState", "UpdateApplication", "DeleteApplication"}

// maxType is the most bytes of one type. Structs in structs can multiply it.
const maxType = 1 << 14

// client writes the source of a class for arc4.abi_call.
type client struct {
	spec  arc56
	names map[string]string // of the structs in the source
	types map[string]string // of the structs in ARC-4
	done  map[string]bool
	open  []string
	out   strings.Builder
}

var (
	notName  = regexp.MustCompile(`[^A-Za-z0-9_]+`)
	hidden   = regexp.MustCompile(`[\x00-\x08\x0b-\x1f\x7f-\x{9f}\x{200e}\x{200f}\x{202a}-\x{202e}\x{2066}-\x{2069}]`) // Python cannot read a zero, and an editor shows none of them
	reserved = strings.Fields("False None True and as assert async await break class continue def del elif else except finally for from global if import in is lambda nonlocal not or pass raise return try while with yield self algopy typing")
)

// members are the names that a field of a Struct cannot have, because each has a
// member of the same name.
var members = strings.Fields("bytes copy from_bytes from_log validate")

// identifier makes a name of Python that the others do not have.
func identifier(name string, taken map[string]bool) string {
	name = notName.ReplaceAllString(name, "_")
	if name == "" || name[0] >= '0' && name[0] <= '9' || strings.HasPrefix(name, "__") {
		name = "x" + name
	}
	if slices.Contains(reserved, name) {
		name += "_"
	}
	for full, i := name, 2; ; i++ {
		if !taken[full] {
			taken[full] = true
			return full
		}
		full = fmt.Sprintf("%s_%d", name, i)
	}
}

// Client writes an ARC4Client of Algorand Python for a contract that is only
// known by its ARC-56 file.
func Client(spec []byte) (string, error) {
	c := &client{names: map[string]string{}, types: map[string]string{}, done: map[string]bool{}}
	if err := json.Unmarshal(spec, &c.spec); err != nil {
		return "", fmt.Errorf("no ARC-56: %w", err)
	}
	if c.spec.Name == "" || c.spec.Methods == nil {
		return "", fmt.Errorf("no ARC-56: the name or the methods are missing")
	}
	c.out.WriteString("# Made by tealgo-py from an ARC-56 file. Do not edit.\nimport typing\n\nimport algopy\n")
	taken := map[string]bool{}
	title := identifier(c.spec.Name, taken)
	var structs []string
	for name := range c.spec.Structs {
		structs = append(structs, name)
	}
	slices.Sort(structs)
	for _, name := range structs {
		c.names[name] = identifier(name[strings.LastIndex(name, ".")+1:], taken)
	}
	for _, name := range structs {
		if err := c.structure(name); err != nil {
			return "", err
		}
	}
	fmt.Fprintf(&c.out, "\n\nclass %s(algopy.arc4.ARC4Client, typing.Protocol):\n", title)
	c.describe("    ", c.spec.Desc)
	if len(c.spec.Methods) == 0 {
		c.out.WriteString("    pass\n")
	}
	taken = map[string]bool{}
	for _, name := range c.names {
		taken[name] = true // a method of the same name would hide the type from those behind it
	}
	for i := range c.spec.Methods {
		if err := c.method(i, taken); err != nil {
			return "", fmt.Errorf("the method %q: %w", c.spec.Methods[i].Name, err)
		}
	}
	return c.out.String(), nil
}

func (c *client) describe(space, text string) {
	if text == "" {
		return
	}
	text = strings.ReplaceAll(strings.ReplaceAll(text, `\`, `\\`), `"`, `\"`)
	text = hidden.ReplaceAllStringFunc(text, func(r string) string { return fmt.Sprintf(`\u%04x`, []rune(r)[0]) })
	fmt.Fprintf(&c.out, "%s\"\"\"\n%s%s\n%s\"\"\"\n", space, space, strings.ReplaceAll(text, "\n", "\n"+space), space)
}

// structure writes a class behind those that it needs.
func (c *client) structure(name string) error {
	if c.done[name] {
		return nil
	}
	if slices.Contains(c.open, name) {
		return fmt.Errorf("the struct %q holds itself", name)
	}
	c.open = append(c.open, name)
	defer func() { c.open = c.open[:len(c.open)-1] }()
	var body strings.Builder
	taken := map[string]bool{}
	for _, name := range members {
		taken[name] = true
	}
	var types []string
	for _, f := range c.spec.Structs[name] {
		kind, abi, err := c.part(f.Type)
		if err != nil {
			return fmt.Errorf("the struct %q: %w", name, err)
		}
		if strings.HasPrefix(f.Name, "_") {
			f.Name = "x" + f.Name // a Struct has no such fields
		}
		fmt.Fprintf(&body, "    %s: %s\n", identifier(f.Name, taken), kind)
		types = append(types, abi)
	}
	if body.Len() == 0 {
		return fmt.Errorf("the struct %q is empty", name)
	}
	fmt.Fprintf(&c.out, "\n\nclass %s(algopy.arc4.Struct):\n%s", c.names[name], body.String())
	c.done[name], c.types[name] = true, "("+strings.Join(types, ",")+")"
	if len(c.types[name]) > maxType {
		return fmt.Errorf("the struct %q has a type of more than %d bytes", name, maxType)
	}
	return nil
}

// part gives the type of a field in the source and in ARC-4.
func (c *client) part(raw json.RawMessage) (kind, abi string, err error) {
	if json.Unmarshal(raw, &abi) == nil {
		if _, ok := c.spec.Structs[abi]; ok {
			err := c.structure(abi)
			return c.names[abi], c.types[abi], err
		}
		kind, err := python(abi)
		return kind, abi, err
	}
	var list []field
	if err := json.Unmarshal(raw, &list); err != nil || len(list) == 0 {
		return "", "", fmt.Errorf("%.100q is no type", raw)
	}
	var kinds, types []string
	for _, f := range list {
		kind, abi, err := c.part(f.Type)
		if err != nil {
			return "", "", err
		}
		kinds, types = append(kinds, kind), append(types, abi)
	}
	return "algopy.arc4.Tuple[" + strings.Join(kinds, ", ") + "]", "(" + strings.Join(types, ",") + ")", nil
}

// python names the class of algopy for an ARC-4 type.
func python(text string) (string, error) {
	t, ok := new(check.Info).ABI(text)
	if !ok {
		return "", fmt.Errorf("%.100q is no ARC-4 type", text)
	}
	return source(t), nil
}

func source(t check.Type) string {
	if t.Class.Name == "typing.Literal" {
		return fmt.Sprintf("typing.Literal[%d]", t.Size)
	}
	if len(t.Args) == 0 {
		return t.Class.Name
	}
	var all []string
	for _, a := range t.Args {
		all = append(all, source(a))
	}
	return t.Class.Name + "[" + strings.Join(all, ", ") + "]"
}

// kind names the type of a parameter or of a result.
func (c *client) kind(text, of string, index *bool) (string, error) {
	if name := c.names[of]; name != "" {
		if c.types[of] != text {
			return "", fmt.Errorf("the type is %.100q, but its struct %q has the type %.100q", text, of, c.types[of])
		}
		return name, nil
	}
	switch text {
	case "account", "asset", "application":
		*index = true
		return "algopy." + strings.ToUpper(text[:1]) + text[1:], nil
	case "void":
		return "None", nil
	}
	for _, k := range check.Transactions {
		if k.Name == text {
			return "algopy.gtxn." + k.Group, nil
		}
	}
	return python(text)
}

func (c *client) method(i int, taken map[string]bool) error {
	m := c.spec.Methods[i]
	index := false
	params, names := "self", map[string]bool{"self": true}
	for i, a := range m.Args {
		if a.Name == "" {
			a.Name = fmt.Sprintf("arg%d", i+1)
		}
		kind, err := c.kind(a.Type, a.Struct, &index)
		if err != nil {
			return err
		}
		params += ", " + identifier(a.Name, names) + ": " + kind
	}
	result, err := c.kind(m.Returns.Type, m.Returns.Struct, new(bool))
	if err != nil {
		return err
	}
	var options []string
	name := identifier(m.Name, taken)
	if name != m.Name {
		options = append(options, fmt.Sprintf("name=%q", m.Name))
	}
	for _, a := range slices.Concat(m.Actions.Call, m.Actions.Create) {
		if !slices.Contains(actions, a) {
			return fmt.Errorf("%.100q is no action of ARC-56", a)
		}
	}
	allowed := m.Actions.Call
	switch create := m.Actions.Create; {
	case len(create) == 0:
	case len(allowed) == 0:
		options, allowed = append(options, `create="require"`), create
	case !slices.Equal(create, allowed):
		return fmt.Errorf("a client cannot tell that it creates with other actions than it has for calls")
	default:
		options = append(options, `create="allow"`)
	}
	if len(allowed) > 0 && !slices.Equal(allowed, []string{"NoOp"}) {
		options = append(options, `allow_actions=["`+strings.Join(allowed, `", "`)+`"]`)
	}
	if m.Readonly {
		options = append(options, "readonly=True")
	}
	if index {
		options = append(options, `resource_encoding="index"`)
	}
	fmt.Fprintf(&c.out, "\n    @algopy.arc4.abimethod")
	if len(options) > 0 {
		fmt.Fprintf(&c.out, "(%s)", strings.Join(options, ", "))
	}
	fmt.Fprintf(&c.out, "\n    def %s(%s) -> %s:", name, params, result)
	if m.Desc == "" {
		c.out.WriteString(" ...\n")
		return nil
	}
	c.out.WriteString("\n")
	c.describe("        ", m.Desc)
	return nil
}
