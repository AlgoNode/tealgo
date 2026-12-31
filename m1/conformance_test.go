//go:build goavm_m0

package logic

import (
	"strings"
	"testing"

	"github.com/algorand/go-algorand/data/basics"
	tx "github.com/algorand/go-algorand/data/transactions"
)

func as(a tx.Transaction, oc tx.OnCompletion) tx.Transaction { a.OnCompletion = oc; return a }

// Rules of the language that no other contract here exercises.
func conformance(t *testing.T, use func(w *world, c *compiled)) {
	fixture(t, "conformance", func(w *world, c *compiled) {
		w.ends(c, "approve", "", as(w.create(2, 1, 2, 1, ""), tx.OptInOC))
		use(w, c)
	})
}

func TestM1LocalOperations(t *testing.T) {
	conformance(t, func(w *world, c *compiled) {
		who := w.addrs[2]
		call := func(sig string, args ...[]byte) tx.Transaction {
			a := w.app(2, method(sig), append([][]byte{who[:]}, args...)...)
			return a
		}
		load := func(form uint64) tx.Transaction { return call("load(address,uint64)byte[]", word(form)) }
		put := func(kind uint64, data string) {
			t.Helper()
			w.ends(c, "approve", "", call("store(address,uint64,byte[])void", word(kind), encode(t, "string", data)))
		}
		gives := func(form uint64, want string) {
			t.Helper()
			logs := []string{ret(t, "string", want)}
			if form == 6 { // the fallback runs in every case
				logs = append([]string{"f"}, logs...)
			}
			sameLogs(t, w.ends(c, "approve", "", load(form)), logs...)
		}
		traps := func(sites map[uint64]string) {
			t.Helper()
			for form := range uint64(11) {
				if site, ok := sites[form]; ok {
					w.ends(c, "trap", site, load(form))
				}
			}
		}
		lookup, must := []string{`LLookup[uint64](who, "k")`, `LLookup[bytes](who, "k")`, `LLookup[address](who, "k")`}, []string{`LMust[uint64](who, "k")`, `LMust[bytes](who, "k")`, `LMust[address](who, "k")`}
		number, zero, none := string(word(77)), string(word(0)), string(make([]byte, 32))

		// Without the opt-in nothing counts as a missing key.
		traps(map[uint64]string{0: lookup[0], 3: must[0], 6: `LGetOr[uint64](who, "k", loud(9))`, 8: `LRaw(who, "k")`, 10: `LExists(who, "k")`})
		w.ends(c, "trap", `LPut(who, "k", 77)`, call("store(address,uint64,byte[])void", word(0), encode(t, "string", "")))
		w.ends(c, "trap", `LDelete(who, "k")`, call("store(address,uint64,byte[])void", word(3), encode(t, "string", "")))

		// The descriptors and the operations share one key. The scopes do not.
		w.ends(c, "approve", "", as(w.app(2, method("join(uint64)void"), word(41)), tx.OptInOC))
		w.holds(map[string]basics.TealValue{"k": u(42)})
		gives(0, string(word(41))+"t")
		w.ends(c, "approve", "", call("leave(address)void"))
		w.holds(nil)
		gives(0, zero+"f")
		gives(1, "f")
		gives(2, none+"f")
		gives(6, string(word(9)))
		gives(7, "none")
		gives(9, zero+"f") // the raw cell of a missing key is an integer
		gives(10, "f")
		traps(map[uint64]string{3: must[0], 4: must[1], 5: must[2], 8: "CellBytes(c)"})

		put(0, "")
		gives(0, number+"t")
		gives(3, number)
		gives(6, number)
		gives(9, number+"t")
		gives(10, "t")
		traps(map[uint64]string{1: "", 2: "", 4: "", 5: "", 7: "", 8: "CellBytes(c)"})
		put(1, "short")
		gives(1, "shortt")
		gives(4, "short")
		gives(7, "short")
		gives(8, "shortt")
		traps(map[uint64]string{0: "", 2: "", 3: "", 5: "", 6: "", 9: "CellUint(c)"})
		put(2, string(who[:]))
		gives(2, string(who[:])+"t")
		gives(5, string(who[:]))
		put(3, "")
		gives(10, "f")
		put(3, "") // deleting a missing key is no error

		// An account that the call does not list is out of reach.
		w.ends(c, "trap", lookup[0], w.app(2, method("load(address,uint64)byte[]"), w.addrs[0][:], word(0)))
	})
}

