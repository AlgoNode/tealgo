//go:build goavm_m0

package logic

import (
	"fmt"
	"maps"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/algorand/avm-abi/abi"
	"github.com/algorand/go-algorand/data/basics"
	tx "github.com/algorand/go-algorand/data/transactions"
	"github.com/algorand/go-algorand/ledger/simulation"
)

const (
	rowKind    = "(address,uint64,bool,bool)"
	spotKind   = "(uint8,uint16)"
	configKind = "(uint64,bool,bool,string," + spotKind + ",uint16[4],bool[10])"
	cardKind   = "(address,string[])"
	rowBytes   = 41
)

type entries map[string]basics.TealValue

// stored is a model of everything that testdata/maps.go keeps. It knows the
// names of entries from the specification and all encodings from the reference
// ABI package.
type stored struct {
	t      *testing.T
	global entries
	local  map[basics.Address]entries // only of accounts that opted in
	boxes  map[string]string
	loose  bool // PuyaPy does not check what it reads and replaces a box of another size
}

func (m *stored) clone() *stored {
	c := *m
	c.global, c.boxes, c.local = maps.Clone(m.global), maps.Clone(m.boxes), map[basics.Address]entries{}
	for a, v := range m.local {
		c.local[a] = maps.Clone(v)
	}
	return &c
}

// put follows the limits of the ledger for keys, values and kinds.
func put(state entries, key string, v basics.TealValue, uints, byteSlices int) bool {
	if state == nil || len(key) > 64 || v.Type == basics.TealBytesType && (len(v.Bytes) > 128 || len(key)+len(v.Bytes) > 128) {
		return false
	}
	state[key] = v
	for _, v := range state {
		if v.Type == basics.TealUintType {
			uints--
		} else {
			byteSlices--
		}
	}
	return uints >= 0 && byteSlices >= 0
}

func (m *stored) putGlobal(key string, v basics.TealValue) bool { return put(m.global, key, v, 5, 4) }

func wellFormed(t *testing.T, kind, data string) bool {
	k, e := abi.TypeOf(kind)
	check(t, e)
	return canonical(k, []byte(data))
}

// fine reports whether a present value is one that the declared type can have.
func (m *stored) fine(kind string, v basics.TealValue) bool {
	switch {
	case kind == "uint":
		return v.Type == basics.TealUintType
	case v.Type != basics.TealBytesType:
		return false
	case kind == "bytes":
		return true
	case kind == "address":
		return len(v.Bytes) == 32
	}
	return wellFormed(m.t, kind, v.Bytes)
}

func setBit(b []byte, i uint64, on bool) {
	if b[i/8] &^= 0x80 >> (i % 8); on {
		b[i/8] |= 0x80 >> (i % 8)
	}
}

// setBox writes a whole value.
func (m *stored) setBox(name, data string) bool {
	old, found := m.boxes[name]
	if found && len(old) != len(data) && !m.loose {
		return false
	}
	m.boxes[name] = data
	return true
}

// action is one call with what it must do to the model. site names the failing
// source operation of the TealGo program, or nothing for an open question.
type action struct {
	sig   string
	args  [][]byte
	who   int      // argument that names an account
	boxes []string // references
	run   func(m *stored) (result string, site string)
}

const trapped = "\x00trap"

