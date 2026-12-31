package check

import (
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/avm"
)

// words finds the places in the name of a field where a new word starts.
var words = regexp.MustCompile(`([a-z0-9])([A-Z])|([A-Z])([A-Z][a-z])`)

// Snake gives the name of a field in Python, as in config_asset_url.
func Snake(field string) string {
	return strings.ToLower(words.ReplaceAllString(field, "${1}${3}_${2}${4}"))
}

// resource gives the class of the fields that hold more than a number.
var resource = map[string]string{"XferAsset": "Asset", "ConfigAsset": "Asset", "FreezeAsset": "Asset", "CreatedAssetID": "Asset", "Assets": "Asset",
	"ApplicationID": "Application", "CreatedApplicationID": "Application", "CurrentApplicationID": "Application", "Applications": "Application",
	"TypeEnum": "TransactionType", "OnCompletion": "OnCompleteAction"}

// expand declares a member for each field of an operation. The declaration of
// all of them has the operation with a * in the place of the field, Any for the
// type, and a name that ends with an underscore. A member that has its own
// declaration keeps it.
func (c *checker) expand(k *Class) {
	for name, forms := range maps.Clone(k.Members) {
		if !strings.HasSuffix(name, "_") || strings.HasPrefix(name, "__") {
			continue
		}
		delete(k.Members, name)
		for _, all := range forms {
			op, _, _ := strings.Cut(all.Code, " ")
			for _, field := range slices.Sorted(maps.Keys(avm.Ops[op].Codes)) {
				f, member := *all, strings.TrimPrefix(name, "_")+Snake(field)
				if k.Members[member] != nil {
					continue
				}
				value := c.held(op, field)
				f.Name, f.Code = k.Name+"."+member, strings.ReplaceAll(all.Code, "*", field)
				f.Result = c.any(all.Result, value)
				f.Params = slices.Clone(all.Params)
				for i := range f.Params {
					f.Params[i].Type = c.any(f.Params[i].Type, c.settable(field, value))
				}
				k.Members[member] = []*Func{&f}
			}
		}
	}
}

// held gives the class of the values of a field.
func (c *checker) held(op, field string) Type {
	class := map[string]string{"uint64": "UInt64", "address": "Account"}[avm.Ops[op].Types[field]]
	switch {
	case avm.Ops[op].Types[field] == "bool":
		return c.builtin("bool")
	case resource[field] != "":
		class = resource[field]
	case class == "":
		class = "Bytes"
	}
	return Type{Class: c.library["algopy"].names[class].(*Class)}
}

// settable gives what a field of an inner transaction takes.
func (c *checker) settable(field string, t Type) Type {
	number := Type{Args: []Type{{Class: c.library["algopy"].names["UInt64"].(*Class)}, c.builtin("int")}}
	switch {
	case t.Is("algopy.Bytes"):
		return Type{Args: []Type{{Class: c.library["algopy"].names["BytesBacked"].(*Class)}, c.builtin("bytes")}}
	case (t.Is("algopy.Asset") || t.Is("algopy.Application")) && !strings.HasSuffix(field, "s"):
		return Type{Args: []Type{t, number}}
	case t.Is("algopy.Account"), t.Is("builtins.bool"):
		return t
	}
	return number
}

// any puts a type in the place of Any.
func (c *checker) any(t, value Type) Type {
	if t.Is("typing.Any") {
		return value
	}
	args := slices.Clone(t.Args)
	for i, a := range args {
		args[i] = c.any(a, value)
	}
	t.Args = args
	return t
}

// Choice reports whether t is a class whose values are the names of the fields
// of an operation. They exist only while compiling.
func (t Type) Choice() bool { return t.Class != nil && t.Class.Choice != "" }

// choices declares the values of a class like op.EC. Its text is the operation.
func (c *checker) choices(k *Class) {
	if k.Choice == "" {
		return
	}
	for field := range avm.Ops[k.Choice].Codes {
		k.Members[field] = []*Func{{Name: k.Name + "." + field, Class: k, Property: true, Result: Type{Class: k}}}
	}
}

// Operations gives the declared forms of all functions and members of
// algopy.op by name, as in GTxn.sender. The values of a Choice are not among
// them.
func Operations() map[string][]*Func {
	all := map[string][]*Func{}
	for name, v := range library()["algopy.op"].names {
		switch v := v.(type) {
		case []*Func:
			all[name] = v
		case *Class:
			if v.Choice == "" && strings.HasPrefix(v.Name, "algopy.op.") {
				for member, forms := range v.Members {
					all[name+"."+member] = forms
				}
			}
		}
	}
	return all
}
