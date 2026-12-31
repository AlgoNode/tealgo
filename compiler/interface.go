package compiler

import (
	"bytes"
	"crypto/sha512"
	"encoding/json"
	"errors"
	"fmt"
	"go/format"
	"go/token"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/AlgoNode/tealgo/compiler/front"
)

// InterfaceOptions choose what Interface writes.
type InterfaceOptions struct {
	Name    string   // of the interface, that of the contract if empty
	Methods []string // names or signatures, all methods if empty
	Source  string   // where the file comes from, for the comment
}

// Remote is the source of a shared package that declares the methods of
// another application for typed calls.
type Remote struct {
	Contract, Package string
	Source            []byte
	Methods           []string    // signatures in the source
	Omitted           [][2]string // signature and reason
	Standards         []string    // ARCs whose methods are all in the file, by signature
}

// abiFile is the part of ARC-56 that calls need. ARC-4 files have the same.
type abiFile struct {
	Name    string
	Desc    string
	Structs map[string]json.RawMessage
	Methods []abiMethod
}

type abiMethod struct {
	name       string // in the source
	named      bool   // it needs name=
	Name, Desc string
	Args       []abiValue
	Returns    abiValue
	Readonly   bool
	Actions    *struct{ Create, Call []string }
}

type abiValue struct{ Name, Type, Struct, Desc string }

func (m abiMethod) signature() string {
	types := make([]string, len(m.Args))
	for i, a := range m.Args {
		types[i] = a.Type
	}
	return m.Name + "(" + strings.Join(types, ",") + ")" + m.Returns.Type
}

const (
	MaxInterfaceFile = 16 << 20 // bytes
	maxNesting       = 16
	maxTypeText      = 1 << 14 // structs in structs can multiply it
)