// mapsLife runs random calls on one build and compares each with the model.
func mapsLife(t *testing.T, w *world, c *compiled, loose, forging bool, steps int, seed int64) (traps int) {
	rng := rand.New(rand.NewSource(seed))
	enc := func(kind string, v any) string { return string(encode(t, kind, v)) }
	flip := func() bool { return rng.Intn(2) == 0 }
	number := func() uint64 { return []uint64{0, 1, 2, 7, 1 << 40, top}[rng.Intn(6)] }
	account := func() basics.Address { return w.addrs[2+rng.Intn(3)] }
	some := func(sizes ...int) string {
		b := make([]byte, sizes[rng.Intn(len(sizes))])
		rng.Read(b)
		return string(b)
	}
	id := func() uint64 { return []uint64{0, 1, 5, 299, 300}[rng.Intn(5)] }
	spot := func() []any { return []any{uint8(rng.Intn(2)), uint16(rng.Intn(2) * 700)} }
	row := func() []any { a := account(); return []any{a[:], number(), flip(), flip()} }
	config := func() []any {
		steps, flags := []any{}, []any{}
		for range 4 {
			steps = append(steps, uint16(rng.Intn(1<<16)))
		}
		for range 10 {
			flags = append(flags, flip())
		}
		return []any{number(), flip(), flip(), strings.Repeat("t", rng.Intn(2)*4), spot(), steps, flags}
	}
	card := func() string {
		a := account()
		return enc(cardKind, []any{a[:], []any{"tag", strings.Repeat("x", 3*rng.Intn(2))}})
	}
	entry := map[string]string{"votes": "uint", "owners": "bytes", "names": "address", "spots": rowKind, "flags": "bool", "scores": "uint", "marks": spotKind}
	// Each call of lookup reads one entry the way that a method does.
	type result = func(m *stored) (string, string)
	lookup := func(m *stored, kind string, state entries, key string) (basics.TealValue, bool, bool) {
		v, found := state[key]
		return v, found, !found || m.fine(kind, v)
	}
	void := func(ok bool, site string) (string, string) {
		if !ok {
			return trapped, site
		}
		return "", ""
	}
	drop := func(key string) result {
		return func(m *stored) (string, string) { delete(m.global, key); return "", "" }
	}
	text := func(s string) []byte { return encode(t, "string", s) }
	boxed := func(name, kind string, m *stored) (string, bool, bool) {
		data, found := m.boxes[name]
		return data, found, !found || wellFormed(t, kind, data)
	}
	remove := func(name string) result {
		return func(m *stored) (string, string) {
			_, found := m.boxes[name]
			delete(m.boxes, name)
			return ret(t, "bool", found), ""
		}
	}
	const configs, rows = "config", "rows"
	pick := func() action {
		who, n, k, i := account(), number(), id(), id()
		vote, key := "v:"+string(word(k)), some(0, 3, 40, 60, 61)
		mine, named := "o:"+string(who[:]), "n:"+string(text(key))
		at, to, line := spot(), spot(), row()
		place, mark := "s"+enc(spotKind, at), "m"+enc(spotKind, at)
		must := func(name, kind, key, site string) result {
			return func(m *stored) (string, string) {
				v, found, ok := lookup(m, entry[name], m.global, key)
				if !found || !ok {
					if found && strings.HasPrefix(kind, "(") {
						site = "" // in the function that checks the type
					}
					return trapped, site
				}
				if kind == "uint64" {
					return ret(t, kind, v.Uint), ""
				} else if kind == "string" {
					return ret(t, kind, v.Bytes), ""
				}
				return "\x15\x1f\x7c\x75" + v.Bytes, ""
			}
		}
		switch rng.Intn(47) {
		case 0, 1:
			return action{sig: "vote(uint64)uint64", args: [][]byte{word(k)}, run: func(m *stored) (string, string) {
				v, _, ok := lookup(m, "uint", m.global, vote)
				if !ok {
					return trapped, "votes[id]"
				}
				if v.Uint == top {
					return trapped, "n + 1"
				}
				if !m.putGlobal(vote, u(v.Uint+1)) {
					return trapped, "votes[id] = n + 1"
				}
				sum := m.global["total"].Uint + 1
				if !m.putGlobal("total", u(sum)) {
					return trapped, "total = total.GetOr(0) + 1"
				}
				return ret(t, "uint64", v.Uint+1), ""
			}}
		case 2:
			return action{sig: "setVotes(uint64,uint64)void", args: [][]byte{word(k), word(n)}, run: func(m *stored) (string, string) {
				return void(m.putGlobal(vote, u(n)), "votes.Set(id, n)")
			}}
		case 3, 4:
			return action{sig: "votesOf(uint64,uint64)(bool,uint64,bool,uint64)", args: [][]byte{word(k), word(n)}, run: func(m *stored) (string, string) {
				v, found, ok := lookup(m, "uint", m.global, vote)
				if !ok {
					return trapped, "votes.Get(id)"
				}
				or := n
				if found {
					or = v.Uint
				}
				return ret(t, "(bool,uint64,bool,uint64)", []any{found, v.Uint, found, or}), ""
			}}
		case 5:
			return action{sig: "mustVotes(uint64)uint64", args: [][]byte{word(k)}, run: must("votes", "uint64", vote, "votes.Must(id)")}
		case 6:
			return action{sig: "dropVotes(uint64)void", args: [][]byte{word(k)}, run: drop(vote)}
		case 7, 8:
			data := some(0, 1, 32, 94, 95)
			return action{sig: "setOwner(address,byte[])void", args: [][]byte{who[:], text(data)}, run: func(m *stored) (string, string) {
				return void(m.putGlobal(mine, s(data)), "owners.Set(who, data)")
			}}
		case 9:
			return action{sig: "ownerOf(address,byte[])(bool,byte[],bool,byte[])", args: [][]byte{who[:], text("other")}, run: func(m *stored) (string, string) {
				v, found, ok := lookup(m, "bytes", m.global, mine)
				if !ok {
					return trapped, "owners.Get(who)"
				}
				or := "other"
				if found {
					or = v.Bytes
				}
				return ret(t, "(bool,string,bool,string)", []any{found, v.Bytes, found, or}), ""
			}}
		case 10:
			return action{sig: "mustOwner(address)byte[]", args: [][]byte{who[:]}, run: must("owners", "string", mine, "owners.Must(who)")}
		case 11:
			return action{sig: "dropOwner(address)void", args: [][]byte{who[:]}, run: drop(mine)}
		case 12, 13:
			return action{sig: "setName(string,address)void", args: [][]byte{text(key), who[:]}, run: func(m *stored) (string, string) {
				return void(m.putGlobal(named, s(string(who[:]))), "names.Set(name, who)")
			}}
		case 14:
			return action{sig: "nameOf(string,address)(bool,address)", args: [][]byte{text(key), who[:]}, run: func(m *stored) (string, string) {
				v, found, ok := lookup(m, "address", m.global, named)
				if !ok {
					return trapped, "names.GetOr(name, other)"
				}
				or := who[:]
				if found {
					or = []byte(v.Bytes)
				}
				return ret(t, "(bool,address)", []any{found, or}), ""
			}}
		case 15:
			return action{sig: "mustName(string)address", args: [][]byte{text(key)}, run: must("names", "address", named, "names.Must(name)")}
		case 16:
			return action{sig: "dropName(string)void", args: [][]byte{text(key)}, run: drop(named)}
		case 17, 18:
			return action{sig: "setSpot(" + spotKind + "," + rowKind + ")void", args: [][]byte{encode(t, spotKind, at), encode(t, rowKind, line)}, run: func(m *stored) (string, string) {
				return void(m.putGlobal(place, s(enc(rowKind, line))), "spots.Set(at, row)")
			}}
		case 19:
			return action{sig: "spotOf(" + spotKind + "," + rowKind + ")(bool," + rowKind + ")", args: [][]byte{encode(t, spotKind, at), encode(t, rowKind, line)}, run: func(m *stored) (string, string) {
				v, found, ok := lookup(m, rowKind, m.global, place)
				if !ok {
					return trapped, "" // in the function that checks a Row
				}
				if !found {
					v.Bytes = enc(rowKind, line)
				}
				return ret(t, "bool", found) + v.Bytes, ""
			}}
		case 20:
			return action{sig: "mustSpot(" + spotKind + ")" + rowKind, args: [][]byte{encode(t, spotKind, at)}, run: must("spots", rowKind, place, "spots.Must(at)")}
		case 21:
			return action{sig: "dropSpot(" + spotKind + ")void", args: [][]byte{encode(t, spotKind, at)}, run: drop(place)}
		case 22:
			on := flip()
			return action{sig: "setFlag(byte[],bool)void", args: [][]byte{text(key), encode(t, "bool", on)}, run: func(m *stored) (string, string) {
				return void(m.putGlobal(string(text(key)), s(enc("bool", on))), "flags.Set(key, on)")
			}}
		case 23:
			return action{sig: "flagOf(byte[])(bool,bool)", args: [][]byte{text(key)}, run: func(m *stored) (string, string) {
				v, found, ok := lookup(m, "bool", m.global, string(text(key)))
				if !ok {
					return trapped, "flags.Get(key)"
				}
				return ret(t, "(bool,bool)", []any{v.Bytes == "\x80", found}), ""
			}}
		case 24:
			return action{sig: "dropFlag(byte[])void", args: [][]byte{text(key)}, run: drop(string(text(key)))}
		case 25, 26:
			return action{sig: "score(address,uint64)uint64", args: [][]byte{who[:], word(k)}, who: 1, run: func(m *stored) (string, string) {
				v, _, ok := lookup(m, "uint", m.local[who], vote)
				if m.local[who] == nil || !ok {
					return trapped, "scores.GetOr(who, id, 0)"
				}
				return ret(t, "uint64", v.Uint+1), map[bool]string{true: "", false: "scores[who][id] = n"}[put(m.local[who], vote, u(v.Uint+1), 1, 2)]
			}}
		case 27:
			return action{sig: "scoreOf(address,uint64)(bool,uint64)", args: [][]byte{who[:], word(k)}, who: 1, run: func(m *stored) (string, string) {
				v, found, ok := lookup(m, "uint", m.local[who], vote)
				if m.local[who] == nil {
					return trapped, "scores.Exists(who, id)"
				} else if !ok {
					return trapped, "scores.GetOr(who, id, 0)"
				}
				return ret(t, "(bool,uint64)", []any{found, v.Uint}), ""
			}}
		case 28:
			return action{sig: "mustScore(address,uint64)uint64", args: [][]byte{who[:], word(k)}, who: 1, run: func(m *stored) (string, string) {
				v, found, ok := lookup(m, "uint", m.local[who], vote)
				if !found || !ok {
					return trapped, "scores.Must(who, id)"
				}
				return ret(t, "uint64", v.Uint), ""
			}}
		case 29:
			return action{sig: "dropScore(address,uint64)void", args: [][]byte{who[:], word(k)}, who: 1, run: func(m *stored) (string, string) {
				delete(m.local[who], vote)
				return void(m.local[who] != nil, "scores.Delete(who, id)")
			}}
		case 30:
			return action{sig: "setMark(address," + spotKind + "," + spotKind + ")void", args: [][]byte{who[:], encode(t, spotKind, at), encode(t, spotKind, to)}, who: 1, run: func(m *stored) (string, string) {
				return void(put(m.local[who], mark, s(enc(spotKind, to)), 1, 2), "marks.Set(who, at, to)")
			}}
		case 31:
			return action{sig: "markOf(address," + spotKind + ")(" + spotKind + ",bool)", args: [][]byte{who[:], encode(t, spotKind, at)}, who: 1, run: func(m *stored) (string, string) {
				v, found, ok := lookup(m, spotKind, m.local[who], mark)
				if m.local[who] == nil {
					return trapped, "marks.Get(who, at)"
				} else if !ok {
					return trapped, ""
				}
				if !found {
					v.Bytes = "\x00\x00\x00"
				}
				return "\x15\x1f\x7c\x75" + v.Bytes + enc("bool", found), ""
			}}
		case 32:
			return action{sig: "dropMark(address," + spotKind + ")void", args: [][]byte{who[:], encode(t, spotKind, at)}, who: 1, run: func(m *stored) (string, string) {
				delete(m.local[who], mark)
				return void(m.local[who] != nil, "marks.Delete(who, at)")
			}}
		case 33, 34:
			c := encode(t, configKind, config())
			return action{sig: "setConfig(" + configKind + ")void", args: [][]byte{c}, boxes: []string{configs}, run: func(m *stored) (string, string) {
				return void(m.setBox(configs, string(c)), "config.Set(c)")
			}}
		case 35:
			other := enc(configKind, config())
			return action{sig: "configOr(" + configKind + ")(bool," + configKind + ")", args: [][]byte{[]byte(other)}, boxes: []string{configs}, run: func(m *stored) (string, string) {
				data, found, ok := boxed(configs, configKind, m)
				if !ok {
					return trapped, ""
				}
				if !found {
					data = other
				}
				return ret(t, "bool", found) + "\x00\x03" + data, ""
			}}
		case 36:
			return action{sig: "dropConfig()bool", boxes: []string{configs}, run: remove(configs)}
		case 37, 38:
			i, on, flag, step := uint64(rng.Intn(5)), flip(), flip(), uint16(rng.Intn(1<<16))
			return action{sig: "tune(uint64,bool," + spotKind + ",uint64,uint16,bool)void", boxes: []string{configs},
				args: [][]byte{word(n), encode(t, "bool", on), encode(t, spotKind, at), word(i), encode(t, "uint16", step), encode(t, "bool", flag)},
				run: func(m *stored) (string, string) {
					data, found := m.boxes[configs]
					if !found {
						return trapped, "config.Part().Rate = rate"
					} else if i > 3 {
						return trapped, "config.Part().Steps[i]"
					}
					if len(data) < 23 {
						return trapped, ""
					}
					// The other parts can be damaged and stay as they are.
					b := []byte(data)
					copy(b, word(n))
					setBit(b[8:], 1, on)
					copy(b[12:], encode(t, "uint16", at[1]))
					copy(b[14+2*i:], encode(t, "uint16", step))
					setBit(b[22:], i, flag)
					if m.boxes[configs] = string(b); !wellFormed(t, configKind, data) {
						return "", ""
					}
					// The reference package takes the value apart and rebuilds it.
					k, e := abi.TypeOf(configKind)
					check(t, e)
					v, e := k.Decode([]byte(data))
					check(t, e)
					all := v.([]any)
					all[0], all[2], all[4].([]any)[1], all[5].([]any)[i], all[6].([]any)[i] = n, on, at[1], step, flag
					if enc(configKind, all) != string(b) {
						t.Fatal("the model does not know the layout of Config")
					}
					return "", ""
				}}
		case 39:
			i := uint64(rng.Intn(5))
			const kind = "(uint64,bool,bool," + spotKind + ",uint16,bool)"
			return action{sig: "tuned(uint64)" + kind, args: [][]byte{word(i)}, boxes: []string{configs}, run: func(m *stored) (string, string) {
				data, found := m.boxes[configs]
				if !found {
					return trapped, "config.Part().Rate"
				} else if i > 3 {
					return trapped, "config.Part().Steps[i]"
				}
				if len(data) < 23 {
					return trapped, ""
				}
				bit := func(at int, i uint64) byte { return data[at] << i & 0x80 }
				return "\x15\x1f\x7c\x75" + data[:8] + string([]byte{bit(8, 0) | bit(8, 1)>>1}) + data[11:14] + data[14+2*i:][:2] + string([]byte{bit(22, i)}), ""
			}}
		case 40:
			if rng.Intn(3) > 0 {
				return action{sig: "makeRows()bool", boxes: []string{rows}, run: func(m *stored) (string, string) {
					old, found := m.boxes[rows]
					if found && len(old) != 300*rowBytes {
						return trapped, "rows.Create()"
					}
					if !found {
						m.boxes[rows] = strings.Repeat("\x00", 300*rowBytes)
					}
					return ret(t, "bool", !found), ""
				}}
			}
			return action{sig: "dropRows()bool", boxes: []string{rows}, run: remove(rows)}
		case 41, 42, 43:
			// All of these change or read one row. The box can be shorter than declared.
			kind := rng.Intn(4)
			a := []action{{sig: "setRow(uint64," + rowKind + ")void", args: [][]byte{word(i), encode(t, rowKind, line)}},
				{sig: "rowAt(uint64)" + rowKind, args: [][]byte{word(i)}},
				{sig: "add(uint64,uint64)uint64", args: [][]byte{word(i), word(n)}},
				{sig: "settle(uint64,bool)bool", args: [][]byte{word(i), encode(t, "bool", flip())}}}[kind]
			site := []string{"rows.Part()[i]", "rows.Part()[i]", "rows.Part()[i]", "rows.Part()[i]"}[kind]
			a.boxes = []string{rows}
			a.run = func(m *stored) (string, string) {
				data := m.boxes[rows]
				if i >= 300 {
					return trapped, site
				}
				if (i+1)*rowBytes > uint64(len(data)) {
					return trapped, ""
				}
				old := data[i*rowBytes:][:rowBytes]
				if !wellFormed(t, rowKind, old) && !m.loose && kind == 1 {
					return trapped, ""
				}
				k, e := abi.TypeOf(rowKind)
				check(t, e)
				v, e := k.Decode([]byte(old))
				if e != nil {
					return trapped, "" // only for rowAt, the others leave spare bits alone
				}
				r, out := v.([]any), ""
				switch kind {
				case 0:
					r = line
				case 1:
					return "\x15\x1f\x7c\x75" + old, ""
				case 2:
					sum := r[1].(uint64) + n
					if sum < n {
						return trapped, "rows.Part()[i].Amount + amount"
					}
					r[1], out = sum, ret(t, "uint64", sum)
				case 3:
					r[3], out = a.args[1][0] == 128, ret(t, "bool", r[2])
				}
				m.boxes[rows] = data[:i*rowBytes] + enc(rowKind, r) + data[(i+1)*rowBytes:]
				return out, ""
			}
			return a
		case 44:
			text := strings.Repeat("n", rng.Intn(3))
			return []action{{sig: "setNote(string)void", args: [][]byte{encode(t, "string", text)}, boxes: []string{"note"}, run: func(m *stored) (string, string) {
				return void(m.setBox("note", enc("string", text)), "note.Set(text)")
			}}, {sig: "noteOr(string)(string,bool,string)", args: [][]byte{encode(t, "string", text)}, boxes: []string{"note"}, run: func(m *stored) (string, string) {
				data, found, ok := boxed("note", "string", m)
				if !ok {
					return trapped, "note.Get()"
				}
				if !found {
					return ret(t, "(string,bool,string)", []any{"", false, text}), ""
				}
				return ret(t, "(string,bool,string)", []any{data[2:], true, data[2:]}), ""
			}}, {sig: "dropNote()bool", boxes: []string{"note"}, run: remove("note")}}[rng.Intn(3)]
		case 45:
			if rng.Intn(4) == 0 {
				return action{sig: "dropCount()bool", boxes: []string{"count"}, run: remove("count")}
			}
			if rng.Intn(3) == 0 {
				return action{sig: "counted()(uint64,bool)", boxes: []string{"count"}, run: func(m *stored) (string, string) {
					data, found := m.boxes["count"]
					if found && len(data) != 8 {
						return trapped, "count.Get()"
					}
					return ret(t, "(uint64,bool)", []any{whole([]byte(data)).Uint64(), found}), ""
				}}
			}
			return action{sig: "bump()uint64", boxes: []string{"count"}, run: func(m *stored) (string, string) {
				data, found := m.boxes["count"]
				if found && len(data) != 8 {
					return trapped, "count.Create()"
				}
				if !found {
					data = string(word(0))
				}
				n := whole([]byte(data)).Uint64() + 1
				m.boxes["count"] = string(word(n))
				return ret(t, "uint64", n), ""
			}}
		default:
			name, data := "c"+string(word(k)), card()
			page := []byte{0, 200}[rng.Intn(2)]
			return []action{{sig: "setCard(uint64," + cardKind + ")void", args: [][]byte{word(k), []byte(data)}, boxes: []string{name}, run: func(m *stored) (string, string) {
				return void(m.setBox(name, data), "cards.Set(id, card)")
			}}, {sig: "moveCard(uint64,address)" + cardKind, args: [][]byte{word(k), who[:]}, boxes: []string{name}, run: func(m *stored) (string, string) {
				old, found := m.boxes[name]
				if len(old) < 32 {
					return trapped, "cards.Part(id).Who = who"
				}
				m.boxes[name] = string(who[:]) + old[32:]
				if _, _, ok := boxed(name, cardKind, m); !found || !ok {
					return trapped, ""
				}
				return "\x15\x1f\x7c\x75" + m.boxes[name], ""
			}}, {sig: "dropCard(uint64)bool", args: [][]byte{word(k)}, boxes: []string{name}, run: remove(name)},
				{sig: "fill(uint8,uint64," + rowKind + ")" + rowKind, args: [][]byte{{page}, word(i), encode(t, rowKind, line)}, boxes: []string{"p" + string([]byte{page})}, run: func(m *stored) (string, string) {
					name := "p" + string([]byte{page})
					data, found := m.boxes[name]
					if !found {
						data = strings.Repeat("\x00", 200*rowBytes)
					}
					if i >= 200 {
						return trapped, "pages.Part(page)[i]"
					}
					m.boxes[name] = data[:i*rowBytes] + enc(rowKind, line) + data[(i+1)*rowBytes:]
					return ret(t, rowKind, line), ""
				}}}[rng.Intn(4)]
		}
	}

	m := &stored{t: t, global: entries{}, local: map[basics.Address]entries{}, boxes: map[string]string{}, loose: loose}
	w.boxes = []string{configs, rows, "note", "count", "p\x00", "p\xc8"}
	for _, k := range []uint64{0, 1, 5, 299, 300} {
		w.boxes = append(w.boxes, "c"+string(word(k)))
	}
	for step := range steps {
		if who := 2 + rng.Intn(3); rng.Intn(20) == 0 { // opt in or out
			a := w.app(who, "")
			a.OnCompletion = tx.OptInOC
			fails := false
			if local := m.local[w.addrs[who]]; local != nil {
				a.OnCompletion = tx.ClearStateOC
				score, found := local["v:"+string(word(1))]
				fails = found && (score.Type != basics.TealUintType || score.Uint >= 100)
				delete(m.local, w.addrs[who])
			} else {
				m.local[w.addrs[who]] = entries{}
			}
			w.clears(w.must("local", a), fails)
			continue
		}
		a, forged := pick(), false
		if forging && rng.Intn(6) == 0 {
			a, forged = forge(t, rng, m), true
		}
		call := w.app(1, method(a.sig), a.args...)
		if a.who > 0 {
			var who basics.Address
			copy(who[:], a.args[a.who-1])
			call.Accounts = []basics.Address{who}
		} else {
			for len(call.Boxes) < 8 {
				ref := tx.BoxRef{}
				if len(call.Boxes) < len(a.boxes) {
					ref.Name = []byte(a.boxes[len(call.Boxes)])
				}
				call.Boxes = append(call.Boxes, ref)
			}
		}
		next := m.clone()
		result, site := a.run(next)
		if site != "" && result != trapped {
			result = trapped
		}
		r := w.run(fmt.Sprintf("%d.%s", step, a.sig), call)
		if (r.FailureMessage != "") != (result == trapped) {
			t.Fatalf("%s step %d %s %x: model %q %q, got %q", w.arm, step, a.sig, a.args, result, site, r.FailureMessage)
		}
		if result == trapped {
			traps++
			last := &w.records[len(w.records)-1]
			if last.Result.Outcome != "trap" {
				t.Fatal(last.Result.Outcome, r.FailureMessage)
			}
			if c != nil {
				last.Result.Site = c.site(t, failurePC(*last))
				if site != "" && last.Result.Site != site {
					t.Fatalf("step %d %s failed at %q, want %q: %s", step, a.sig, last.Result.Site, site, r.FailureMessage)
				}
			}
			continue
		}
		if m = next; result != "" {
			sameLogs(t, r, result)
		} else if !forged {
			sameLogs(t, r)
		}
		m.same(w)
	}
	return traps
}

