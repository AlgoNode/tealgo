package check

import (
	"regexp"
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/algopy/syntax"
	"github.com/tamnd/gopapy/parser"
)

// Contract is an ARC-4 contract, or one with its own approval program.
type Contract struct {
	*Class
	Title    string // of the output, the class name if the source gives no other
	Desc     string
	Def      *parser.ClassDef
	Init     *Func
	Approval *Func // nil for ARC-4, unless the source puts something around the router
	Clear    *Func
	States   []*State
	Totals   Totals
	Options
	Methods []*Method // in the order of the source
	Client  bool      // only describes methods
}

// Method is one entry of the interface.
type Method struct {
	*Func
	Title    string // empty for a bare method
	Desc     string
	Create   string // allow, require or disallow
	Actions  []int  // numbers of the completion actions
	Readonly bool
	Unsafe   bool // the arguments are not checked
	Defaults map[string]Default
	Index    bool              // resources come as places in the arrays of the call
	Texts    map[string]string // what the docstring says about each parameter
	Returns  string            // and about the result
}

// Default is what a caller can use for an argument: the value of a member, the
// result of a method or a constant.
type Default struct {
	At    parser.Expr
	Name  string // of a member or a method
	Value *Const
	Of    *Func // that computes a constant, or nil
}

// State finds a member that the ledger keeps.
func (k *Contract) State(name string) *State { return k.field(name) }

func (k *Contract) field(name string) *State {
	if i := slices.IndexFunc(k.States, func(s *State) bool { return s.Name == name }); i >= 0 {
		return k.States[i]
	}
	return nil
}

func (c *checker) method(k *Class, d *parser.FunctionDef, plain bool) {
	f := c.signature(d, k)
	if _, twice := k.Members[d.Name]; twice {
		c.Fail(d, "E_NAME", "%s is already defined", d.Name)
	}
	marks := c.marks(f, d)
	f.Abstract = f.Abstract && empty(d)
	k.Members[d.Name] = []*Func{f}
	if k.Contract.Client {
		if f.Abstract = true; !empty(d) || len(marks) != 1 {
			c.Fail(d, "E_TYPE", "a client has only methods without a body, each with the decorator arc4.abimethod")
		}
	} else {
		c.Functions = append(c.Functions, f)
	}
	c.override(f, d.Name)
	own := strings.HasPrefix(d.Name, "__") || d.Name == "clear_state_program" || d.Name == "approval_program"
	if own && len(marks)+len(f.Params) > 0 {
		c.Fail(d, "E_TYPE", "%s takes neither a decorator nor a parameter", d.Name)
	}
	switch {
	case d.Name == "__init__":
		if f.Result.Class != nil {
			c.Fail(d.Returns, "E_TYPE", "__init__ has no result")
		}
		k.Contract.Init = f
		return
	case d.Name == "clear_state_program", d.Name == "approval_program":
		if !f.Result.Is("builtins.bool") && !f.Result.Is("algopy.UInt64") {
			c.Fail(d.Returns, "E_TYPE", "want bool or UInt64, got %s", f.Result)
		}
		if d.Name == "approval_program" {
			k.Contract.Approval = f
		} else {
			k.Contract.Clear = f
		}
		return
	case own:
		c.Fail(d, syntax.Unsupported, "%s cannot be defined here", d.Name)
	case len(marks) == 0:
		return
	case len(marks) > 1:
		c.Fail(marks[1], syntax.Unsupported, "a second decorator is not supported yet")
	}
	m := &Method{Func: f, Create: "disallow"}
	name, options := c.decorator(marks[0])
	if k.Contract.Client && name != "algopy.arc4.abimethod" {
		c.Fail(d, "E_TYPE", "a client has only methods without a body, each with the decorator arc4.abimethod")
	}
	switch name {
	case "algopy.subroutine":
		c.inline(f, options)
		return
	case "algopy.arc4.abimethod":
		m.Title = d.Name
	case "algopy.arc4.baremethod":
		if len(f.Params) > 0 || f.Result.Class != nil {
			c.Fail(d, "E_TYPE", "a bare method has neither parameters nor a result")
		}
	default:
		c.Fail(marks[0], syntax.Unsupported, "this decorator is not supported yet")
	}
	if plain {
		c.Fail(marks[0], "E_TYPE", "only an ARC4Contract has methods for its callers")
	}
	for _, o := range options {
		c.option(m, o)
	}
	if m.Actions == nil {
		m.Actions = []int{0}
	}
	if m.Create == "require" && len(m.Actions) == 1 && m.Actions[0] == 2 {
		c.Fail(marks[0], "E_ROUTE", "a call that creates an application cannot close it out")
	}
	if t := text(d.Body[0]); t != nil {
		c.describe(*t, m)
	}
	k.Contract.Methods = append(k.Contract.Methods, m)
}