// Interface translates an ARC-56 or ARC-4 file, which can come from anybody.
// Every method in the result compiled to the selector of its signature. The
// others are listed with the reason.
func Interface(data []byte, options InterfaceOptions) (*Remote, error) {
	if len(data) > MaxInterfaceFile {
		return nil, fmt.Errorf("the file has more than %d bytes", MaxInterfaceFile)
	}
	var f abiFile
	if err := json.Unmarshal(bytes.TrimPrefix(data, []byte("\ufeff")), &f); err != nil {
		return nil, fmt.Errorf("not an ARC-56 or ARC-4 file: %w", err)
	}
	if len(f.Methods) == 0 {
		return nil, errors.New("the file lists no methods")
	}
	name := options.Name
	if name == "" {
		if name = exported(f.Name, "Contract"); !front.Free(name) {
			name += "App"
		}
	} else if !front.Free(name) || !token.IsExported(name) {
		return nil, fmt.Errorf("%q cannot name an interface, it needs a free name with a capital letter", name)
	}
	g := &interfaceWriter{file: &f, taken: map[string]bool{name: true}, records: map[string]*abiRecord{}, tuples: map[string]string{},
		structs: map[string]string{}, bad: map[string]error{}}
	r := &Remote{Contract: f.Name, Package: strings.ToLower(name)}
	if !front.Free(r.Package) || r.Package == "clear" { // a function of Go
		r.Package += "app"
	}
	picked := map[string]bool{}
	listed := map[string]bool{}
	want := func(m abiMethod) bool {
		found := len(options.Methods) == 0
		for _, x := range options.Methods {
			if x == m.Name || x == m.signature() {
				picked[x], found = true, true
			}
		}
		return found
	}
	var parts [][]string
	var names []map[string]string // the names for clients by those of the source
	seen, used := map[string]bool{}, map[string]bool{}
	for _, m := range f.Methods {
		if m.Returns.Type == "" {
			m.Returns.Type = "void"
		}
		signature := m.signature()
		listed[signature] = true
		if !want(m) || seen[signature] {
			continue
		}
		seen[signature] = true
		at := 0
		for ; ; at++ { // another method of the same name goes to the next interface
			if at == len(names) {
				parts, names = append(parts, nil), append(names, map[string]string{})
			}
			var named bool
			m.name, named = front.SourceName(m.Name, func(name string) bool { return names[at][name] != "" && names[at][name] != m.Name })
			if names[at][m.name] == "" {
				m.named = named
				break
			}
		}
		text, needs, err := g.method(m)
		if err == nil {
			err = probe(m, signature, text, g.declarations(needs))
		}
		if err != nil {
			if len(options.Methods) > 0 {
				return nil, fmt.Errorf("%s: %w", printable(signature), err)
			}
			r.Omitted = append(r.Omitted, [2]string{printable(signature), err.Error()})
			continue
		}
		for _, n := range needs {
			used[n] = true
		}
		names[at][m.name] = m.Name
		parts[at] = append(parts[at], text)
		r.Methods = append(r.Methods, signature)
	}
	for _, x := range options.Methods {
		if !picked[x] {
			return nil, fmt.Errorf("the file has no method %s", printable(x))
		}
	}

	r.Standards = front.StandardsOf(listed)
	if len(r.Methods) == 0 {
		return nil, fmt.Errorf("no method can be declared, the first is %s: %s", r.Omitted[0][0], r.Omitted[0][1])
	}

	var out strings.Builder
	source := ""
	if options.Source != "" {
		source = " from " + printable(options.Source)
	}
	comment(&out, "", fmt.Sprintf("Package %s declares methods of the application %s for typed calls.\nWritten by tealgo interface%s, SHA-256 of the file\n%s. The compiler cannot confirm that an application follows it.",
		r.Package, printable(f.Name), source, digest(data)))
	if f.Desc != "" {
		out.WriteString("//\n")
		comment(&out, "", f.Desc)
	}
	fmt.Fprintf(&out, "//\n//tealgo:package\npackage %s\n", r.Package)
	for i, methods := range parts {
		if len(methods) == 0 {
			continue // its only one failed
		}
		suffix := ""
		if i > 0 {
			suffix = strconv.Itoa(i + 1)
			for g.taken[name+suffix] {
				suffix += "x"
			}
			g.taken[name+suffix] = true
			fmt.Fprintf(&out, "\n// %s has the methods whose name %s has already.\n", name+suffix, name)
		} else {
			out.WriteString("\n")
		}
		fmt.Fprintf(&out, "type %s interface {\n%s}\n", name+suffix, strings.Join(methods, "\n"))
	}
	out.WriteString(g.declarations(slices.Sorted(keysOf(used))))
	if len(r.Omitted) > 0 {
		out.WriteString("\n// Left out:\n//\n")
		for _, x := range r.Omitted {
			comment(&out, "", "  - "+x[0]+": "+x[1])
		}
	}
	text, err := format.Source([]byte(out.String()))
	if err != nil {
		return nil, fmt.Errorf("the result is no Go source: %w", err)
	}
	r.Source = text
	return r, nil
}

func keysOf(m map[string]bool) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// probe compiles the method alone and looks for its selector. Names with _ cannot
// be those of a record, see exported.
func probe(m abiMethod, signature, text, records string) error {
	source := "//tealgo:app\npackage probe\n" + records + "\ntype Probe__ interface {\n" + text +
		"}\n\n//tealgo:method\nfunc Probe_Run() bytes { return Selector(Probe__." + m.name + ") }\n\n//tealgo:clear\nfunc Probe_Clear() bool { return true }\n"
	a, err := Build("probe.go", []byte(source))
	if err != nil {
		var list front.Errors
		if errors.As(err, &list) && len(list) > 0 {
			return errors.New(printable(list[0].Reason))
		}
		return err
	}
	sum := sha512.Sum512_256([]byte(signature))
	if !bytes.Contains(a.Files["approval.bin"], sum[:4]) {
		return errors.New("the declaration has another selector")
	}
	return nil
}

type abiRecord struct {
	fields []string // lines
	needs  []string
	tuple  string // canonical type
}

