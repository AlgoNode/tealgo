package compiler

import (
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"math/big"
	"math/bits"
	"slices"
	"strings"
)

// The accounts and the application of the calls in these tests.
var (
	caller = strings.Repeat("\x11", 32)
	itself = strings.Repeat("\x22", 32)
)

// state is what an application stores. Local state exists after an opt-in.
type state struct {
	global map[string]any
	local  map[string]map[string]any
	boxes  map[string]string
}

func (s state) clone() state {
	c := state{maps.Clone(s.global), map[string]map[string]any{}, maps.Clone(s.boxes)}
	for who, values := range s.local {
		c.local[who] = maps.Clone(values)
	}
	return c
}

// chain is what a machine knows of the ledger. Without fields it runs a NoOp
// call of an application that exists.
type chain struct {
	state
	fields map[string]any   // of the transaction and the ledger, by name
	group  []map[string]any // the transactions before the call
	inner  []string         // fields of the inner transactions, one line for each
	sent   []string         // the submitted ones
	failed bool
}

// named reads a field of the call or a global one.
func (m *machine) named(op, name string, args int) any {
	if v, ok := m.fields[name]; ok {
		return v
	}
	all := map[string]any{"NumAppArgs": uint64(args), "OnCompletion": uint64(0), "ApplicationID": uint64(5), "Sender": caller, "GroupIndex": uint64(len(m.group)),
		"Fee": uint64(1000), "RekeyTo": strings.Repeat("\x00", 32), "ZeroAddress": strings.Repeat("\x00", 32), "CurrentApplicationAddress": itself, "CreatorAddress": caller}
	v, ok := all[name]
	if !ok {
		m.t.Fatalf("no field %s %s", op, name)
	}
	return v
}

// account reads the name of an account and requires local state if asked.
func (m *machine) account(joined bool) string {
	who := caller
	if v := m.pop(); v != uint64(0) {
		who = v.(string)
		must(len(who) == 32)
	}
	if joined {
		must(m.local[who] != nil)
	}
	return who
}

// maybe pushes a value and whether it exists.
func (m *machine) maybe(v any, ok bool) {
	if !ok {
		v = uint64(0)
	}
	m.push(v, flag(ok))
}

func (m *machine) box() string {
	key := m.text()
	must(len(key) > 0 && len(key) <= 64)
	return key
}

// onChain runs an instruction that small programs without state do not need.
func (m *machine) onChain(op string, imm []string) bool {
	wide := func(hi, lo uint64) *big.Int {
		n := new(big.Int).SetUint64(hi)
		return n.Or(n.Lsh(n, 64), new(big.Int).SetUint64(lo))
	}
	power := func() *big.Int {
		y, x := m.word(), m.word()
		must(x != 0 || y != 0)
		if x > 1 {
			must(y < 128)
		}
		n := new(big.Int).Exp(new(big.Int).SetUint64(x), new(big.Int).SetUint64(y), nil)
		must(n.BitLen() <= 128)
		return n
	}
	split := func(n *big.Int) (uint64, uint64) {
		return new(big.Int).Rsh(n, 64).Uint64(), new(big.Int).And(n, new(big.Int).SetUint64(1<<64-1)).Uint64()
	}
	if m.global == nil {
		m.state = state{map[string]any{}, map[string]map[string]any{caller: {}}, map[string]string{}}
	}
	switch op {
	case "app_global_get_ex":
		key, id := m.text(), m.word()
		must(id == 0)
		v, ok := m.global[key]
		m.maybe(v, ok)
	case "app_global_put":
		v, key := m.pop(), m.text()
		m.global[key] = v
	case "app_global_del":
		delete(m.global, m.text())
	case "app_local_get_ex":
		key, id := m.text(), m.word()
		must(id == 0)
		v, ok := m.local[m.account(true)][key]
		m.maybe(v, ok)
	case "app_local_put":
		v, key := m.pop(), m.text()
		m.local[m.account(true)][key] = v
	case "app_local_del":
		key := m.text()
		delete(m.local[m.account(true)], key)
	case "box_get":
		v, ok := m.boxes[m.box()]
		m.push(v, flag(ok))
	case "box_len":
		v, ok := m.boxes[m.box()]
		m.push(uint64(len(v)), flag(ok))
	case "box_put":
		v, key := m.text(), m.box()
		old, ok := m.boxes[key]
		must(!ok || len(old) == len(v))
		m.boxes[key] = v
	case "box_create":
		n, key := m.word(), m.box()
		old, ok := m.boxes[key]
		must(n <= 32768 && (!ok || uint64(len(old)) == n))
		if !ok {
			m.boxes[key] = strings.Repeat("\x00", int(n))
		}
		m.push(flag(!ok))
	case "box_del":
		key := m.box()
		_, ok := m.boxes[key]
		delete(m.boxes, key)
		m.push(flag(ok))
	case "box_extract":
		n, from, key := m.word(), m.word(), m.box()
		v, ok := m.boxes[key]
		must(ok && n <= 4096)
		m.push(cutOf(v, from, n))
	case "box_replace":
		part, from, key := m.text(), m.word(), m.box()
		v, ok := m.boxes[key]
		must(ok)
		cutOf(v, from, uint64(len(part)))
		m.boxes[key] = v[:from] + part + v[from+uint64(len(part)):]
	case "gtxns":
		i := m.word()
		must(i < uint64(len(m.group)))
		v, ok := m.group[i][imm[0]]
		if !ok {
			m.t.Fatal("no field ", imm[0])
		}
		m.push(v)
	case "arg_0":
		must(len(m.args) > 0)
		m.push(m.args[0])
	case "itxn_begin":
		m.inner = []string{""}
	case "itxn_next":
		m.inner = append(m.inner, "")
	case "itxn_field":
		text := ""
		switch v := m.pop().(type) {
		case uint64:
			text = new(big.Int).SetUint64(v).String()
		case string:
			text = "0x" + hex.EncodeToString([]byte(v))
		}
		m.inner[len(m.inner)-1] += " " + imm[0] + "=" + text
	case "itxn_submit":
		for i, fields := range m.inner {
			all := strings.Fields(fields)
			// The order says nothing, except among the elements of one list.
			slices.SortStableFunc(all, func(x, y string) int {
				x, _, _ = strings.Cut(x, "=")
				y, _, _ = strings.Cut(y, "=")
				return strings.Compare(x, y)
			})
			m.inner[i] = strings.Join(all, " ")
		}
		m.sent = append(m.sent, strings.Join(m.inner, "; "))
	case "sha256":
		sum := sha256.Sum256([]byte(m.text()))
		m.push(string(sum[:]))
	case "sqrt":
		m.push(new(big.Int).Sqrt(new(big.Int).SetUint64(m.word())).Uint64())
	case "exp":
		n := power()
		must(n.IsUint64())
		m.push(n.Uint64())
	case "expw":
		hi, lo := split(power())
		m.push(hi, lo)
	case "divw":
		by, lo, hi := m.word(), m.word(), m.word()
		must(by > hi)
		n, _ := bits.Div64(hi, lo, by)
		m.push(n)
	case "divmodw":
		d, c, b, a := m.word(), m.word(), m.word(), m.word()
		by := wide(c, d)
		must(by.Sign() != 0)
		q, r := new(big.Int).QuoRem(wide(a, b), by, new(big.Int))
		for _, n := range []*big.Int{q, r} {
			hi, lo := split(n)
			m.push(hi, lo)
		}
	default:
		return false
	}
	return true
}
