//go:build goavm_m0

package logic

import (
	"cmp"
	"fmt"
	"maps"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/algorand/avm-abi/apps"
	"github.com/algorand/go-algorand/data/basics"
	tx "github.com/algorand/go-algorand/data/transactions"
)

// place is one application in a model of who may use whose boxes. It follows
// the table of docs/TealGo.md and knows nothing about the compiler.
type place struct {
	creator       int
	reads, family bool
	gone          bool
	boxes         map[string]string
}

type places struct {
	t     *testing.T
	at    map[basics.AppIndex]*place
	loose bool // PuyaPy does not check what it reads
}

func (m *places) clone() *places {
	c := places{m.t, map[basics.AppIndex]*place{}, m.loose}
	for id, p := range m.at {
		q := *p
		q.boxes = maps.Clone(p.boxes)
		c.at[id] = &q
	}
	return &c
}

// frame is a running application. relies means that it has used boxes that its
// family shares.
type frame struct {
	id     basics.AppIndex
	relies bool
}

// may applies the rules for one use of a box by the last frame.
func (m *places) may(calls []*frame, vault basics.AppIndex, write bool) bool {
	me := calls[len(calls)-1]
	mine, theirs := m.at[me.id], m.at[vault]
	if theirs == nil || theirs.gone {
		return false
	}
	shared := theirs.family && theirs.creator == mine.creator
	if me.id != vault && !shared && (write || !theirs.reads) {
		return false
	}
	if !shared {
		return true
	}
	stranger := false
	for i := len(calls) - 2; i >= 0 && write; i-- {
		if m.at[calls[i].id].creator != mine.creator {
			stranger = true
		} else if stranger && calls[i].relies {
			return false
		}
	}
	me.relies = true
	return true
}

// relay runs the steps of the method of that name.
func (m *places) relay(calls []*frame, vault basics.AppIndex, name string, steps, hops []uint64) bool {
	me := calls[len(calls)-1]
	switch steps[0] {
	case 1, 2:
		data, found := m.at[vault].boxes[name]
		if !m.may(calls, vault, steps[0] == 2) || !found || len(data) < 41 {
			return false
		}
		if steps[0] == 2 {
			m.at[vault].boxes[name] = data[:32] + string(word(uint64(len(calls)-1))) + data[40:]
		}
	case 3, 4:
		m.at[me.id].family = steps[0] == 3
	}
	if len(hops) == 0 {
		return true
	}
	next := &frame{id: basics.AppIndex(hops[0])}
	if m.at[next.id].gone || slices.ContainsFunc(calls, func(f *frame) bool { return f.id == next.id }) {
		return false // no application may call itself, directly or not
	}
	if !m.relay(append(calls, next), vault, name, steps[1:], hops[1:]) {
		return false
	}
	if next.relies && m.at[next.id].creator == m.at[me.id].creator {
		me.relies = true
	}
	return true
}

// otherWorld has applications of two creators with the same program.
type otherWorld struct {
	*world
	m    *places
	apps []basics.AppIndex
}

func newOthers(w *world, loose bool, creators ...int) *otherWorld {
	o := &otherWorld{w, &places{w.t, map[basics.AppIndex]*place{}, loose}, nil}
	for _, who := range creators {
		w.id = 0
		create := w.create(0, 0, 0, 0, "")
		create.Sender, create.ExtraProgramPages = w.addrs[who], 1
		w.must("create", create)
		w.must("fund", w.pay(0, 20_000_000))
		o.apps, w.earlier = append(o.apps, w.id), append(w.earlier, w.id)
		o.m.at[w.id] = &place{creator: who, boxes: map[string]string{}}
	}
	return o
}

// call lets from use boxes of vault. Every reference that is left names no
// box and adds to the quota.
func (o *otherWorld) call(from, vault basics.AppIndex, sig string, names []string, args ...[]byte) tx.Transaction {
	o.id = from
	a := o.app(1, method(sig), args...)
	index := uint64(0)
	if vault != from {
		a.ForeignApps, index = []basics.AppIndex{vault}, 1
	}
	for _, name := range names {
		a.Boxes = append(a.Boxes, tx.BoxRef{Index: index, Name: []byte(name)})
	}
	for len(a.Boxes)+len(a.ForeignApps) < 8 {
		a.Boxes = append(a.Boxes, tx.BoxRef{})
	}
	return a
}