type interfaceWriter struct {
	file    *abiFile
	taken   map[string]bool
	records map[string]*abiRecord // by the name in the source
	tuples  map[string]string     // name of the record for each tuple without one
	structs map[string]string     // name in the source for each of the file
	bad     map[string]error      // structs that failed, so that each is read once
	open    []string              // structs in progress
}

// declarations writes records and all that their fields need, each once.
func (g *interfaceWriter) declarations(names []string) string {
	var out strings.Builder
	done := map[string]bool{}
	var write func(string)
	write = func(name string) {
		if done[name] {
			return
		}
		done[name] = true
		r := g.records[name]
		fmt.Fprintf(&out, "\ntype %s struct {\n%s}\n", name, strings.Join(r.fields, ""))
		for _, n := range r.needs {
			write(n)
		}
	}
	for _, name := range names {
		write(name)
	}
	return out.String()
}

// unique makes a free exported name.
func (g *interfaceWriter) unique(want string) string {
	name := want
	for n := 2; g.taken[name] || !front.Free(name); n++ {
		name = want + "Record"
		if n > 2 {
			name += strconv.Itoa(n)
		}
	}
	g.taken[name] = true
	return name
}

// callable finds the names that a method of an interface can have.
var callable = regexp.MustCompile(`^_*[A-Za-z][A-Za-z0-9_]*$`)

func (g *interfaceWriter) method(m abiMethod) (text string, needs []string, err error) {
	if !callable.MatchString(m.Name) {
		return "", nil, errors.New("Go cannot declare a method of this name, so build this call with InnerBegin")
	}
	var out strings.Builder
	notes := []string{}
	if m.Desc != "" {
		notes = append(notes, m.Desc)
	}
	if m.Readonly {
		notes = append(notes, "Readonly.")
	}
	if a := m.Actions; a != nil {
		if len(a.Call) > 0 && !slices.Contains(a.Call, "NoOp") {
			notes = append(notes, "Set OnCompletion to "+actionNumbers(a.Call)+".")
		}
		if len(a.Create) > 0 && len(a.Call) == 0 {
			notes = append(notes, "Only creates an application.")
		}
	}
	var params []string
	seen := map[string]bool{}
	for i, a := range m.Args {
		t, n, err := g.value(a, exported(m.Name, "Method")+exported(a.Name, "Arg"+strconv.Itoa(i+1)))
		if err != nil {
			return "", nil, err
		}
		needs = append(needs, n...)
		name := identifier(a.Name)
		if name == "" || seen[name] || !front.Free(name) {
			if name = "arg" + strconv.Itoa(i+1); seen[name] {
				name += "_"
			}
		}
		seen[name] = true
		params = append(params, name+" "+t)
		if a.Desc != "" {
			notes = append(notes, name+": "+a.Desc)
		}
		if a.Type == "afrz" {
			notes = append(notes, "There is no literal for an asset freeze, so build this call with InnerBegin.")
		}
	}
	result := ""
	if m.Returns.Type != "void" {
		var types []string
		if members, e := tupleMembers(m.Returns.Type); e == nil && len(members) > 1 && !g.fits(m.Returns.Struct, m.Returns.Type) {
			for i, t := range members {
				x, n, err := g.value(abiValue{Type: t}, exported(m.Name, "Method")+"Result"+strconv.Itoa(i+1))
				if err != nil {
					return "", nil, err
				}
				types, needs = append(types, x), append(needs, n...)
			}
			result = " (" + strings.Join(types, ", ") + ")"
		} else {
			x, n, err := g.value(m.Returns, exported(m.Name, "Method")+"Result")
			if err != nil {
				return "", nil, err
			}
			result, needs = " "+x, append(needs, n...)
		}
		if m.Returns.Desc != "" {
			notes = append(notes, "Returns: "+m.Returns.Desc)
		}
	}
	comment(&out, "\t", strings.Join(notes, "\n"))
	if m.named {
		fmt.Fprintf(&out, "\t//tealgo:method name=%s\n", m.Name)
	}
	fmt.Fprintf(&out, "\t%s(%s)%s\n", m.name, strings.Join(params, ", "), result)
	return out.String(), needs, nil
}