func TestM1RawParameters(t *testing.T) {
	conformance(t, func(w *world, c *compiled) {
		coin := w.must("mint", w.mint(0, "coin")).Txns[0].Txn.ApplyData.ConfigAsset
		read := func(form uint64, who basics.Address, id uint64) tx.Transaction {
			a := w.app(2, method("raws(uint64,address,uint64)byte[]"), word(form), who[:], word(id))
			a.Accounts, a.ForeignAssets, a.ForeignApps = []basics.Address{who}, []basics.AssetIndex{coin, 999999}, []basics.AppIndex{999999}
			return a
		}
		empty := basics.Address{77}
		zero, none := string(word(0)), string(make([]byte, 32))
		for _, v := range []struct {
			form uint64
			who  basics.Address
			id   uint64
			want string // or the failing operation
			fail bool
		}{
			{0, empty, uint64(coin), "coint", false},
			{1, empty, uint64(coin), "CellUint(c)", true},
			{2, empty, uint64(coin), "coint", false},
			{0, empty, 999999, "CellBytes(c)", true},
			{1, empty, 999999, zero + "f", false},
			{2, empty, 999999, "f", false},
			{3, w.addrs[0], uint64(coin), string(word(1000003)) + "t", false},
			{3, w.addrs[5], uint64(coin), zero + "f", false},
			{4, empty, uint64(w.id), string(w.addrs[0][:]) + "t", false},
			{4, empty, 999999, "CellBytes(c)", true},
			{5, empty, 999999, zero + "f", false},
			{6, w.addrs[5], 0, none + "t", false},
			{6, empty, 0, none + "f", false},
			{7, empty, 0, none + "f", false},
			{0, empty, 888888, "AssetParamRaw(id, AssetName)", true},
			{4, empty, 888888, "AppParamRaw(id, AppCreator)", true},
		} {
			if v.fail {
				w.ends(c, "trap", v.want, read(v.form, v.who, v.id))
			} else {
				sameLogs(t, w.ends(c, "approve", "", read(v.form, v.who, v.id)), ret(t, "string", v.want))
			}
		}
		hidden := read(6, w.addrs[5], 0)
		hidden.Accounts = nil
		w.ends(c, "trap", "AccountParamRaw(who, AcctAuthAddr)", hidden)
	})
}

// Every combination of the two dispatch options. Lifecycle has reject for both
// and the counter trap for both.
func TestM1DispatchOptions(t *testing.T) {
	join := method("join(uint64)void")
	conformance(t, func(w *world, c *compiled) { // miss=reject action=trap
		w.ends(c, "false", "", w.app(2, "00000000"))
		w.ends(c, "false", "", w.app(2, "0000"))
		w.ends(c, "false", "", w.app(2, ""))
		w.ends(c, "trap", "", as(w.app(2, join, word(1)), tx.CloseOutOC))
		w.ends(c, "trap", "", as(w.app(2, method("leave(address)void"), w.addrs[2][:]), tx.OptInOC))
		// Neither option concerns the arguments.
		w.ends(c, "trap", "", as(w.app(2, join), tx.OptInOC))
		w.ends(c, "trap", "", as(w.app(2, join, word(1), nil), tx.OptInOC))
		w.earlier, w.id = append(w.earlier, w.id), 0
		w.ends(c, "false", "", w.create(2, 1, 2, 1, "00000000"))
		w.ends(c, "trap", "", w.create(2, 1, 2, 1, join, word(1)))
		// The two IDs differ only during the creation.
		r := w.ends(c, "approve", "", w.create(2, 1, 2, 1, method("start()(uint64,uint64)")))
		sameLogs(t, r, ret(t, "(uint64,uint64)", []any{uint64(0), uint64(w.id)}))
		w.ends(c, "trap", "", w.app(0, method("start()(uint64,uint64)")))
	})
}

func TestM1DispatchMix(t *testing.T) {
	fixture(t, "dispatch", func(w *world, c *compiled) { // miss=trap action=reject
		hello := method("hello(uint8)uint8")
		w.ends(c, "trap", "", as(w.create(0, 0, 0, 0, ""), tx.OptInOC))
		w.ends(c, "false", "", w.create(0, 0, 0, 0, hello, []byte{1}))
		w.ends(c, "approve", "", w.create(0, 0, 0, 0, ""))
		w.ends(c, "trap", "", w.app(2, "00000000"))
		w.ends(c, "trap", "", w.app(2, "0000"))
		w.ends(c, "trap", "", w.app(2, ""))
		w.ends(c, "false", "", as(w.app(2, hello, []byte{1}), tx.OptInOC))
		w.ends(c, "false", "", as(w.app(2, hello), tx.OptInOC)) // before the argument count
		w.ends(c, "trap", "", w.app(2, hello))
		w.ends(c, "approve", "", as(w.app(2, ""), tx.OptInOC))
		sameLogs(t, w.ends(c, "approve", "", w.app(2, hello, []byte{9})), ret(t, "uint8", uint8(9)))
	})
}