// same compares the ledger with the model.
func (m *stored) same(w *world) {
	m.t.Helper()
	differs := func(got basics.TealKeyValue, want entries) bool {
		return !maps.Equal(entries(got), want)
	}
	if differs(w.state(), m.global) {
		m.t.Fatalf("%s: state %v, want %v", w.arm, w.state(), m.global)
	}
	for _, a := range w.addrs {
		local, in := w.account(a).AppLocalStates[w.id]
		if want, ok := m.local[a]; in != ok || in && differs(local.KeyValue, want) {
			m.t.Fatalf("%s: local state %v, want %v", w.arm, local.KeyValue, want)
		}
	}
	for _, name := range w.boxes {
		want, found := m.boxes[name]
		if got := w.box(name); (got != nil) != found || string(got) != want {
			m.t.Fatalf("%s: box %q holds %x, want %x", w.arm, name, got, want)
		}
	}
}

// forge puts a value in place that no descriptor writes: another kind, width
// or padding, or bytes that happen to be right.
func forge(t *testing.T, rng *rand.Rand, m *stored) action {
	damage := func(s string) string {
		b := []byte(s)
		switch rng.Intn(4) {
		case 0:
			return string(append(b, 0))
		case 1:
			return string(b[:max(len(b), 1)-1])
		case 2:
			if len(b) > 0 {
				b[len(b)-1] ^= 1 // padding of a trailing bool
			}
		}
		return string(b)
	}
	if rng.Intn(3) == 0 && len(m.boxes) > 0 {
		names := slices.DeleteFunc(slices.Sorted(maps.Keys(m.boxes)), func(n string) bool { return n[0] == 'p' })
		if len(names) > 0 && len(m.boxes[names[0]]) < 1000 {
			name := names[0]
			data := damage(m.boxes[name])
			return action{sig: "forgeBox(byte[],byte[])void", args: [][]byte{encode(t, "string", name), encode(t, "string", data)}, boxes: []string{name},
				run: func(m *stored) (string, string) { m.boxes[name] = data; return "", "" }}
		}
	}
	for who, state := range m.local {
		if rng.Intn(2) > 0 || len(m.local) > 1 { // the order of a map is not fixed
			break
		}
		for _, key := range slices.Sorted(maps.Keys(state)) {
			data := damage(state[key].Bytes)
			return action{sig: "forgeLocal(address,byte[],byte[])void", args: [][]byte{who[:], encode(t, "string", key), encode(t, "string", data)}, who: 1,
				run: func(m *stored) (string, string) {
					if !put(m.local[who], key, s(data), 1, 2) {
						return trapped, "LPut(who, key, data)"
					}
					return "", ""
				}}
		}
	}
	keys := slices.DeleteFunc(slices.Sorted(maps.Keys(m.global)), func(k string) bool { return k == "total" })
	key := "v:" + string(word(1))
	if len(keys) > 0 {
		key = keys[rng.Intn(len(keys))]
	}
	if rng.Intn(3) == 0 {
		return action{sig: "forgeWord(byte[],uint64)void", args: [][]byte{encode(t, "string", key), word(3)},
			run: func(m *stored) (string, string) {
				if !m.putGlobal(key, u(3)) {
					return trapped, "GPut(key, n)"
				}
				return "", ""
			}}
	}
	data := damage(m.global[key].Bytes)
	return action{sig: "forge(byte[],byte[])void", args: [][]byte{encode(t, "string", key), encode(t, "string", data)},
		run: func(m *stored) (string, string) {
			if !m.putGlobal(key, s(data)) {
				return trapped, "GPut(key, data)"
			}
			return "", ""
		}}
}