// same compares every box and the balance requirement of its owner.
func (o *otherWorld) same(names []string) {
	o.t.Helper()
	for id, p := range o.m.at {
		bytes := 0
		for name, data := range p.boxes {
			bytes += len(name) + len(data)
		}
		if a := o.account(id.Address()); a.TotalBoxes != uint64(len(p.boxes)) || a.TotalBoxBytes != uint64(bytes) {
			o.t.Fatalf("%s: application %d pays for %d boxes with %d bytes, want %d and %d", o.arm, id, a.TotalBoxes, a.TotalBoxBytes, len(p.boxes), bytes)
		}
		for _, name := range names {
			got, e := o.l.LookupKv(o.l.Latest(), apps.MakeBoxKey(uint64(id), name))
			check(o.t, e)
			if want, found := p.boxes[name]; (got != nil) != found || string(got) != want {
				o.t.Fatalf("%s: box %q of %d holds %x, want %x", o.arm, name, id, got, want)
			}
		}
		if params, found := o.account(o.addrs[p.creator]).AppParams[id]; found == p.gone || found && (params.ForeignBoxReads != p.reads || params.FamilyBoxAccess != p.family) {
			o.t.Fatalf("%s: application %d has settings %v %v, want %v %v", o.arm, id, params.ForeignBoxReads, params.FamilyBoxAccess, p.reads, p.family)
		}
	}
}

// deed is one operation on a box after all its operands are known. The text
// is its place in the TealGo source.
type deed struct {
	sig, text string
	name      string
	write     bool
	args      [][]byte
	run       func(boxes map[string]string, data string, found bool) (result string, ok bool)
}

