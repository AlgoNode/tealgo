package check

import (
	"github.com/AlgoNode/tealgo/algopy/syntax"
	"github.com/tamnd/gopapy/parser"
)

func (c *checker) define(node any, name string, v any) {
	if _, twice := c.module.names[name]; twice {
		c.Fail(node, "E_NAME", "%s is already defined", name)
	}
	c.module.names[name] = v
}

// pending holds the classes and functions of a source until all names are known.
type pending struct {
	classes   []*parser.ClassDef
	functions []*parser.FunctionDef
}

// declare finds what the names of a module stand for, after tops.
func (c *checker) declare() {
	p := c.module.pending
	for _, d := range p.classes { // functions can have them as types
		if k, ok := c.module.names[d.Name].(*Class); ok {
			c.Guard(func() { c.fields(k) })
		}
	}
	for _, d := range p.functions {
		c.Guard(func() {
			f := c.signature(d, nil)
			if !c.declares {
				if len(d.DecoratorList) != 1 {
					c.Fail(d, "E_TYPE", "%s needs the decorator algopy.subroutine or algopy.logicsig and no other", d.Name)
				}
				name, options := c.decorator(d.DecoratorList[0])
				switch name {
				case "algopy.subroutine":
					c.inline(f, options)
				case "algopy.logicsig":
					c.signs(f, options)
				default:
					c.Fail(d, "E_TYPE", "%s needs the decorator algopy.subroutine or algopy.logicsig", d.Name)
				}
				c.Functions = append(c.Functions, f)
			}
			forms, _ := c.module.names[d.Name].([]*Func)
			c.module.names[d.Name] = append(forms, f)
		})
	}
	for _, d := range p.classes {
		c.Guard(func() {
			k, _ := c.module.names[d.Name].(*Class)
			if !c.declares {
				if k != nil && k.Contract != nil {
					c.contract(k, d)
				}
				return
			}
			for _, s := range d.Body {
				switch n := s.(type) {
				case *parser.FunctionDef:
					f := c.signature(n, k)
					f.Property = len(n.DecoratorList) == 1 && n.DecoratorList[0].(*parser.Name).Id == "property"
					k.Members[n.Name] = append(k.Members[n.Name], f)
				case *parser.AnnAssign: // a value of the class itself
					name := n.Target.(*parser.Name).Id
					f := &Func{Name: k.Name + "." + name, Class: k, Property: true, Result: c.annotation(n.Annotation, nil)}
					if v := n.Value.(*parser.Constant); v.Kind == "str" {
						f.Code = v.Value.(string)
					} else {
						c.literal(v)
						f.Number = c.Consts[v].Int
					}
					k.Members[name] = []*Func{f}
				case *parser.ExprStmt:
					if t := text(n); t != nil {
						k.Choice = *t
					}
				}
			}
			c.choices(k)
			c.expand(k)
		})
	}
}

// top reads one statement of a module.
func (c *checker) top(s parser.Stmt, p *pending) {
	switch n := s.(type) {
	case *parser.Import:
		for _, a := range n.Names {
			c.imports(a)
		}
	case *parser.ImportFrom:
		c.importsFrom(n)
	case *parser.ClassDef:
		k := &Class{Name: c.qualified(n.Name), Members: map[string][]*Func{}}
		for _, p := range n.TypeParams {
			k.Params = append(k.Params, p.(*parser.TypeVar).Name)
		}
		if c.declares && len(n.Bases) > 0 {
			k.Base.Class, _ = c.entity(n.Bases[0]).(*Class)
			if of, ok := n.Bases[0].(*parser.Subscript); ok {
				k.Base = c.annotation(of, k.Params)
			}
		} else if !c.declares {
			c.bases(k, n)
		}
		c.define(n, n.Name, k)
		p.classes = append(p.classes, n)
	case *parser.FunctionDef:
		if _, again := c.module.names[n.Name]; !again || !c.declares {
			c.define(n, n.Name, []*Func{})
		}
		p.functions = append(p.functions, n)
	case *parser.Assign:
		for _, t := range n.Targets {
			name, ok := t.(*parser.Name)
			if !ok {
				c.Fail(t, "E_TYPE", "a module can only set names")
			}
			if name.Id == "__all__" {
				c.module.all = nil
				c.exports(n.Value)
			} else {
				c.set(n, name.Id, n.Value)
			}
		}
	case *parser.AnnAssign:
		name, ok := n.Target.(*parser.Name)
		if !ok || n.Value == nil {
			c.Fail(n, "E_TYPE", "a module can only set names to constants")
		}
		c.set(n, name.Id, n.Value)
		note, _ := n.Annotation.(*parser.Subscript)
		of := n.Annotation
		if note != nil {
			of = note.Value
		}
		want, _ := c.entity(of).(*Class)
		k, constant := c.module.names[name.Id].(*Const)
		switch {
		case want != nil && want.Name == "typing.TypeAlias" && !constant:
		case want == nil || !constant:
			c.Fail(n, "E_TYPE", "want a constant with its type, or an alias")
		case want.Name == "typing.Final" && note != nil:
			want, _ = c.entity(note.Slice).(*Class)
			fallthrough
		default:
			if want == nil || want.Name != "typing.Final" && !k.Type.under(want) && (want.Name != "typing.LiteralString" || !k.Type.Is("builtins.str")) {
				c.Fail(n.Value, "E_TYPE", "the constant is %s", k.Type)
			}
		}
	case *parser.AugAssign:
		if name, ok := n.Target.(*parser.Name); !ok || name.Id != "__all__" || n.Op != "Add" {
			c.Fail(n, "E_TYPE", "a constant cannot change")
		}
		c.exports(n.Value)
	case *parser.If:
		c.expr(n.Test)
		k, ok := c.Consts[n.Test]
		if !ok {
			c.Fail(n.Test, "E_TYPE", "a module can only test constants")
		}
		body := n.Orelse
		if k.True() {
			body = n.Body
		} else if c.entity(n.Test) == c.library["typing"].names["TYPE_CHECKING"] {
			c.module.later = append(c.module.later, n.Body...)
		}
		for _, s := range body {
			c.Guard(func() { c.top(s, p) })
		}
	case *parser.Pass:
	default:
		if text(s) == nil { // a text says something to readers
			c.Fail(s, "E_TYPE", "a module cannot have this statement")
		}
	}
}