func TestM1BoxFailures(t *testing.T) {
	conformance(t, func(w *world, c *compiled) {
		w.boxes = []string{"b"}
		w.must("fund", w.pay(1, 1e8))
		call := func(form, a, b uint64, data string) tx.Transaction {
			x := w.app(2, method("box(uint64,uint64,uint64,byte[])byte[]"), word(form), word(a), word(b), encode(t, "string", data))
			x.Boxes = []tx.BoxRef{{Name: []byte("b")}}
			return x
		}
		gives := func(form, a, b uint64, data, want string) {
			t.Helper()
			sameLogs(t, w.ends(c, "approve", "", call(form, a, b, data)), ret(t, "string", want))
		}
		create, extract, replace, splice, resize := `BoxCreate("b", a)`, `BoxExtract("b", a, b)`, `BoxReplace("b", a, data)`, `BoxSplice("b", a, b, data)`, `BoxResize("b", a)`
		// Nothing but Delete accepts a missing box.
		w.ends(c, "trap", extract, call(1, 0, 0, ""))
		w.ends(c, "trap", replace, call(2, 0, 0, ""))
		w.ends(c, "trap", splice, call(3, 0, 0, ""))
		w.ends(c, "trap", resize, call(4, 4, 0, ""))
		gives(5, 0, 0, "", "f")
		w.ends(c, "trap", create, call(0, 32769, 0, ""))
		gives(0, 4, 0, "", "t")
		gives(0, 4, 0, "", "f")
		w.ends(c, "trap", create, call(0, 5, 0, ""))
		gives(2, 1, 0, "XY", "\x00XY\x00t")
		w.ends(c, "trap", replace, call(2, 3, 0, "XY"))
		gives(1, 1, 2, "", "XY")
		gives(1, 4, 0, "", "")
		w.ends(c, "trap", extract, call(1, 5, 0, ""))
		w.ends(c, "trap", extract, call(1, 3, 2, ""))
		w.ends(c, "trap", extract, call(1, 1, top, ""))
		gives(3, 1, 1, "", "\x00Y\x00\x00t")
		gives(3, 0, 1, "abc", "abcYt")
		w.ends(c, "trap", splice, call(3, 5, 0, ""))
		w.ends(c, "trap", splice, call(3, 3, 2, ""))
		w.ends(c, "trap", splice, call(3, 1, top, ""))
		gives(4, 6, 0, "", "abcY\x00\x00t")
		gives(4, 2, 0, "", "abt")
		w.ends(c, "trap", resize, call(4, 32769, 0, ""))
		w.ends(c, "trap", "Trap()", call(9, 0, 0, ""))
		hidden := call(5, 0, 0, "")
		hidden.Boxes = nil
		w.ends(c, "trap", `BoxDelete("b")`, hidden)
		gives(5, 0, 0, "", "t")
	})
}

// An Access list leaves only the two implicit references.
func TestM1AccessReferences(t *testing.T) {
	conformance(t, func(w *world, c *compiled) {
		sel := method("refs(account,application)(address,uint64)")
		call := func(who, called byte) tx.Transaction {
			a := w.app(2, sel, []byte{who}, []byte{called})
			a.Access = []tx.ResourceRef{{Address: w.addrs[7]}, {App: w.id + 9}}
			return a
		}
		sameLogs(t, w.ends(c, "approve", "", call(0, 0)), ret(t, "(address,uint64)", []any{w.addrs[2][:], uint64(w.id)}))
		w.ends(c, "trap", "", call(1, 0))
		w.ends(c, "trap", "", call(0, 1))
		mixed := call(0, 0)
		mixed.Accounts = []basics.Address{w.addrs[7]}
		w.ends(c, "pre-execution", "", mixed)
	})
}

func TestM1StateLimits(t *testing.T) {
	conformance(t, func(w *world, c *compiled) {
		put := func(key, value int) tx.Transaction {
			return w.app(2, method("put(byte[],byte[])void"), encode(t, "string", strings.Repeat("x", key)), encode(t, "string", strings.Repeat("v", value)))
		}
		w.ends(c, "trap", "GPut(key, value)", put(65, 1))
		w.ends(c, "trap", "GPut(key, value)", put(64, 65))
		w.ends(c, "approve", "", put(64, 64))
		w.ends(c, "trap", "GPut(key, value)", put(1, 1)) // one byte slice is declared

		// Reject ends the call, also from a helper, and takes the writes along.
		w.ends(c, "false", "", w.app(2, method("give(bool)uint64"), []byte{128}))
		w.holds(map[string]basics.TealValue{strings.Repeat("x", 64): s(strings.Repeat("v", 64))})
		sameLogs(t, w.ends(c, "approve", "", w.app(2, method("give(bool)uint64"), []byte{0})), ret(t, "uint64", uint64(5)))

		// The result is a log like the others: 32 of them, 1,024 bytes in all.
		out := method("logs(uint64,uint64)uint64")
		w.ends(c, "approve", "", w.app(2, out, word(31), word(0)))
		w.ends(c, "trap", "", w.app(2, out, word(32), word(0)))
		w.ends(c, "trap", "Log(ZeroBytes(size))", w.app(2, out, word(33), word(0)))
		w.ends(c, "approve", "", w.app(2, out, word(1), word(1012)))
		w.ends(c, "trap", "", w.app(2, out, word(1), word(1013)))

		// A smaller local schema than the source declares fails at the write.
		w.earlier, w.id = append(w.earlier, w.id), 0
		w.ends(c, "approve", "", as(w.create(2, 1, 1, 0, ""), tx.OptInOC))
		store := func(kind uint64) tx.Transaction {
			return w.app(0, method("store(address,uint64,byte[])void"), w.addrs[0][:], word(kind), encode(t, "string", "b"))
		}
		w.ends(c, "approve", "", store(0))
		w.ends(c, "trap", `LPut(who, "k", data)`, store(1))
	})
}
