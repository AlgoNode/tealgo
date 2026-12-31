package check

import (
	"strings"

	"github.com/AlgoNode/tealgo/algopy/syntax"
	"github.com/tamnd/gopapy/parser"
)

// State is one member of a contract that the ledger keeps: a key, or the
// common prefix of the keys of a map.
type State struct {
	Name, Key, Desc string
	Text            bool   // the key is a string of the source
	Proxy           bool   // declared with a class such as GlobalState
	Scope           string // global, local or box
	Map             bool
	Full            Type        // of the member
	Type            Type        // of the value
	KeyType         Type        // of a map
	Def             parser.Expr // the value that declares it
	Open            bool        // only its type is known so far
}

// Totals are the numbers of a StateTotals, or nil where it gives none.
type Totals [4]*int

var totals = []string{"global_uints", "global_bytes", "local_uints", "local_bytes"}

// totals reads the option state_totals of a contract.
func (c *checker) totals(e parser.Expr) (t Totals) {
	call, _ := e.(*parser.Call)
	var k *Class
	if call != nil {
		k, _ = c.entity(call.Func).(*Class)
	}
	if k == nil || k.Name != "algopy.StateTotals" {
		c.Fail(e, "E_TYPE", "want a StateTotals")
	}
	c.expr(call)
	for i, a := range c.Args[call] {
		if a == nil {
			continue
		}
		n := c.Consts[a].Int
		if n == nil || !n.IsUint64() || n.Uint64() > 64 {
			c.Fail(a, "E_SCHEMA", "%s is a number up to 64", totals[i])
		}
		x := int(n.Uint64())
		t[i] = &x
	}
	return t
}

// state declares a member by its first assignment.
func (c *checker) state(n *parser.Attribute, t Type, value parser.Expr) {
	s := &State{Name: n.Attr, Key: n.Attr, Text: true, Full: t, Type: t, Scope: "global", Def: value}
	if len(c.class.find(n.Attr)) > 0 {
		c.Fail(n, "E_NAME", "%s is already defined", n.Attr)
	}
	if !t.Proxy() {
		c.element(value, t)
	} else {
		s.Proxy = true
		call, ok := value.(*parser.Call)
		if !ok || c.Calls[Op{call, 0}] == nil || !strings.HasSuffix(c.Calls[Op{call, 0}].Name, ".__init__") {
			c.Fail(value, syntax.Unsupported, "a member needs %s(...) here", strings.TrimPrefix(t.Class.Name, "algopy."))
		}
		name := strings.TrimPrefix(t.Class.Name, "algopy.")
		s.Map = strings.HasSuffix(name, "Map")
		s.Scope = map[string]string{"L": "local", "B": "box", "G": "global"}[name[:1]]
		switch {
		case s.Map:
			s.KeyType, s.Type = t.Args[0], t.Args[1]
		case name == "BoxRef":
			s.Type = c.Bytes
		default:
			s.Type = t.Args[0]
		}
		f := c.Calls[Op{call, 0}]
		for i, a := range c.Args[call] {
			p := f.Params[i].Name
			if a == nil || p != "key" && p != "key_prefix" && p != "description" {
				continue
			}
			k, constant := c.Consts[a]
			if !constant || !k.Known() {
				c.Fail(a, "E_TYPE", "the key of a member must be a constant")
			}
			if p == "description" {
				s.Desc = k.Text
			} else {
				s.Key, s.Text = k.Text, k.Type.Is("builtins.str")
			}
		}
	}
	c.element(value, s.Type)
	if s.Map {
		c.element(value, s.KeyType)
	}
	for _, o := range c.class.states() {
		// One that only has a type so far is the same member, or gets its key later.
		if o.Key == s.Key && o.Scope == s.Scope && !o.Map && !s.Map && !(o.Open && o.Proxy) {
			c.Fail(n, "E_SCHEMA", "%s has the key of %s", s.Name, o.Name)
		}
	}
	if len(s.Key) > 64 {
		c.Fail(n, "E_SCHEMA", "a key has at most 64 bytes")
	}
	c.class.Contract.States = append(c.class.Contract.States, s)
}