// decorator returns the full name of a decorator with its options.
func (c *checker) decorator(e parser.Expr) (string, []*parser.Keyword) {
	var options []*parser.Keyword
	if call, ok := e.(*parser.Call); ok {
		if len(call.Args) > 0 {
			c.Fail(call.Args[0], "E_TYPE", "the options of a decorator need names")
		}
		e, options = call.Func, call.Keywords
	}
	if f, ok := c.entity(e).([]*Func); ok && len(f) > 0 {
		return f[0].Name, options
	}
	return "", nil
}

// Actions lists the completion actions by number.
var Actions = []string{"NoOp", "OptIn", "CloseOut", "ClearState", "UpdateApplication", "DeleteApplication"}

// fallback reads the default of a parameter of type t.
func (c *checker) fallback(e parser.Expr, t Type) Default {
	switch n := e.(type) {
	case *parser.Name:
		return Default{At: e, Name: n.Id}
	case *parser.Constant:
		if n.Kind == "str" {
			return Default{At: e, Name: n.Value.(string)}
		}
		if got := c.expr(n); got.Is("builtins.bool") && t.Is("builtins.bool") {
			k := c.Consts[n]
			return Default{At: e, Value: &k}
		}
	case *parser.Call: // UInt64(7)
		if of := c.static(n.Func); of.Class != nil && of.equal(t) && len(n.Args) == 1 && len(n.Keywords) == 0 {
			c.expr(n.Args[0])
			if k, constant := c.Consts[n.Args[0]]; constant && k.Known() {
				return Default{At: e, Value: &k}
			}
		}
		return c.computes(e, n.P, t)
	case *parser.Tuple:
		return c.computes(e, n.P, t)
	}
	c.Fail(e, "E_TYPE", "want a member, a method or a constant of type %s", t)
	return Default{}
}

// computes puts the expression of a default into a function of its own.
func (c *checker) computes(e parser.Expr, at parser.Pos, t Type) Default {
	f := &Func{Name: "default", User: true, Result: t, module: c.module, Def: &parser.FunctionDef{P: at, Name: "default", Args: &parser.Arguments{}, Body: []parser.Stmt{&parser.Return{P: at, Value: e}}}}
	c.defaults = append(c.defaults, f)
	return Default{At: e, Of: f}
}

