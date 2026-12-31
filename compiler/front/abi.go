package front

import (
	"crypto/sha512"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/ir"
)

var wireName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*$`)

// methodName is the rule for methods and events. A name can start with underscores,
// such as __postInit of Solidity. They stay in the selector and in the published
// name.
func methodName(name string) bool {
	return wireName.MatchString(strings.TrimLeft(name, "_"))
}

// selector returns the first four bytes of SHA-512/256 over the signature.
func selector(signature string) string {
	sum := sha512.Sum512_256([]byte(signature))
	return string(sum[:4])
}

type abiParser struct {
	s  string
	at int
}

func (p *abiParser) eat(prefix string) bool {
	if strings.HasPrefix(p.s[p.at:], prefix) {
		p.at += len(prefix)
		return true
	}
	return false
}

// word reads one lowercase type name and its digits.
func (p *abiParser) word() string {
	start := p.at
	for p.at < len(p.s) && (p.s[p.at] >= 'a' && p.s[p.at] <= 'z' || p.s[p.at] >= '0' && p.s[p.at] <= '9') {
		p.at++
	}
	return p.s[start:p.at]
}

var abiTransactions = map[string]bool{"txn": true, "pay": true, "axfer": true, "appl": true, "acfg": true, "afrz": true, "keyreg": true}
var abiReferences = map[string]bool{"account": true, "application": true, "asset": true}

// shape describes the smallest ARC-4 encoding of a type.
type shape struct {
	size          uint64
	dynamic, flag bool
}

// maxValue is the longest AVM byte value. Larger sizes only need to stay larger.
const maxValue = 4096

// tupleShape also returns the place of each member.
func tupleShape(members []shape) (shape, []place, error) {
	var out shape
	var places []place
	at := uint64(0)    // end of the heads so far
	flags := uint64(0) // adjacent bools share bytes
	for _, m := range members {
		if m.flag {
			if flags%8 == 0 {
				out.size++
				at++
			}
			places = append(places, place{at - 1, flags % 8})
			flags++
			continue
		}
		flags = 0
		places = append(places, place{at: at})
		out.size += m.size
		if m.dynamic {
			out.size, out.dynamic = out.size+2, true
			at += 2
		} else {
			at += m.size
		}
	}
	return out, places, out.check()
}

func (s shape) check() error {
	if s.size > maxValue {
		return fmt.Errorf("a value needs at least %d bytes, more than %d", s.size, maxValue)
	}
	return nil
}

// scalarShape describes a wire type that is no array or tuple.
func scalarShape(name string) (s shape, ok bool) {
	switch name {
	case "bool":
		return shape{size: 1, flag: true}, true
	case "address":
		return shape{size: 32}, true
	case "string":
		return shape{size: 2, dynamic: true}, true
	}
	bits, ok := width(ir.Type(name))
	return shape{size: bits / 8}, ok
}

func (p *abiParser) wire(inputs bool) (shape, error) {
	var out shape
	switch {
	case p.eat("("):
		var members []shape
		for {
			m, err := p.wire(false)
			if err != nil {
				return out, err
			}
			members = append(members, m)
			if p.eat(")") {
				break
			}
			if !p.eat(",") {
				return out, fmt.Errorf("malformed tuple at byte %d", p.at)
			}
		}
		var err error
		if out, _, err = tupleShape(members); err != nil {
			return out, err
		}
	default:
		name := p.word()
		if inputs && (abiReferences[name] || abiTransactions[name]) {
			return shape{size: 1}, nil
		}
		var ok bool
		if out, ok = scalarShape(name); !ok {
			return out, fmt.Errorf("unsupported wire type %q", name)
		}
	}
	for p.eat("[") {
		if p.eat("]") {
			out, _ = out.array(0)
			continue
		}
		digits := p.word()
		n, err := strconv.ParseUint(digits, 10, 16)
		if err != nil || n == 0 || strconv.FormatUint(n, 10) != digits || !p.eat("]") {
			return out, fmt.Errorf("invalid array length %q", digits)
		}
		if out, err = out.array(n); err != nil {
			return out, err
		}
	}
	return out, nil
}

// checkSignature accepts exactly the canonical signatures and returns the wire
// name.
func checkSignature(s string) (string, error) {
	open := strings.IndexByte(s, '(')
	if open < 0 || !methodName(s[:open]) {
		return "", fmt.Errorf("malformed method signature %q", s)
	}
	p := &abiParser{s: s, at: open + 1}
	var slots []shape // transactions come from the group instead
	transactions := 0
	if !p.eat(")") {
		for {
			start := p.at
			arg, err := p.wire(true)
			if err != nil {
				return "", err
			}
			if abiTransactions[s[start:p.at]] {
				transactions++
			} else {
				slots = append(slots, arg)
			}
			if p.eat(")") {
				break
			}
			if !p.eat(",") {
				return "", fmt.Errorf("malformed method signature %q", s)
			}
		}
	}
	if transactions > 15 {
		return "", fmt.Errorf("%d transaction arguments, at most 15 can precede a call", transactions)
	}
	if len(slots) > 15 {
		if _, _, err := tupleShape(slots[14:]); err != nil {
			return "", err
		}
	}
	if s[p.at:] != "void" {
		if _, err := p.wire(false); err != nil {
			return "", err
		}
		if p.at != len(s) {
			return "", fmt.Errorf("malformed method signature %q", s)
		}
	}
	return s[:open], nil
}
