package check

import (
	"maps"
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/algopy/syntax"
	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/tamnd/gopapy/parser"
)

// Source is one file or directory that an import names.
type Source struct {
	Name    string // for messages
	Text    []byte
	Main    bool // the source that is compiled, which others can import
	Package bool // a directory, whose text is that of its __init__.py
}

// Loader finds a module by its full name, such as a.b.c.
type Loader func(module string) (Source, bool)

// module holds what the names of a file mean: *Class, []*Func, *module,
// *Const, *Type or alias. A nil value belongs to a name that only tools need.
type module struct {
	name  string // of our own declarations, empty for a source
	names map[string]any

	full    string         // name of a source for its imports
	pack    string         // package that relative imports start from
	pending                // what is not declared yet
	typing  map[string]any // names that exist only for the types
	stars   []star
	later   []parser.Stmt      // under if TYPE_CHECKING
	subs    map[string]*module // the modules of a package that are loaded
	all     []string           // what a star gives, if the source says so
	listed  bool
}

// alias is a name from another module. It is looked up when it is used,
// because two modules can import each other.
type alias struct {
	from *module
	name string
}

type star struct {
	from *module
	at   any
}

// get finds a name of a module.
func (m *module) get(name string) any { return m.look(name, 0) }

func (m *module) look(name string, deep int) any {
	if deep > 100 { // two names that only mean each other
		return nil
	}
	if v, ok := m.names[name]; ok {
		if a, ok := v.(alias); ok {
			return a.from.look(a.name, deep+1)
		}
		return v
	}
	if s, ok := m.subs[name]; ok {
		return s
	}
	for _, s := range m.stars {
		if s.from.gives(name) {
			if v := s.from.look(name, deep+1); v != nil {
				return v
			}
		}
	}
	if a, ok := m.typing[name].(alias); ok {
		return a.from.look(a.name, deep+1)
	}
	return m.typing[name]
}

// gives reports whether a star takes a name.
func (m *module) gives(name string) bool {
	if m.listed {
		return slices.Contains(m.all, name)
	}
	return !strings.HasPrefix(name, "_")
}

// within runs a step with the names of another module.
func (c *checker) within(m *module, step func()) {
	defer func(m *module, vars map[string]Type, fn *Func, scope map[string]any) {
		c.module, c.vars, c.fn, c.scope = m, vars, fn, scope
	}(c.module, c.vars, c.fn, c.scope)
	if m != c.module {
		c.module, c.vars, c.fn, c.scope = m, nil, nil, nil
	}
	step()
}

// load reads a module and the packages around it, once.
func (c *checker) load(at any, full string) *module {
	var m, outer *module
	for i := 0; i <= len(full); i++ {
		if i < len(full) && full[i] != '.' {
			continue
		}
		if m = c.one(full[:i]); m == nil {
			c.Fail(at, syntax.Unsupported, "imports of %s need its source, which is not there", full[:i])
		}
		if outer != nil && outer.name == "" {
			outer.subs[m.full[strings.LastIndex(m.full, ".")+1:]] = m
		}
		outer = m
	}
	return m
}

// one reads a module whose package is known, or returns nil.
func (c *checker) one(full string) *module {
	if m, ok := c.library[full]; ok {
		return m
	}
	if m, ok := c.loaded[full]; ok || c.loader == nil {
		if m != nil && m == c.order[0] {
			c.main()
		}
		return m
	}
	s, ok := c.loader(full)
	if !ok {
		return nil
	}
	if s.Main {
		c.loaded[full] = c.order[0]
		c.main()
		return c.order[0]
	}
	m := c.enter(full, s.Package)
	if s.Name == "" { // a directory without a source
		return m
	}
	body, err := c.File.Add(s.Name, s.Text)
	if err != nil {
		c.Report(avm.Span{Start: syntax.Offset(err)}, "E_PARSE", "%s", err)
		return m
	}
	c.within(m, func() { c.tops(body) })
	return m
}

func (c *checker) enter(full string, pack bool) *module {
	m := &module{names: map[string]any{}, full: full, pack: full, subs: map[string]*module{}, typing: map[string]any{}}
	if !pack {
		m.pack = full[:max(strings.LastIndex(full, "."), 0)]
	}
	c.loaded[full] = m
	c.order = append(c.order, m)
	return m
}

// target gives [a, b] = x the form of (a, b) = x, which is the same.
func target(e parser.Expr) parser.Expr {
	if l, ok := e.(*parser.List); ok {
		e = &parser.Tuple{P: l.P, Elts: l.Elts}
	}
	if t, ok := e.(*parser.Tuple); ok {
		for i, x := range t.Elts {
			t.Elts[i] = target(x)
		}
	}
	return e
}

// tops reads the statements of a module, then the modules that its functions
// import.
func (c *checker) tops(body []parser.Stmt) {
	syntax.Walk(body, func(node any) {
		switch n := node.(type) {
		case *parser.Assign:
			for i, to := range n.Targets {
				n.Targets[i] = target(to)
			}
		case *parser.For:
			n.Target = target(n.Target)
		}
	})
	for i, s := range body {
		c.Guard(func() {
			if text(s) == nil || i > 0 {
				c.top(s, &c.module.pending)
			}
		})
	}
	// PuyaPy knows these names too, but the program runs without them. So a
	// module can import one here that needs it.
	c.typing = true
	for _, s := range c.module.later {
		switch s.(type) {
		case *parser.Import, *parser.ImportFrom:
			c.Guard(func() { c.top(s, &c.module.pending) })
		}
	}
	c.typing = false
	syntax.Walk(body, func(node any) {
		c.Guard(func() {
			switch n := node.(type) {
			case *parser.Import:
				for _, a := range n.Names {
					c.load(a, a.Name)
				}
			case *parser.ImportFrom:
				c.source(n)
			}
		})
	})
}