func newMaps(w *world) {
	create := w.create(5, 4, 1, 2, "")
	create.ExtraProgramPages = 2
	w.must("create", create)
	w.must("fund", w.pay(0, 100_000_000))
}

func TestM1Maps(t *testing.T) {
	fixture(t, "maps", func(w *world, c *compiled) {
		newMaps(w)
		mapEdges(t, w, c)
		if traps := mapsLife(t, w, c, false, true, 2500, 72); traps < 400 {
			t.Fatal("too few failures", traps)
		}
	})
}

// mapEdges has the cases that random calls do not reach. They leave no state.
// Without c the program is that of PuyaPy, which has no TealGo source.
func mapEdges(t *testing.T, w *world, c *compiled) {
	ends := func(outcome, site string, group ...tx.Transaction) simulation.TxnGroupResult {
		t.Helper()
		if c != nil {
			return w.ends(c, outcome, site, group...)
		}
		r := w.run("edge "+site, group...)
		if (r.FailureMessage == "") != (outcome == "approve" || outcome == discarded) {
			t.Fatalf("PuyaPy at %q: %s, want %s", site, r.FailureMessage, outcome)
		}
		w.clears(r, outcome == discarded)
		return r
	}
	who, one := w.addrs[5], word(1)
	call := func(sig string, args ...[]byte) tx.Transaction {
		a := w.app(1, method(sig), args...)
		a.Accounts = []basics.Address{who}
		return a
	}
	// A missing reference is not a missing entry.
	ends("trap", "note.Get()", call("noteOr(string)(string,bool,string)", encode(t, "string", "")))
	ends("trap", "rows.Exists()", call("hasRows()bool"))
	ends("trap", "cards.Delete(id)", call("dropCard(uint64)bool", one))
	// Neither is an account that did not opt in.
	ends("trap", "scores.Exists(who, id)", call("scoreOf(address,uint64)(bool,uint64)", who[:], one))
	// A part checks its own bytes and nothing else of the box.
	row := encode(t, rowKind, []any{who[:], uint64(7), true, false})
	odd := append(row[:rowBytes-1:rowBytes-1], 0x81)
	boxed := func(sig string, args ...[]byte) tx.Transaction {
		a := call(sig, args...)
		a.Accounts, a.Boxes = nil, []tx.BoxRef{{Name: []byte("rows")}}
		return a
	}
	ends("approve", "", boxed("forgeBox(byte[],byte[])void", encode(t, "string", "rows"), encode(t, "string", string(row)+string(odd))))
	const read = "rowAt(uint64)" + rowKind
	sameLogs(t, ends("approve", "", boxed(read, word(0))), "\x15\x1f\x7c\x75"+string(row))
	if c != nil {
		ends("trap", "", boxed(read, one))
	} else { // PuyaPy returns the bits that belong to no field
		sameLogs(t, ends("approve", "", boxed(read, one)), "\x15\x1f\x7c\x75"+string(odd))
	}
	ends("trap", "rows.Part()[i]", boxed(read, word(2)))
	sameLogs(t, ends("approve", "", boxed("settle(uint64,bool)bool", one, encode(t, "bool", true))), ret(t, "bool", true))
	if got := w.box("rows"); string(got) != string(row)+string(odd[:rowBytes-1])+"\xc1" {
		t.Fatalf("%x", got)
	}
	ends("trap", "rows.Create()", boxed("makeRows()bool"))
	ends("approve", "", boxed("dropRows()bool"))
	// The clear program reads a local entry. Its failure does not stop the exit.
	for _, other := range []bool{false, true} {
		join, leave := w.app(5, ""), w.app(5, "")
		join.OnCompletion, leave.OnCompletion = tx.OptInOC, tx.ClearStateOC
		ends("approve", "", join)
		outcome := "approve"
		if other {
			outcome = discarded
			ends("approve", "", call("forgeLocal(address,byte[],byte[])void", who[:], encode(t, "string", "v:"+string(one)), encode(t, "string", "text")))
		} else {
			sameLogs(t, ends("approve", "", call("score(address,uint64)uint64", who[:], one)), ret(t, "uint64", 1))
		}
		ends(outcome, "", leave)
		if _, in := w.account(who).AppLocalStates[w.id]; in {
			t.Fatal("the account is still in")
		}
	}
}

