//go:build goavm_m0

package logic

import (
	"strings"
	"testing"

	"github.com/algorand/go-algorand/data/basics"
	tx "github.com/algorand/go-algorand/data/transactions"
)

func TestM1Raw(t *testing.T) {
	fixture(t, "raw", func(w *world, c *compiled) {
		create := w.create(0, 0, 0, 0, "")
		create.ExtraProgramPages = 1
		w.ends(c, "approve", "", create)
		const pair = "(string,bool)"
		const out = "(byte[],byte[],byte[],uint64)"
		sel := method("bytesOf(uint64," + pair + ",account,uint8)" + out)
		for _, a := range []string{"", "\x07", "\x00\x00\x01", "\x00\x00\x00\x00\x00\x00\x02\x00"} {
			r := w.ends(c, "approve", "", w.app(1, sel, []byte(a), []byte("not a pair"), []byte("\x00\x01"), []byte{3}))
			n := uint64(3)
			for i, v := range []byte(a) {
				n += uint64(v) << (8 * (len(a) - 1 - i))
			}
			sameLogs(t, r, ret(t, out, []any{[]byte(a), []byte("not a pair"), []byte("\x00\x01"), n}))
		}
		// Raw checks nothing, but the other arguments keep their rules.
		w.ends(c, "trap", "", w.app(1, sel, nil, nil, nil, []byte{0, 3}))
		w.ends(c, "trap", "", w.app(1, sel, nil, nil, nil))
		w.ends(c, "trap", "Btoi(RawBytes(a))", w.app(1, sel, make([]byte, 9), nil, nil, []byte{3}))

		sel = method("unchecked(byte[])uint64[2]")
		sameLogs(t, w.ends(c, "approve", "", w.app(1, sel, nil)), "before", "\x15\x1f\x7c\x75"+string(word(1)))
		sameLogs(t, w.ends(c, "approve", "", w.app(1, sel, []byte("any"))), "before", "\x15\x1f\x7c\x75any")

		var first [][]byte
		sum := uint64(0)
		for i := range uint64(14) {
			first, sum = append(first, word(i*i+1)), sum+i*i+1
		}
		with := func(more ...[]byte) [][]byte { return append(append([][]byte{}, first...), more...) }
		sel = method("sixteen(" + strings.Repeat("uint64,", 14) + "bool,bool)(uint64,bool,bool)")
		for bits := range byte(4) {
			r := w.ends(c, "approve", "", w.app(1, sel, with([]byte{bits << 6})...))
			sameLogs(t, r, ret(t, "(uint64,bool,bool)", []any{sum, bits&2 != 0, bits&1 != 0}))
		}
		w.ends(c, "trap", "", w.app(1, sel, with([]byte{0x20})...))
		w.ends(c, "trap", "", w.app(1, sel, with()...))

		const tail = "(string," + pair + ",uint16)"
		sel = method("many(" + strings.Repeat("uint64,", 13) + "uint8,string," + pair + ",uint16)(uint64,string," + pair + ",uint16)")
		first[13] = []byte{200}
		sum = sum - 170 + 200
		v := []any{"fifteen", []any{"sixteen", true}, uint16(700)}
		good := encode(t, tail, v)
		want := ret(t, "(uint64,string,"+pair+",uint16)", append([]any{sum}, v...))
		sameLogs(t, w.ends(c, "approve", "", w.app(1, sel, with(good)...)), want)
		w.ends(c, "trap", "", w.app(1, sel, with(append(good, 0))...))
		w.ends(c, "trap", "", w.app(1, sel, with(good[:len(good)-1])...))
		first[13] = word(1)

		sel = method("fifteen(" + strings.Repeat("uint64,", 14) + "bool)(uint64,byte[])")
		sameLogs(t, w.ends(c, "approve", "", w.app(1, sel, with([]byte("raw"))...)), ret(t, "(uint64,byte[])", []any{sum - 200 + 1, []byte("raw")}))

		sel = method("mixed(pay," + strings.Repeat("uint64,", 13) + "appl,account,account,bool,application)((uint64,address),address,bool,uint64)")
		call := func(tail string) []tx.Transaction {
			pay := w.pay(1, 1000)
			pay.Receiver = w.addrs[2]
			call := w.app(1, sel, with([]byte(tail))...)
			call.ApplicationArgs = append(append([][]byte{}, call.ApplicationArgs[:14]...), []byte{1}, []byte(tail))
			call.Accounts = []basics.Address{w.addrs[2], w.addrs[3]}
			return []tx.Transaction{pay, w.app(2, method("bytesOf(uint64,"+pair+",account,uint8)"+out), nil, nil, nil, []byte{3}), call}
		}
		want = ret(t, "((uint64,address),address,bool,uint64)", []any{[]any{sum - 199 + 1000 - 1, w.addrs[2][:]}, w.addrs[3][:], true, uint64(w.id)})
		r := w.ends(c, "approve", "", call("\x02\x80\x00")...)
		if got := r.Txns[2].Txn.EvalDelta.Logs; len(got) != 1 || got[0] != want {
			t.Fatalf("logs %q, want %q", got, want)
		}
		w.ends(c, "trap", "", call("\x03\x80\x00")...)
		w.ends(c, "trap", "", call("\x02\x81\x00")...)
		w.ends(c, "trap", "", call("\x02\x80\x01")...)
	})
}