func (c *checker) option(m *Method, o *parser.Keyword) {
	want := func(e parser.Expr, kinds ...string) string {
		k, ok := e.(*parser.Constant)
		if !ok || !slices.Contains(kinds, k.Kind) {
			c.Fail(e, syntax.Unsupported, "this value of %s is not supported yet", o.Arg)
		}
		if k.Kind == "str" {
			return k.Value.(string)
		}
		return k.Kind
	}
	switch {
	case o.Arg == "create":
		if m.Create = want(o.Value, "str"); !slices.Contains([]string{"allow", "require", "disallow"}, m.Create) {
			c.Fail(o.Value, "E_TYPE", "create is allow, require or disallow")
		}
	case o.Arg == "allow_actions":
		var list []parser.Expr
		switch v := o.Value.(type) {
		case *parser.List:
			list = v.Elts
		case *parser.Tuple:
			list = v.Elts
		}
		for _, e := range list {
			a := -1
			if member, ok := e.(*parser.Attribute); ok && c.expr(e).Is("algopy.OnCompleteAction") {
				a = slices.Index(Actions, member.Attr)
			} else {
				a = slices.Index(Actions, want(e, "str"))
			}
			if a < 0 || a == 3 || slices.Contains(m.Actions, a) {
				c.Fail(e, "E_ROUTE", "this action is unknown, given twice or never reaches the approval program")
			}
			m.Actions = append(m.Actions, a)
		}
		if len(list) == 0 {
			c.Fail(o.Value, "E_ROUTE", "want a list with at least one action")
		}
	case o.Arg == "name" && m.Title != "":
		if t := c.expr(o.Value); !t.Is("builtins.str") || !c.Consts[o.Value].Known() {
			c.Fail(o.Value, "E_TYPE", "the name must be a constant str")
		}
		m.Title = c.Consts[o.Value].Text
	case o.Arg == "validate_encoding" && m.Title != "":
		if v := want(o.Value, "str"); v != "args" && v != "unsafe_disabled" {
			c.Fail(o.Value, "E_TYPE", "validate_encoding is args or unsafe_disabled")
		} else {
			m.Unsafe = v == "unsafe_disabled"
		}
	case o.Arg == "default_args" && m.Title != "":
		d, ok := o.Value.(*parser.Dict)
		if !ok {
			c.Fail(o.Value, "E_TYPE", "want a dict of parameters")
		}
		m.Defaults = map[string]Default{}
		for i, k := range d.Keys {
			if k == nil {
				c.Fail(o.Value, "E_TYPE", "want the name of a parameter")
			}
			name := want(k, "str")
			p := slices.IndexFunc(m.Params, func(p Param) bool { return p.Name == name })
			if _, twice := m.Defaults[name]; p < 0 || twice {
				c.Fail(k, "E_NAME", "%s is no parameter or is given twice", name)
			}
			m.Defaults[name] = c.fallback(d.Values[i], m.Params[p].Type)
		}
	case o.Arg == "resource_encoding" && m.Title != "":
		if v := want(o.Value, "str"); v != "index" && v != "value" {
			c.Fail(o.Value, "E_TYPE", "resource_encoding is index or value")
		} else {
			m.Index = v == "index"
		}
	case o.Arg == "readonly" && m.Title != "":
		m.Readonly = want(o.Value, "True", "False") == "True"
	default:
		c.Fail(o, syntax.Unsupported, "the option %s is not supported yet", o.Arg)
	}
}

var (
	sections  = regexp.MustCompile(`^(Args|Arguments|Parameters|Params|Raises|Exceptions|Except|Attributes|Examples?|Returns|Yields):$`)
	fieldLine = regexp.MustCompile(`^:(param|arg|returns?|\w+)\b *(?:\w+ +)?(\w*) *: *(.*)$`)
	ruler     = regexp.MustCompile(`^ *---+ *$`)
	typeLine  = regexp.MustCompile(`^(\w+)(?: *: .*)?$`)
	argLine   = regexp.MustCompile(`^(\w+)(?: *\([^:]*\))?: *(.*)$`)
	returned  = regexp.MustCompile(`^([^:\s]+|[^:]*\]):`)
)

// numpy has the headings of the third style.
var numpy = map[string]bool{"Parameters": true, "Returns": true, "Raises": true, "Yields": true, "Notes": true, "Examples": true, "See Also": true, "References": true, "Warnings": true, "Other Parameters": true}