// othersLife runs random calls between the applications against the model.
func othersLife(o *otherWorld, c *compiled, steps int, seed int64) (traps, denied int) {
	t, rng := o.t, rand.New(rand.NewSource(seed))
	bit := func() bool { return rng.Intn(2) == 0 }
	some := func(n ...uint64) uint64 { return n[rng.Intn(len(n))] }
	row := func() string {
		return string(encode(t, rowKind, []any{o.addrs[rng.Intn(3)][:], some(0, 1, 1<<40, top), bit(), bit()}))
	}
	text := func(s string) []byte { return encode(t, "string", s) }
	yes := func(v bool) string { return ret(t, "bool", v) }
	raw := func(s string) string { return "\x15\x1f\x7c\x75" + s }
	blank := strings.Repeat("\x00", rowBytes)
	put := func(boxes map[string]string, name, old, data string, found bool) (string, bool) {
		if found && len(old) != len(data) {
			return "", false
		}
		boxes[name] = data
		return "", true
	}
	create := func(boxes map[string]string, name, old string, n uint64, found bool) (string, bool) {
		if found && uint64(len(old)) != n {
			return "", false
		}
		if !found {
			boxes[name] = strings.Repeat("\x00", int(n))
		}
		return yes(!found), true
	}
	// A stored row that is not well formed fails in a check that all uses of
	// the type share. It has the place of the first one, which is the router,
	// since methods take rows.
	at := "" // the place of a failure, if it is not the operation itself
	fine := func(data string) bool {
		if o.m.loose || wellFormed(t, rowKind, data) {
			return true
		}
		at = "package otherbox"
		return false
	}
	names := []string{"note", "big", "n"}
	for id := range uint64(3) {
		names = append(names, "r"+string(word(id)))
	}
	pick := func() deed {
		id, r, on, n, i := some(0, 1, 2), row(), bit(), some(0, 1, 5, top), some(0, 1, 299, 300)
		name, fill, start, count := names[2+rng.Intn(4)], []string{r, string(word(n)), "", "x", blank}[rng.Intn(5)], some(0, 1, 8, 40, 41, top), some(0, 1, 8, 41, 100)
		key, k, note := "r"+string(word(id)), word(id), strings.Repeat("n", rng.Intn(3))
		if rng.Intn(12) == 0 {
			name = []string{"", strings.Repeat("n", 65)}[rng.Intn(2)]
		}
		list := []deed{
			{"setRow(uint64,uint64," + rowKind + ")void", "rows.Other(vault).Set(id, row)", key, true, [][]byte{k, []byte(r)}, func(b map[string]string, old string, found bool) (string, bool) {
				return put(b, key, old, r, found)
			}},
			{"newRow(uint64,uint64)bool", "rows.Other(vault).Create(id)", key, true, [][]byte{k}, func(b map[string]string, old string, found bool) (string, bool) {
				return create(b, key, old, rowBytes, found)
			}},
			{"dropRow(uint64,uint64)bool", "rows.Other(vault).Delete(id)", key, true, [][]byte{k}, func(b map[string]string, _ string, found bool) (string, bool) {
				delete(b, key)
				return yes(found), true
			}},
			{"getRow(uint64,uint64)(bool," + rowKind + ")", "rows.Other(vault).Get(id)", key, false, [][]byte{k}, func(_ map[string]string, data string, found bool) (string, bool) {
				if !found {
					return yes(false) + blank, true
				}
				return yes(true) + data, fine(data)
			}},
			{"mustRow(uint64,uint64)" + rowKind, "rows.Other(vault).Must(id)", key, false, [][]byte{k}, func(_ map[string]string, data string, found bool) (string, bool) {
				return raw(data), found && fine(data)
			}},
			{"rowOr(uint64,uint64," + rowKind + ")" + rowKind, "rows.Other(vault).GetOr(id, row)", key, false, [][]byte{k, []byte(r)}, func(_ map[string]string, data string, found bool) (string, bool) {
				if !found {
					data = r
				}
				return raw(data), fine(data)
			}},
			{"hasRow(uint64,uint64)bool", "rows.Other(vault).Exists(id)", key, false, [][]byte{k}, func(_ map[string]string, _ string, found bool) (string, bool) {
				return yes(found), true
			}},
			{"credit(uint64,uint64,uint64)uint64", "rows.Other(vault).Part(id).Amount", key, true, [][]byte{k, word(n)}, func(b map[string]string, data string, found bool) (string, bool) {
				if len(data) < 40 {
					return "", false
				}
				sum := whole([]byte(data[32:40])).Uint64() + n
				b[key] = data[:32] + string(word(sum)) + data[40:]
				return raw(string(word(sum))), sum >= n
			}},
			{"settle(uint64,uint64,bool)bool", "rows.Other(vault).Part(id).Paid = paid", key, true, [][]byte{k, encode(t, "bool", on)}, func(b map[string]string, data string, found bool) (string, bool) {
				if len(data) < 41 {
					return "", false
				}
				all := []byte(data)
				setBit(all[40:], 1, on)
				b[key] = string(all)
				return yes(data[40]&0x80 != 0), true
			}},
			{"countOr(uint64,uint64,uint64)uint64", "counts.Other(vault).GetOr(id, n)", key, false, [][]byte{k, word(n)}, func(_ map[string]string, data string, found bool) (string, bool) {
				if !found {
					data = string(word(n))
				}
				return raw(data), len(data) == 8
			}},
			{"setNote(uint64,string)void", "note.Other(vault).Set(text)", "note", true, [][]byte{text(note)}, func(b map[string]string, old string, found bool) (string, bool) {
				return put(b, "note", old, string(text(note)), found)
			}},
			{"noteOr(uint64,string)string", "note.Other(vault).GetOr(text)", "note", false, [][]byte{text(note)}, func(_ map[string]string, data string, found bool) (string, bool) {
				if !found {
					data = string(text(note))
				}
				return raw(data), true
			}},
			{"newBig(uint64)bool", "big.Other(vault).Create()", "big", true, nil, func(b map[string]string, old string, found bool) (string, bool) {
				return create(b, "big", old, 300*rowBytes, found)
			}},
			{"setBig(uint64,uint64," + rowKind + ")void", "big.Other(vault).Part()[i] = row", "big", true, [][]byte{word(i), []byte(r)}, func(b map[string]string, data string, found bool) (string, bool) {
				if i >= 300 {
					at = "big.Other(vault).Part()[i]"
				}
				if !found || i >= 300 {
					return "", false
				}
				b["big"] = data[:i*rowBytes] + r + data[(i+1)*rowBytes:]
				return "", true
			}},
			{"bigAt(uint64,uint64)" + rowKind, "big.Other(vault).Part()[i]", "big", false, [][]byte{word(i)}, func(_ map[string]string, data string, found bool) (string, bool) {
				if !found || i >= 300 {
					return "", false
				}
				return raw(data[i*rowBytes:][:rowBytes]), true
			}},
			{"rawGet(uint64,byte[])(byte[],bool)", "OtherBoxGet(vault, name)", name, false, nil, func(_ map[string]string, data string, found bool) (string, bool) {
				return ret(t, "(string,bool)", []any{data, found}), true
			}},
			{"rawLen(uint64,byte[])(uint64,bool)", "OtherBoxLen(vault, name)", name, false, nil, func(_ map[string]string, data string, found bool) (string, bool) {
				return ret(t, "(uint64,bool)", []any{uint64(len(data)), found}), true
			}},
			{"rawExtract(uint64,byte[],uint64,uint64)byte[]", "OtherBoxExtract(vault, name, start, n)", name, false, [][]byte{word(start), word(count)}, func(_ map[string]string, data string, found bool) (string, bool) {
				if !found || start > uint64(len(data)) || count > uint64(len(data))-start {
					return "", false
				}
				return ret(t, "string", data[start:start+count]), true
			}},
			{"rawCreate(uint64,byte[],uint64)bool", "OtherBoxCreate(vault, name, n)", name, true, [][]byte{word(count)}, func(b map[string]string, old string, found bool) (string, bool) {
				return create(b, name, old, count, found)
			}},
			{"rawDelete(uint64,byte[])bool", "OtherBoxDelete(vault, name)", name, true, nil, func(b map[string]string, _ string, found bool) (string, bool) {
				delete(b, name)
				return yes(found), true
			}},
			{"rawPut(uint64,byte[],byte[])void", "OtherBoxPut(vault, name, data)", name, true, [][]byte{text(fill)}, func(b map[string]string, old string, found bool) (string, bool) {
				return put(b, name, old, fill, found)
			}},
			{"rawResize(uint64,byte[],uint64)void", "OtherBoxResize(vault, name, n)", name, true, [][]byte{word(count)}, func(b map[string]string, old string, found bool) (string, bool) {
				b[name] = (old + strings.Repeat("\x00", int(count)))[:count]
				return "", found
			}},
			{"rawReplace(uint64,byte[],uint64,byte[])void", "OtherBoxReplace(vault, name, start, data)", name, true, [][]byte{word(start), text(fill)}, func(b map[string]string, old string, found bool) (string, bool) {
				if !found || start > uint64(len(old)) || uint64(len(fill)) > uint64(len(old))-start {
					return "", false
				}
				b[name] = old[:start] + fill + old[start+uint64(len(fill)):]
				return "", true
			}},
			{"rawSplice(uint64,byte[],uint64,uint64,byte[])void", "OtherBoxSplice(vault, name, start, n, data)", name, true, [][]byte{word(start), word(count), text(fill)}, func(b map[string]string, old string, found bool) (string, bool) {
				if !found || start > uint64(len(old)) || count > uint64(len(old))-start || uint64(len(fill)) > uint64(len(old))-start {
					return "", false
				}
				b[name] = (old[:start] + fill + old[start+count:] + strings.Repeat("\x00", len(old)))[:len(old)]
				return "", true
			}},
		}
		d := list[rng.Intn(len(list))]
		if strings.HasPrefix(d.sig, "raw") {
			d.args = append([][]byte{text(name)}, d.args...)
		}
		return d
	}
	for step := range steps {
		from, vault := o.apps[rng.Intn(len(o.apps))], o.apps[rng.Intn(len(o.apps))]
		next := o.m.clone()
		var call tx.Transaction
		result, ok, site, label := "", true, "", ""
		switch kind := rng.Intn(20); {
		case kind < 3:
			reads, family := bit(), rng.Intn(3) > 0
			next.at[from].reads, next.at[from].family = reads, family
			call, label = o.call(from, from, "share(bool,bool)void", nil, encode(t, "bool", reads), encode(t, "bool", family)), "share"
		case kind == 3:
			p := next.at[vault]
			call, label = o.call(from, vault, "shared(uint64)(bool,bool,bool)", nil, word(uint64(vault))), "shared"
			result = ret(t, "(bool,bool,bool)", []any{true, p.reads, p.family})
		case kind == 4:
			key, r := some(0, 1, 2), row()
			name := "r" + string(word(key))
			old, found := next.at[from].boxes[name]
			call, label = o.call(from, from, "myRow(uint64,"+rowKind+")void", []string{name}, word(key), []byte(r)), "myRow"
			_, ok = put(next.at[from].boxes, name, old, r, found)
		case kind < 9: // up to four applications call each other
			key, todo, hops := some(0, 1, 2), []uint64{some(0, 1, 1, 2, 3, 4)}, []uint64{}
			name := "r" + string(word(key))
			for range rng.Intn(4) {
				hops, todo = append(hops, uint64(o.apps[rng.Intn(len(o.apps))])), append(todo, some(0, 1, 2, 2, 3, 4))
			}
			ok = next.relay([]*frame{{id: from}}, vault, name, todo, hops)
			call, label = o.call(from, vault, "relay(uint64,uint64,uint64[],uint64[],uint64)void", nil,
				word(uint64(vault)), word(key), encode(t, "uint64[]", todo), encode(t, "uint64[]", hops), word(0)), "relay"
			call.Fee.Raw, call.ForeignApps, call.Boxes = 5000, slices.Clone(o.apps), []tx.BoxRef{{Index: uint64(slices.Index(o.apps, vault) + 1), Name: []byte(name)}}
		default:
			d := pick()
			label = d.sig
			refs := []string{d.name}
			if lost := rng.Intn(15) == 0; lost || d.name == "" || len(d.name) > 64 {
				refs, ok = nil, false
			}
			call = o.call(from, vault, d.sig, refs, append([][]byte{word(uint64(vault))}, d.args...)...)
			allowed := ok && next.may([]*frame{{id: from}}, vault, d.write)
			if strings.HasPrefix(d.sig, "credit") && ok && next.may([]*frame{{id: from}}, vault, false) {
				d.text = "" // it reads first, which can fail for other reasons
			}
			if ok && !allowed {
				denied++
			}
			if ok = allowed; ok {
				data, found := next.at[vault].boxes[d.name]
				at = ""
				if result, ok = d.run(next.at[vault].boxes, data, found); !ok {
					site = cmp.Or(at, d.text)
				}
			} else if !strings.HasPrefix(d.text, "big") { // a bad index fails first
				site = d.text
			}
		}
		r := o.run(fmt.Sprintf("%d.%s", step, label), call)
		if (r.FailureMessage == "") != ok {
			t.Fatalf("%s step %d %s from %d to %d %x: the model says %v, got %q", o.arm, step, label, from, vault, call.ApplicationArgs, ok, r.FailureMessage)
		}
		if !ok {
			traps++
			last := &o.records[len(o.records)-1]
			if last.Result.Outcome != "trap" {
				t.Fatal(last.Result.Outcome, r.FailureMessage)
			}
			if c != nil && label != "relay" { // the failure of a relay can be in another application
				if last.Result.Site = c.site(t, failurePC(*last)); site != "" && last.Result.Site != site {
					t.Fatalf("step %d %s failed at %q, want %q: %s", step, label, last.Result.Site, site, r.FailureMessage)
				}
			}
			continue
		}
		o.m = next
		if result != "" {
			sameLogs(t, r, result)
		} else {
			sameLogs(t, r)
		}
		o.same(names)
	}
	return traps, denied
}