func actionNumbers(actions []string) string {
	var out []string
	for i, name := range []string{"NoOp", "OptIn", "CloseOut", "", "UpdateApplication", "DeleteApplication"} {
		if name != "" && slices.Contains(actions, name) {
			out = append(out, fmt.Sprintf("%d (%s)", i, name))
		}
	}
	if len(out) == 0 {
		return "another action"
	}
	return strings.Join(out, " or ")
}

// fits reports whether the file has the struct and it encodes as the tuple.
func (g *interfaceWriter) fits(name, tuple string) bool {
	if name == "" || g.file.Structs[name] == nil {
		return false
	}
	record, err := g.record(name)
	return err == nil && g.records[record].tuple == tuple
}

// value translates the type of an argument or a result.
func (g *interfaceWriter) value(v abiValue, name string) (string, []string, error) {
	if g.fits(v.Struct, v.Type) {
		record, _ := g.record(v.Struct)
		return record, []string{record}, nil
	}
	t, _, needs, err := g.translate(v.Type, name, 0)
	return t, needs, err
}

// record translates a struct of the file once.
func (g *interfaceWriter) record(name string) (string, error) {
	if out := g.structs[name]; out != "" {
		return out, nil
	}
	if err := g.bad[name]; err != nil {
		return "", err
	}
	if slices.Contains(g.open, name) || len(g.open) >= maxNesting {
		return "", fmt.Errorf("struct %s contains itself or is too deep", printable(name))
	}
	g.open = append(g.open, name)
	defer func() { g.open = g.open[:len(g.open)-1] }()
	out, err := g.fields(g.file.Structs[name], exported(name, "Struct"), 0)
	if err != nil {
		g.bad[name] = err
		return "", err
	}
	g.structs[name] = out
	return out, nil
}

// fields makes a record of the field list of a struct.
func (g *interfaceWriter) fields(raw json.RawMessage, name string, depth int) (string, error) {
	var list []struct {
		Name string
		Type json.RawMessage
	}
	if err := json.Unmarshal(raw, &list); err != nil || len(list) == 0 || depth > maxNesting {
		return "", fmt.Errorf("the fields of %s cannot be read", name)
	}
	r := &abiRecord{}
	var tuple []string
	seen := map[string]bool{}
	for i, f := range list {
		field := identifier(f.Name)
		if field == "" || field == "_" || seen[field] || token.IsKeyword(field) {
			field = "F" + strconv.Itoa(i+1)
		}
		for seen[field] {
			field += "_"
		}
		seen[field] = true
		inner := name + exported(f.Name, "F"+strconv.Itoa(i+1))
		var text, t, canonical string
		var needs []string
		err := json.Unmarshal(f.Type, &text)
		if err == nil {
			t, canonical, needs, err = g.translate(text, inner, depth+1)
		} else if t, err = g.fields(f.Type, inner, depth+1); err == nil { // a nested list
			canonical, needs = g.records[t].tuple, []string{t}
		}
		if err != nil {
			return "", err
		}
		r.fields = append(r.fields, "\t"+field+" "+t+"\n")
		r.needs, tuple = append(r.needs, needs...), append(tuple, canonical)
	}
	if r.tuple = "(" + strings.Join(tuple, ",") + ")"; len(r.tuple) > maxTypeText {
		return "", fmt.Errorf("the type of %s is too long", name)
	}
	out := g.unique(name)
	g.records[out] = r
	return out, nil
}