// set gives a name of the module to a constant or to a type.
func (c *checker) set(at any, name string, value parser.Expr) {
	switch v := value.(type) {
	case *parser.Name, *parser.Attribute:
		switch k := c.entity(v).(type) {
		case *Class, *Type:
			c.define(at, name, k)
			return
		}
	case *parser.Subscript:
		if _, ok := c.entity(v.Value).(*Class); ok {
			t := c.annotation(v, nil)
			c.define(at, name, &t)
			return
		}
	}
	c.expr(value)
	k, ok := c.Consts[value]
	if !ok {
		c.Fail(value, "E_TYPE", "%s must be a constant", name)
	}
	if old, ok := c.module.names[name].(*Const); ok && old.Type.equal(k.Type) {
		c.module.names[name] = &k // functions see the last value, as in Python
		return
	}
	c.define(at, name, &k)
}

// inline reads the options of a subroutine.
func (c *checker) inline(f *Func, options []*parser.Keyword) {
	for _, o := range options {
		k, _ := o.Value.(*parser.Constant)
		if o.Arg != "inline" || k == nil || k.Kind != "True" && k.Kind != "False" && k.Value != "auto" {
			c.Fail(o, "E_TYPE", "the only option is inline, with True, False or \"auto\"")
		}
		if on := k.Kind == "True"; k.Kind != "str" {
			f.Inline = &on
		}
	}
}

func (c *checker) qualified(name string) string {
	if c.module.name == "" {
		return name
	}
	return c.module.name + "." + name
}

// text returns the string of a docstring.
func text(s parser.Stmt) *string {
	if n, ok := s.(*parser.ExprStmt); ok {
		if k, ok := n.Value.(*parser.Constant); ok && k.Kind == "str" {
			t := k.Value.(string)
			return &t
		}
	}
	return nil
}

// entity returns what a name or a member of a module stands for, or nil for a
// value and for a name that is not known.
func (c *checker) entity(e parser.Expr) any {
	switch n := e.(type) {
	case *parser.Name:
		if _, local := c.vars[n.Id]; local {
			return nil
		}
		if v, ok := c.scope[n.Id]; ok {
			if a, ok := v.(alias); ok {
				return a.from.get(a.name)
			}
			return v
		}
		if v := c.module.get(n.Id); v != nil {
			return v
		}
		if b := c.library["builtins"]; b != nil {
			return b.names[n.Id]
		}
	case *parser.Attribute:
		if m, ok := c.entity(n.Value).(*module); ok {
			v := m.get(n.Attr)
			if _, tool := m.names[n.Attr]; v == nil && !tool {
				if m.name == "" {
					c.Fail(e, "E_NAME", "the module %s has no name %s", m.full, n.Attr)
				}
				c.Fail(e, syntax.Unsupported, "%s.%s is not supported yet", m.name, n.Attr)
			}
			return v
		}
	}
	return nil
}