// describe reads a docstring: a text, then what it says about parameters and
// the result, in the style of Google, Sphinx or NumPy. The interface has no
// place for the rest, such as errors, notes and names that are no parameter.
func (c *checker) describe(doc string, m *Method) {
	m.Texts = map[string]string{}
	var text []string
	to, open, part := (*[]string)(nil), "", ""
	texts, named := map[string]*[]string{}, true
	set := func(name, words string) { // the last text of a parameter counts, but the first of the result
		to = &[]string{words}
		if _, again := texts[name]; name == "" && again || name != "" && !slices.ContainsFunc(m.Params, func(p Param) bool { return p.Name == name }) {
			return
		}
		texts[name] = to
	}
	more := func(line string) {
		if to != nil {
			*to = append(*to, line)
		}
	}
	end := func() {
		if part = strings.TrimRight(part, " "); part != "" {
			text, part = append(text, part), ""
		}
	}
	lines, margin, item := strings.Split(strings.TrimSpace(doc), "\n"), 0, 0
	left := len(doc) // of all lines but that of the quotes
	for _, l := range strings.Split(doc, "\n")[1:] {
		if t := strings.TrimLeft(l, " "); t != "" {
			left = min(left, len(l)-len(t))
		}
	}
	for i, raw := range lines {
		l, tail := strings.TrimSpace(raw), raw[len(strings.TrimRight(raw, " ")):]
		indent := len(raw) - len(strings.TrimLeft(raw, " "))
		if i+1 < len(lines) && ruler.MatchString(lines[i+1]) && numpy[l] { // a heading of NumPy
			end()
			open, to, margin = "numpy "+l, nil, len(lines[i+1])-len(strings.TrimLeft(lines[i+1], " "))
			continue
		}
		if strings.HasPrefix(open, "numpy ") {
			switch e := typeLine.FindStringSubmatch(l); {
			case l == "":
				more("")
			case strings.HasPrefix(l, "---"):
			case indent > margin:
				more(raw)
			case open == "numpy Parameters" && e != nil:
				set(e[1], "")
			case open == "numpy Returns":
				if named = false; texts[""] == nil {
					set("", "")
				} else {
					to = nil
				}
			default:
				to = nil
			}
			continue
		}
		switch f, s, e := fieldLine.FindStringSubmatch(l), sections.FindStringSubmatch(l), argLine.FindStringSubmatch(l); {
		case l == "":
			end()
			more("")
		case f != nil && (f[1] == "param" || f[1] == "arg"):
			end()
			set(f[2], f[3]+tail)
			open = "fields"
		case f != nil && strings.HasPrefix(f[1], "return"):
			end()
			set("", f[3]+tail)
			open = "fields"
		case f != nil || strings.HasPrefix(l, ":"):
			end()
			to, open = new([]string), "fields"
		case s != nil:
			end()
			open, to, margin, item = s[1], nil, indent, 0
			if slices.Contains([]string{"Arguments", "Parameters", "Params"}, open) {
				open = "Args"
			}
		case open != "" && open != "fields" && indent <= margin:
			open, to = "nothing", nil // a text behind the sections
		case open == "Args" && (item == 0 || indent <= item):
			if to, item = nil, indent; e != nil {
				set(e[1], e[2]+tail)
			}
		case open == "Returns" && to == nil:
			words := returned.ReplaceAllString(l, "") // the type is known
			set("", words+tail)
			named = words != l
		case open != "":
			more(raw)
		default:
			if part != "" { // what a line is indented more than the others stays
				l = " " + strings.Repeat(" ", indent-left) + l
			}
			if part += l + tail; i == 0 { // the first line stands alone
				end()
			}
		}
	}
	end()
	m.Desc = strings.Join(text, "\n")
	for name, t := range texts {
		if m.Texts[name] = flowing(*t, named || name != "" && !strings.HasPrefix(open, "numpy ")); name == "" {
			m.Returns = m.Texts[name]
		}
	}
}

// flowing makes one line of a text. Its lines after the first one lose the
// indent that they share, and so does what follows the name of a parameter.
func flowing(lines []string, named bool) string {
	if named && len(lines) > 1 {
		lines = append(lines[:1:1], cleaned(lines[1:])...)
	}
	return strings.TrimSpace(strings.Join(cleaned(lines), " "))
}

// cleaned is cleandoc of the module inspect of Python.
func cleaned(lines []string) []string {
	left := -1
	for _, l := range lines[1:] {
		if t := strings.TrimLeft(l, " "); t != "" && (left < 0 || len(l)-len(t) < left) {
			left = len(l) - len(t)
		}
	}
	out := []string{strings.TrimLeft(lines[0], " ")}
	for _, l := range lines[1:] {
		out = append(out, l[min(max(left, 0), len(l)):])
	}
	for len(out) > 0 && out[0] == "" {
		out = out[1:]
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return out
}