func TestM1OtherBoxes(t *testing.T) {
	fixture(t, "otherbox", func(w *world, c *compiled) {
		otherEdges(newOthers(w, false, 0, 0, 1, 1), c)
		o := newOthers(w, false, 0, 0, 1, 1)
		traps, denied := othersLife(o, c, 3000, 82)
		t.Logf("boxes of other applications: %d of 3000 random calls fail, %d of them without permission", traps, denied)
		if traps < 800 || denied < 400 {
			t.Fatal("too few failures", traps, denied)
		}
	})
}

// otherEdges has one check for each line of the table in the specification
// that random calls do not reach.
func otherEdges(o *otherWorld, c *compiled) {
	t := o.t
	vault, sister, stranger, poor := o.apps[0], o.apps[1], o.apps[2], o.apps[3]
	yes, no := encode(t, "bool", true), encode(t, "bool", false)
	row := encode(t, rowKind, []any{o.addrs[2][:], uint64(7), true, false})
	key := "r" + string(word(1))
	const get, set = "mustRow(uint64,uint64)" + rowKind, "setRow(uint64,uint64," + rowKind + ")void"
	const read, write, share = "rows.Other(vault).Must(id)", "rows.Other(vault).Set(id, row)", "share(bool,bool)void"
	fails := func(message, site string, group ...tx.Transaction) {
		t.Helper()
		contains(t, o.ends(c, "trap", site, group...).FailureMessage, message)
	}
	reads := func(from, id basics.AppIndex) tx.Transaction {
		return o.call(from, id, get, []string{key}, word(uint64(id)), word(1))
	}
	writes := func(from, id basics.AppIndex) tx.Transaction {
		return o.call(from, id, set, []string{key}, word(uint64(id)), word(1), row)
	}
	o.ends(c, "approve", "", o.call(vault, vault, "myRow(uint64,"+rowKind+")void", []string{key}, word(1), row))
	// The four combinations of settings for a sister and a stranger.
	for i := range 4 {
		open, family := i&1 > 0, i&2 > 0
		o.ends(c, "approve", "", o.call(vault, vault, share, nil, encode(t, "bool", open), encode(t, "bool", family)))
		for _, from := range []basics.AppIndex{sister, stranger} {
			kin := map[basics.AppIndex]string{sister: "family", stranger: "foreign"}[from]
			if open || family && kin == "family" {
				sameLogs(t, o.ends(c, "approve", "", reads(from, vault)), "\x15\x1f\x7c\x75"+string(row))
			} else {
				fails(fmt.Sprintf("%s app %d may not read box of %d", kin, from, vault), read, reads(from, vault))
			}
			if family && kin == "family" {
				o.ends(c, "approve", "", writes(from, vault))
			} else {
				fails(fmt.Sprintf("%s app %d may not write box of %d", kin, from, vault), write, writes(from, vault))
			}
		}
	}
	// An application needs no permission for its own boxes. Its number has to
	// be written out: neither zero nor a place in the reference list works.
	sameLogs(t, o.ends(c, "approve", "", reads(vault, vault)), "\x15\x1f\x7c\x75"+string(row))
	for _, id := range []uint64{0, 1} {
		a := reads(vault, vault)
		a.ApplicationArgs[1] = word(id)
		fails("invalid Box reference", read, a)
		a = reads(sister, vault)
		a.ApplicationArgs[1] = word(id)
		fails("invalid Box reference", read, a)
	}
	// The name alone is no reference.
	a := reads(sister, vault)
	a.Boxes[0].Index = 0
	fails("invalid Box reference", read, a)
	a = reads(sister, vault)
	a.Boxes = nil
	fails("invalid Box reference", read, a)
	// The owner pays for a new box, and the quota counts the caller's references.
	big := func(id basics.AppIndex, refs int) tx.Transaction {
		a := o.call(sister, id, "newBig(uint64)bool", []string{"big"}, word(uint64(id)))
		a.Boxes = a.Boxes[:refs]
		return a
	}
	quota := (300*rowBytes + 2047) / 2048
	contains(t, o.ends(c, "budget", "big.Other(vault).Create()", big(vault, quota-1)).FailureMessage, "write budget exceeded")
	sameLogs(t, o.ends(c, "approve", "", big(vault, quota)), ret(t, "bool", true))
	o.m.at[vault].reads, o.m.at[vault].family = true, true
	o.m.at[vault].boxes = map[string]string{key: string(row), "big": strings.Repeat("\x00", 300*rowBytes)}
	o.same([]string{key, "big"})
	// A clear program can change the settings, but only if it approves.
	for _, who := range []int{0, 5} {
		outcome := map[int]string{0: "approve", 5: discarded}[who]
		o.id = sister
		join, leave := o.app(who, ""), o.app(who, "")
		join.OnCompletion, leave.OnCompletion = tx.OptInOC, tx.ClearStateOC
		o.ends(c, "approve", "", join)
		o.ends(c, outcome, "", leave)
		if who == 0 {
			o.m.at[sister].reads = true
			o.same(nil)
			o.ends(c, "approve", "", o.call(sister, sister, share, nil, no, yes))
			o.m.at[sister].reads, o.m.at[sister].family = false, true
		}
		o.same(nil)
	}
	// Settings of the creation call hold from the start and survive an update.
	o.id = 0
	born := o.create(0, 0, 0, 0, method("born(bool,bool)void"), no, yes)
	born.ExtraProgramPages = 1
	o.ends(c, "approve", "", born)
	child := o.id
	o.earlier = append(o.earlier, child)
	o.m.at[child] = &place{family: true, boxes: map[string]string{}}
	o.same(nil)
	// It has no Algo, so a sister cannot create a box there. No instruction
	// fails, the ledger refuses the result.
	r := o.run("poor", o.call(sister, child, "newRow(uint64,uint64)bool", []string{key}, word(uint64(child)), word(1)))
	contains(t, r.FailureMessage, "balance 0 below min")
	// A stranger between two members of the family: the second one must not
	// write what the first one has read.
	relay := func(steps ...uint64) tx.Transaction {
		hops := []uint64{uint64(stranger), uint64(sister)}
		a := o.call(vault, vault, "relay(uint64,uint64,uint64[],uint64[],uint64)void", []string{key}, word(uint64(vault)), word(1),
			encode(t, "uint64[]", steps), encode(t, "uint64[]", hops), word(0))
		a.Fee.Raw, a.ForeignApps, a.Boxes = 3000, []basics.AppIndex{stranger, sister}, a.Boxes[:6]
		return a
	}
	o.ends(c, "approve", "", relay(0, 0, 2))
	o.ends(c, "approve", "", relay(1, 0, 1))
	contains(t, o.run("reentry", relay(1, 0, 2)).FailureMessage, "may not write family-shared box")
	contains(t, o.run("reentry", relay(2, 0, 2)).FailureMessage, "may not write family-shared box")
	o.m.at[vault].boxes[key] = string(row[:32]) + string(word(2)) + string(row[40:])
	o.same([]string{key})
	// The boxes of a deleted application stay, but nobody can use them.
	o.ends(c, "approve", "", o.call(poor, poor, share, nil, yes, yes))
	o.ends(c, "approve", "", o.call(poor, poor, "myRow(uint64,"+rowKind+")void", []string{key}, word(1), row))
	o.ends(c, "approve", "", reads(stranger, poor))
	o.id = poor
	end := o.app(1, "")
	end.OnCompletion = tx.DeleteApplicationOC
	o.ends(c, "approve", "", end)
	fails("does not exist", read, reads(stranger, poor))
	fails("does not exist", write, writes(stranger, poor))
	o.m.at[poor] = &place{creator: 1, gone: true, boxes: map[string]string{key: string(row)}}
	o.same([]string{key})
	gone := o.call(stranger, poor, "shared(uint64)(bool,bool,bool)", nil, word(uint64(poor)))
	sameLogs(t, o.ends(c, "approve", "", gone), ret(t, "(bool,bool,bool)", []any{false, false, false}))
}