// translate turns an ABI type or the name of a struct into a type of TealGo and
// the canonical ABI type.
func (g *interfaceWriter) translate(t, name string, depth int) (out, canonical string, needs []string, err error) {
	if depth > maxNesting {
		return "", "", nil, errors.New("a type is nested too deeply")
	}
	if g.file.Structs[t] != nil {
		record, err := g.record(t)
		if err != nil {
			return "", "", nil, err
		}
		return record, g.records[record].tuple, []string{record}, nil
	}
	if strings.HasSuffix(t, "]") {
		at := strings.LastIndexByte(t, '[')
		if at <= 0 {
			return "", "", nil, fmt.Errorf("unknown type %s", printable(t))
		}
		length := t[at:]
		if length != "[]" {
			if n, err := strconv.ParseUint(length[1:len(length)-1], 10, 16); err != nil || length != fmt.Sprintf("[%d]", n) {
				return "", "", nil, fmt.Errorf("unknown type %s", printable(t))
			}
		}
		of, inner, needs, err := g.translate(t[:at], name, depth+1)
		if err != nil {
			return "", "", nil, err
		}
		if of == "byte" && length == "[]" {
			return "bytes", inner + length, needs, nil
		}
		return length + of, inner + length, needs, nil
	}
	if strings.HasPrefix(t, "(") {
		members, err := tupleMembers(t)
		if err != nil {
			return "", "", nil, err
		}
		if record := g.tuples[t]; record != "" {
			return record, t, []string{record}, nil
		}
		list := make([]map[string]string, len(members))
		for i, m := range members {
			list[i] = map[string]string{"Name": "F" + strconv.Itoa(i+1), "Type": m}
		}
		raw, err := json.Marshal(list)
		if err != nil {
			return "", "", nil, err
		}
		record, err := g.fields(raw, name, depth+1)
		if err != nil {
			return "", "", nil, err
		}
		g.tuples[t] = record
		return record, g.records[record].tuple, []string{record}, nil
	}
	if t == "" || t == "void" || identifier(t) != t {
		return "", "", nil, fmt.Errorf("unknown type %s", printable(t))
	}
	return t, t, nil, nil // the compiler knows whether it exists
}

// tupleMembers cuts a tuple type into its members.
func tupleMembers(t string) ([]string, error) {
	if len(t) < 3 || t[0] != '(' || t[len(t)-1] != ')' {
		return nil, fmt.Errorf("unknown type %s", printable(t))
	}
	var out []string
	depth, start := 0, 1
	for i := 1; i < len(t)-1; i++ {
		switch t[i] {
		case '(':
			depth++
		case ')':
			if depth--; depth < 0 {
				return nil, fmt.Errorf("unknown type %s", printable(t))
			}
		case ',':
			if depth == 0 {
				out, start = append(out, t[start:i]), i+1
			}
		}
	}
	if depth != 0 {
		return nil, fmt.Errorf("unknown type %s", printable(t))
	}
	return append(out, t[start:len(t)-1]), nil
}

// identifier keeps the letters, digits and underscores of a name. It is empty
// if nothing is left that can start a name.
func identifier(s string) string {
	var out strings.Builder
	for _, r := range s {
		if r == '_' || r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r) && out.Len() > 0) {
			out.WriteRune(r)
		}
	}
	return out.String()
}

// exported makes a name in capitals of each word, or takes the other one.
func exported(s, other string) string {
	var out strings.Builder
	up := true
	for _, r := range s {
		if r >= unicode.MaxASCII || !unicode.IsLetter(r) && (!unicode.IsDigit(r) || out.Len() == 0) {
			up = true
			continue
		}
		if up {
			r = unicode.ToUpper(r)
		}
		up = false
		out.WriteRune(r)
	}
	if out.Len() == 0 {
		return other
	}
	return out.String()
}

// printable removes what could end a comment line or hide text.
func printable(s string) string {
	s = strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, "?"))
	if len(s) > 300 {
		s = strings.ToValidUTF8(s[:300], "") + "..."
	}
	return s
}

// comment writes lines behind // and a space, so none can be a directive. The old
// build constraint has a space too, and gofmt would make a new one of it.
func comment(out *strings.Builder, indent, text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	for line := range strings.SplitSeq(strings.ReplaceAll(text, "\r", ""), "\n") {
		line = strings.TrimRight(printable(line), " ")
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "+build"); ok {
			line = "+ build" + rest
		}
		if line == "" {
			out.WriteString(indent + "//\n")
		} else {
			out.WriteString(indent + "// " + line + "\n")
		}
	}
}
