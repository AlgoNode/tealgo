//go:build goavm_m0

package logic

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	tx "github.com/algorand/go-algorand/data/transactions"
)

func TestM1Boxes(t *testing.T) {
	fixture(t, "boxes", func(w *world, c *compiled) {
		create := w.create(0, 0, 0, 0, "")
		create.ExtraProgramPages = 1
		w.ends(c, "approve", "", create)
		fund := w.pay(1, 1e8)
		w.ends(c, "approve", "", w.app(1, ""), fund)
		// with gives a call its method, boxes and enough quota.
		with := func(sig string, boxes []string, args ...[]byte) tx.Transaction {
			a := w.app(1, method(sig), args...)
			for _, b := range boxes {
				a.Boxes = append(a.Boxes, tx.BoxRef{Name: []byte(b)})
			}
			for len(a.Boxes) < 8 {
				a.Boxes = append(a.Boxes, tx.BoxRef{})
			}
			if len(args) > 0 && len(args[len(args)-1]) > 2000 {
				a.Fee.Raw = 2000 // with the surcharge for long arguments
			}
			return a
		}
		same := func(name string, want []byte) {
			t.Helper()
			if got := w.box(name); !bytes.Equal(got, want) || (got == nil) != (want == nil) {
				t.Fatalf("box %x holds %x, want %x", name, got, want)
			}
		}
		put := func(name string, data []byte) {
			t.Helper()
			b := []string{name}
			if w.box(name) != nil {
				w.ends(c, "approve", "", with("raw(byte[],uint64)(bool,bool,uint64,byte[],byte[],bool,uint64)", b, encode(t, "string", name), word(uint64(len(w.box(name))))))
			}
			if data != nil {
				w.ends(c, "approve", "", with("put(byte[],byte[])void", b, encode(t, "string", name), encode(t, "string", string(data))))
			}
			same(name, data)
		}

		// With a surcharge an argument can fill a value. The bounds cover it.
		for _, n := range []int{2046, 2047, 4094} {
			long := fmt.Sprint("long", n)
			w.ends(c, "approve", "", with("put(byte[],byte[])void", []string{long}, encode(t, "string", long), encode(t, "string", strings.Repeat("a", n))))
			same(long, []byte(strings.Repeat("a", n)))
		}

		// The name and value bytes come from the compiler plan.
		who := w.addrs[4][:]
		name := "p:" + string(who)
		w.boxes = []string{name}
		position, must, drop := "position(address)(bool,uint64,bool,uint64)", "mustPosition(address)uint64", "dropPosition(address)bool"
		sees := func(on bool, n, or uint64) {
			t.Helper()
			sameLogs(t, w.ends(c, "approve", "", with(position, w.boxes, who)), ret(t, "(bool,uint64,bool,uint64)", []any{on, n, on, or}))
		}
		sees(false, 0, 7)
		w.ends(c, "trap", "positions[who]", with(must, w.boxes, who))
		sameLogs(t, w.ends(c, "approve", "", with(drop, w.boxes, who)), ret(t, "bool", false))
		w.ends(c, "approve", "", with("setPosition(address,uint64)void", w.boxes, who, word(42)))
		same(name, unhex("000000000000002a"))
		sees(true, 42, 42)
		sameLogs(t, w.ends(c, "approve", "", with(must, w.boxes, who)), ret(t, "uint64", uint64(42)))
		w.ends(c, "trap", "positions[who]", with(must, []string{"p:other"}, who)) // no reference
		sameLogs(t, w.ends(c, "approve", "", with(drop, w.boxes, who)), ret(t, "bool", true))
		same(name, nil)
		for _, bad := range []string{"", "1234567", "123456789"} {
			put(name, []byte(bad))
			w.ends(c, "trap", "positions[who]", with(position, w.boxes, who))
			w.ends(c, "trap", "positions[who]", with(must, w.boxes, who))
			if bad != "" { // Put needs the same size
				w.ends(c, "trap", "positions[who] = amount", with("setPosition(address,uint64)void", w.boxes, who, word(1)))
			}
			sameLogs(t, w.ends(c, "approve", "", with(drop, w.boxes, who)), ret(t, "bool", true))
		}

		// Dynamic keys keep their length bytes, dynamic values their offsets.
		const row = "(bool,string[],address,byte[][2])"
		key := "entries:\x00\x04name"
		w.boxes = []string{key}
		get := "entry(string)(" + row + ",bool)"
		zero := []any{false, []any{}, make([]byte, 32), []any{[]byte{}, []byte{}}}
		sameLogs(t, w.ends(c, "approve", "", with(get, w.boxes, encode(t, "string", "name"))), ret(t, "("+row+",bool)", []any{zero, false}))
		v := []any{true, []any{"a", "", "bc"}, who, []any{[]byte("left"), []byte{}}}
		w.ends(c, "approve", "", with("setEntry(string,"+row+")void", w.boxes, encode(t, "string", "name"), encode(t, row, v)))
		same(key, encode(t, row, v))
		// Another length replaces the box.
		short := []any{false, []any{"abc"}, who, []any{[]byte{}, []byte("r")}}
		for _, other := range [][]any{short, v} {
			w.ends(c, "approve", "", with("setEntry(string,"+row+")void", w.boxes, encode(t, "string", "name"), encode(t, row, other)))
			same(key, encode(t, row, other))
		}
		sameLogs(t, w.ends(c, "approve", "", with(get, w.boxes, encode(t, "string", "name"))), ret(t, "("+row+",bool)", []any{v, true}))
		broken := append([]byte{}, w.box(key)...)
		broken[0] |= 1 // padding of the bool
		put(key, broken)
		w.ends(c, "trap", "", with(get, w.boxes, encode(t, "string", "name")))
		// A name of 64 bytes fits, one of 65 does not.
		long := strings.Repeat("n", 54)
		w.ends(c, "approve", "", with("setEntry(string,"+row+")void", []string{"entries:\x00\x36" + long}, encode(t, "string", long), encode(t, row, v)))
		w.ends(c, "trap", "entries[name] = e", with("setEntry(string,"+row+")void", nil, encode(t, "string", long+"n"), encode(t, row, v)))

		const grid = "uint32[2][3]"
		names := []string{"p\x05\x01\x00", string(word(9)), "grid\x80"}
		w.boxes = names
		at := []byte{5, 1, 0}
		all := "(bool,bool,uint256,bool," + grid + ",bool)"
		others := "others((uint8,uint16),uint64,bool)" + all
		cell := func(n uint32) []any { return []any{n, n + 1} }
		empty := []any{[]any{uint32(0), uint32(0)}, []any{uint32(0), uint32(0)}, []any{uint32(0), uint32(0)}}
		sameLogs(t, w.ends(c, "approve", "", with(others, names, at, word(9), []byte{128})),
			ret(t, all, []any{false, false, whole([]byte{0}), false, empty, false}))
		full := []any{cell(1), cell(3), cell(5)}
		w.ends(c, "approve", "", with("setOthers((uint8,uint16),bool,uint64,uint256,bool,"+grid+")void", names,
			at, []byte{128}, word(9), encode(t, "uint256", whole([]byte{77})), []byte{128}, encode(t, grid, full)))
		same(names[0], []byte{128})
		sameLogs(t, w.ends(c, "approve", "", with(others, names, at, word(9), []byte{128})),
			ret(t, all, []any{true, true, whole([]byte{77}), true, full, true}))

		w.boxes = []string{string(word(20)), string(word(5))}
		sameLogs(t, w.ends(c, "approve", "", with("eager(uint64)uint256", w.boxes, word(20))),
			string(word(20)), string(word(21)), string(word(20)), string(word(3)), ret(t, "uint256", whole([]byte{21})))

		// Raw operations, with 40 zero bytes to start with.
		w.boxes = []string{"raw"}
		const out = "(bool,bool,uint64,byte[],byte[],bool,uint64)"
		data := make([]byte, 41)
		copy(data, "\x00XYbc")
		sameLogs(t, w.ends(c, "approve", "", with("raw(byte[],uint64)"+out, w.boxes, encode(t, "string", "raw"), word(40))),
			ret(t, out, []any{true, false, uint64(41), []byte("\x00abc\x00"), data, true, uint64(0)}))
		same("raw", nil)
		w.ends(c, "trap", "BoxReplace(name, 1, \"abc\")", with("raw(byte[],uint64)"+out, w.boxes, encode(t, "string", "raw"), word(3)))
		w.ends(c, "trap", "BoxCreate(name, size)", with("raw(byte[],uint64)"+out, w.boxes, encode(t, "string", ""), word(3)))

		// A box of 4097 bytes has a length but no whole value.
		sizes, wholes := "sizeOf(byte[])(uint64,bool)", "whole(byte[])(uint64,bool)"
		for _, n := range []uint64{4096, 4097} {
			w.boxes = []string{string(word(n))}
			id := encode(t, "string", w.boxes[0])
			w.ends(c, "approve", "", with("make(byte[],uint64)bool", w.boxes, id, word(n)))
			w.ends(c, "trap", "BoxCreate(name, size)", with("make(byte[],uint64)bool", w.boxes, id, word(n+1)))
			sameLogs(t, w.ends(c, "approve", "", with(sizes, w.boxes, id)), ret(t, "(uint64,bool)", []any{n, true}))
			if n == 4096 {
				sameLogs(t, w.ends(c, "approve", "", with(wholes, w.boxes, id)), ret(t, "(uint64,bool)", []any{n, true}))
			} else {
				w.ends(c, "trap", "BoxGet(name)", with(wholes, w.boxes, id))
			}
		}
	})
}