// The PuyaPy form has the operations of the AVM and builds names and records
// by hand. The same calls succeed and store the same bytes.
func TestM1PuyaOtherBoxes(t *testing.T) {
	dir := os.Getenv("M1_PUYA")
	if _, e := os.Stat(filepath.Join(dir, "OtherBox.approval.bin")); dir == "" || e != nil {
		t.Skip("m1/run.sh found no PuyaPy 5.10.1")
	}
	load := func(name string) []byte { b, e := os.ReadFile(filepath.Join(dir, name)); check(t, e); return b }
	theirs := open(t, "PuyaPy", pair{load("OtherBox.approval.bin"), load("OtherBox.clear.bin")})
	defer theirs.l.Close()
	fixture(t, "otherbox", func(w *world, c *compiled) {
		ours, other := newOthers(w, false, 0, 0, 1, 1), newOthers(theirs, true, 0, 0, 1, 1)
		if !slices.Equal(ours.apps, other.apps) {
			t.Fatal("other applications")
		}
		othersLife(ours, c, 3000, 83)
		traps, _ := othersLife(other, nil, 3000, 83)
		costs, sums := map[string]int{}, map[string][3]int{}
		for _, r := range w.records {
			if r.Failure == "" {
				costs[r.Name] = r.Cost
			}
		}
		for _, r := range theirs.records {
			_, sig, call := strings.Cut(r.Name, ".")
			if cost, ok := costs[r.Name]; ok && call && r.Failure == "" {
				n := sums[sig]
				sums[sig] = [3]int{n[0] + 1, n[1] + cost, n[2] + r.Cost}
			}
		}
		for _, sig := range slices.Sorted(maps.Keys(sums)) {
			n := sums[sig]
			t.Logf("%-60.60s %4d calls, cost %4d here, %4d in PuyaPy", sig, n[0], n[1]/n[0], n[2]/n[0])
		}
		t.Logf("PuyaPy other boxes: %d of %d groups fail, %d bytes here and %d there", traps, len(theirs.records), len(w.code.approval), len(theirs.code.approval))
	})
}