// PuyaPy stores the same bytes under the same names and fails on the same
// calls. It replaces a box by one of another size and does not check what it
// reads. The last part shows what that means for values that something else
// has written.
func TestM1PuyaMaps(t *testing.T) {
	dir := os.Getenv("M1_PUYA")
	if dir == "" {
		t.Skip("m1/run.sh found no PuyaPy")
	}
	load := func(name string) []byte { b, e := os.ReadFile(filepath.Join(dir, name)); check(t, e); return b }
	theirs := open(t, "PuyaPy", pair{load("Maps.approval.bin"), load("Maps.clear.bin")})
	defer theirs.l.Close()
	fixture(t, "maps", func(w *world, c *compiled) {
		newMaps(w)
		newMaps(theirs)
		mapEdges(t, w, c)
		mapEdges(t, theirs, nil)
		oddValues(t, w, theirs, c)
		mapsLife(t, w, c, false, false, 2500, 73)
		traps := mapsLife(t, theirs, nil, true, false, 2500, 73)
		if traps < 400 {
			t.Fatal("too few failures", traps)
		}
		// Compare the cost of the calls that both approve.
		costs, sums := map[string]int{}, map[string][3]int{}
		for _, r := range w.records {
			if r.Failure == "" {
				costs[r.Name] = r.Cost
			}
		}
		for _, r := range theirs.records {
			_, sig, call := strings.Cut(r.Name, ".")
			if ours, ok := costs[r.Name]; ok && call && r.Failure == "" {
				n := sums[sig]
				sums[sig] = [3]int{n[0] + 1, n[1] + ours, n[2] + r.Cost}
			}
		}
		for _, sig := range slices.Sorted(maps.Keys(sums)) {
			n := sums[sig]
			t.Logf("%-60.60s %4d calls, cost %4d here, %4d in PuyaPy", sig, n[0], n[1]/n[0], n[2]/n[0])
		}
		t.Logf("PuyaPy maps: %d of %d groups fail, %d bytes here and %d there", traps, len(theirs.records), len(w.code.approval), len(theirs.code.approval))
	})
}