// source finds the module behind "from".
func (c *checker) source(n *parser.ImportFrom) *module {
	name := n.Module
	if n.Level > 0 {
		pack := strings.Split(c.module.pack, ".")
		if c.module.pack == "" || n.Level > len(pack) {
			c.Fail(n, "E_NAME", "there is no package for this import")
		}
		name = strings.Join(append(pack[:len(pack)-n.Level+1], strings.Fields(n.Module)...), ".")
	}
	return c.load(n, name)
}

// bind gives a name to something from another module: in a function, for the
// types only, or in the module.
func (c *checker) bind(at any, name string, v any) {
	switch {
	case c.fn != nil:
		if _, twice := c.vars[name]; twice {
			c.Fail(at, "E_NAME", "%s is already defined", name)
		}
		c.scope[name] = v
	case c.typing:
		c.module.typing[name] = v
	default:
		if old, twice := c.module.names[name]; twice && same(old, v) {
			return // import algopy, algopy.arc4
		}
		c.define(at, name, v)
	}
}

// same reports whether two names stand for one thing.
func same(a, b any) bool {
	for _, v := range []*any{&a, &b} {
		if x, ok := (*v).(alias); ok {
			if found := x.from.get(x.name); found != nil {
				*v = found
			}
		}
	}
	return equal(a, b)
}

func (c *checker) imports(a *parser.Alias) {
	m := c.load(a, a.Name)
	first, _, _ := strings.Cut(a.Name, ".")
	if a.Asname == "" {
		c.bind(a, first, c.one(first))
	} else {
		c.bind(a, a.Asname, m)
	}
}

func (c *checker) importsFrom(n *parser.ImportFrom) {
	from := c.source(n)
	for _, a := range n.Names {
		if a.Name == "*" {
			switch {
			case c.fn != nil:
				c.Fail(a, "E_TYPE", "a function cannot import with a star")
			case from.name != "": // our own declarations
				maps.Copy(c.module.names, from.names)
			default:
				c.module.stars = append(c.module.stars, star{from, a})
			}
			continue
		}
		name := a.Asname
		if name == "" {
			name = a.Name
		}
		if from.name != "" {
			v, ok := from.names[a.Name]
			if !ok {
				c.Fail(a, syntax.Unsupported, "%s.%s is not supported yet", from.name, a.Name)
			}
			c.bind(a, name, v)
			continue
		}
		if from.get(a.Name) == nil {
			if sub := c.one(strings.TrimPrefix(from.full+"."+a.Name, ".")); sub != nil {
				from.subs[a.Name] = sub
				c.bind(a, name, sub)
				continue
			}
		}
		c.named = append(c.named, named{alias{from, a.Name}, a})
		c.bind(a, name, alias{from, a.Name})
	}
}

// named is an import whose name has to exist when all modules are read.
type named struct {
	alias
	at any
}

// settle reports imports of unknown names, and names that two imports with a
// star give to different things.
func (c *checker) settle() {
	for _, n := range c.named {
		if _, tool := n.from.names[n.name]; n.from.get(n.name) == nil && !tool {
			c.Report(n.at, "E_NAME", "the module %s has no name %s", n.from.full, n.name)
		}
	}
	for _, m := range c.order {
		for _, s := range m.stars {
			for _, name := range s.from.public() {
				if v := m.get(name); !equal(v, s.from.get(name)) {
					c.Report(s.at, "E_NAME", "%s is already defined", name)
				}
			}
		}
	}
}

// public lists the names that a star takes.
func (m *module) public() []string {
	all, seen := map[string]bool{}, map[*module]bool{}
	var add func(from *module, gives func(string) bool)
	add = func(from *module, gives func(string) bool) {
		if seen[from] {
			return
		}
		seen[from] = true
		on := func(name string) bool { return gives(name) && from.gives(name) }
		for name := range from.names {
			if on(name) {
				all[name] = true
			}
		}
		for _, s := range from.stars {
			add(s.from, on)
		}
	}
	add(m, func(string) bool { return true })
	return slices.Sorted(maps.Keys(all))
}

func equal(a, b any) bool {
	x, ok := a.([]*Func)
	if !ok {
		_, other := b.([]*Func)
		return !other && a == b
	}
	y, ok := b.([]*Func)
	return ok && slices.Equal(x, y)
}

// exports reads __all__, the names for an import with a star.
func (c *checker) exports(value parser.Expr) {
	var list []parser.Expr
	switch v := value.(type) {
	case *parser.List:
		list = v.Elts
	case *parser.Tuple:
		list = v.Elts
	default:
		c.Fail(value, syntax.Unsupported, "__all__ needs a list of names")
	}
	c.module.listed = true
	for _, e := range list {
		k, _ := e.(*parser.Constant)
		if k == nil || k.Kind != "str" {
			c.Fail(e, syntax.Unsupported, "__all__ needs a list of names")
		}
		c.module.all = append(c.module.all, k.Value.(string))
	}
}