// oddValues stores one value at a time that has another width or kind.
func oddValues(t *testing.T, ours, theirs *world, c *compiled) {
	name, at, place := encode(t, "string", "odd"), encode(t, spotKind, []any{1, 1}), "s\x01\x00\x01"
	for _, x := range []struct {
		sig, drop string
		arg       []byte
		key       string
		value     any
		site      string // of the failure here
		reads     bool   // PuyaPy returns what it finds
	}{
		{"mustName(string)address", "dropName(string)void", name, "n:" + string(name), strings.Repeat("a", 31), "names.Must(name)", true},
		{"mustName(string)address", "dropName(string)void", name, "n:" + string(name), uint64(5), "names.Must(name)", false},
		{"mustSpot(" + spotKind + ")" + rowKind, "dropSpot(" + spotKind + ")void", at, place, strings.Repeat("a", 40), "", true},
		{"mustSpot(" + spotKind + ")" + rowKind, "dropSpot(" + spotKind + ")void", at, place, strings.Repeat("\xff", 41), "", true},
		{"mustVotes(uint64)uint64", "dropVotes(uint64)void", word(9), "v:" + string(word(9)), "text", "votes.Must(id)", false},
	} {
		for _, w := range []*world{ours, theirs} {
			if n, ok := x.value.(uint64); ok {
				w.must("forge", w.app(1, method("forgeWord(byte[],uint64)void"), encode(t, "string", x.key), word(n)))
			} else {
				w.must("forge", w.app(1, method("forge(byte[],byte[])void"), encode(t, "string", x.key), encode(t, "string", x.value)))
			}
			read := w.app(1, method(x.sig), x.arg)
			if w == ours {
				w.ends(c, "trap", x.site, read)
			} else if r := w.run("odd", read); x.reads != (r.FailureMessage == "") {
				t.Fatalf("PuyaPy %s %q: %q", x.sig, x.value, r.FailureMessage)
			} else if x.reads {
				sameLogs(t, r, "\x15\x1f\x7c\x75"+x.value.(string))
			}
			w.must("drop", w.app(1, method(x.drop), x.arg))
		}
	}
}
