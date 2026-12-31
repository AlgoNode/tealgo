//go:build goavm_m0

package logic

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/algorand/avm-abi/abi"
	"github.com/algorand/go-algorand/data/basics"
	tx "github.com/algorand/go-algorand/data/transactions"
)

// remotes opens two copies of the contract. The second one is the callee.
func remotes(t *testing.T, use func(w *world, c *compiled, peer basics.AppIndex, call func(sig string, fee uint64, args ...[]byte) tx.Transaction)) {
	fixture(t, "remote", func(w *world, c *compiled) {
		create := w.create(0, 0, 0, 0, "")
		create.ExtraProgramPages = 3
		peer := w.must("peer", create).Txns[0].Txn.ApplyData.ApplicationID
		w.id = 0
		w.must("create", create)
		w.must("fund", w.pay(0, 10_000_000))
		use(w, c, peer, func(sig string, fee uint64, args ...[]byte) tx.Transaction {
			a := w.app(1, method(sig), args...)
			a.Fee.Raw, a.ForeignApps = fee, []basics.AppIndex{peer}
			return a
		})
	})
}

// argued compares the arguments of one inner call with their expected bytes.
func argued(t *testing.T, a tx.SignedTxnWithAD, sig string, want ...[]byte) {
	t.Helper()
	want = append([][]byte{unhex(method(sig))}, want...)
	if got := a.Txn.ApplicationArgs; fmt.Sprintf("%x", got) != fmt.Sprintf("%x", want) {
		t.Fatalf("%s got %x, want %x", sig, got, want)
	}
}

func TestM1RemoteCalls(t *testing.T) {
	remotes(t, func(w *world, c *compiled, peer basics.AppIndex, call func(string, uint64, ...[]byte) tx.Transaction) {
		id, appl := word(uint64(peer)), func(fee uint64) string { return fmt.Sprintf("appl %d fee %d", peer, fee) }
		sum := func(fee, a, b, inner uint64) tx.Transaction {
			return call("askSum(uint64,uint64,uint64,uint64)uint64", fee, id, word(a), word(b), word(inner))
		}
		r := w.ends(c, "approve", "", sum(2000, 40, 2, 0))
		argued(t, inners(t, r, 0, appl(0))[0], "sum(uint64,uint64)uint64", word(40), word(2))
		sameLogs(t, r, ret(t, "uint64", uint64(42)))
		// The source decides who pays: the group, the contract or whoever is left.
		inners(t, w.ends(c, "approve", "", sum(1000, 1, 2, 1000)), 0, appl(1000))
		inners(t, w.ends(c, "approve", "", sum(1001, 1, 2, 999)), 0, appl(999))
		const ask = "Peer{ApplicationID: id, Fee: fee}.Sum(a, b)"
		w.ends(c, "trap", ask, sum(1999, 1, 2, 0))
		w.ends(c, "trap", ask, sum(1000, 1, 2, 999))
		w.ends(c, "trap", ask, sum(2000, top, 1, 0)) // a trap inside the callee
		w.ends(c, "trap", "ApplicationID: id", func() tx.Transaction { a := sum(2000, 1, 2, 0); a.ForeignApps = nil; return a }())
		r = w.ends(c, "approve", "", call("askTwice(uint64,uint64,uint64)uint64", 1000, id, word(3), word(4)))
		inners(t, r, 0, appl(1000), appl(1000))
		sameLogs(t, r, ret(t, "uint64", uint64(35)))
		for _, n := range []uint64{5, 6} {
			big, extra := n > 5, []string{"small"}[n-5:]
			r = w.ends(c, "approve", "", w.pooled(call("askQuote(uint64,uint64)(bool,string,uint64)", 3000, id, word(n)), 2)...)
			sameLogs(t, r, append(extra, ret(t, "(bool,string,uint64)", []any{big, "quoted", 2 * n}))...)
			inners(t, r, 0, appl(0), appl(0))
		}
		const row = "(uint32,bool,string)"
		one, rows := []any{uint32(9), true, "row"}, []any{[]any{uint32(1), false, ""}, []any{uint32(2), true, "two"}}
		r = w.ends(c, "approve", "", w.pooled(call("askPut(uint64,"+row+","+row+"[])("+row+","+row+"[])", 2000, id, encode(t, row, one), encode(t, row+"[]", rows)), 4)...)
		put := inners(t, r, 0, appl(0))[0]
		argued(t, put, "put("+row+","+row+"[],byte[4])("+row+","+row+"[])", encode(t, row, one), encode(t, row+"[]", rows), []byte{1, 2, 3, 4})
		sameLogs(t, r, ret(t, "("+row+","+row+"[])", []any{[]any{uint32(9), true, "row!"}, rows}))
		if got := put.EvalDelta.Logs; got[0] != "\x01\x02\x03\x04" || got[1] != logs(r)[0] {
			t.Fatalf("logs of the callee %q", got)
		}
		r = w.ends(c, "approve", "", call("askNote(uint64,string)void", 2000, id, encode(t, "string", "hello")))
		told := inners(t, r, 0, appl(0))[0]
		argued(t, told, "note(string)void", encode(t, "string", "hello"))
		if sameLogs(t, r); string(told.Txn.Note) != "told" || told.EvalDelta.Logs[0] != "hello" {
			t.Fatal("wrong call", told.Txn)
		}
	})
}

// Transaction arguments come before the call in one group.
func TestM1RemoteGroup(t *testing.T) {
	remotes(t, func(w *world, c *compiled, peer basics.AppIndex, call func(string, uint64, ...[]byte) tx.Transaction) {
		coin := w.must("mint", w.mint(0, "coin")).Txns[0].Txn.ApplyData.ConfigAsset
		deposit := func(fee, amount uint64) tx.Transaction {
			a := call("askDeposit(uint64,uint64,uint64,string)(uint64,uint64)", fee, word(uint64(peer)), word(uint64(coin)), word(amount), encode(t, "string", "memo"))
			a.ForeignAssets, a.Accounts = []basics.AssetIndex{coin}, []basics.Address{peer.Address()}
			return a
		}
		before := w.micros(peer.Address())
		r := w.ends(c, "approve", "", w.pooled(deposit(4003, 200_000), 2)...)
		list := inners(t, r, 0, "pay 200001 fee 0", "axfer 0 fee 0", fmt.Sprintf("appl %d fee 3", peer))
		argued(t, list[2], "deposit(string,pay,uint64,txn)uint64", encode(t, "string", "memo"), word(uint64(coin)))
		sameLogs(t, r, string(word(1)), string(word(0)), string(word(3)), ret(t, "(uint64,uint64)", []any{uint64(200_001), uint64(200_004)}))
		if g := list[0].Txn.Group; g.IsZero() || g != list[1].Txn.Group || g != list[2].Txn.Group || w.micros(peer.Address())-before != 200_001 {
			t.Fatal("not one group")
		}
		before = w.micros(peer.Address())
		w.ends(c, "trap", "Peer{Fee: mark(3), ApplicationID: id}.Deposit(memo, itxn.Payment{Receiver: appAddressOf(id), Amount: amount + mark(1), Fee: 0}, coin, itxn.AssetTransfer{Asset: coin, Receiver: app.Address, Amount: mark(0), Fee: 0})", w.pooled(deposit(3996, 200_000), 2)...)
		if w.micros(peer.Address()) != before {
			t.Fatal("payment kept after a failure")
		}

		// References become entries of the arrays, after those of the source.
		const answer = "(address,uint64,address,uint64)"
		who, other := w.addrs[7], w.addrs[8]
		for _, extra := range []bool{false, true} {
			a := call("askLookup(uint64,address,address,uint64,bool)"+answer, 2000, word(uint64(peer)), who[:], other[:], word(uint64(coin)), encode(t, "bool", extra))
			a.ForeignAssets, a.Accounts = []basics.AssetIndex{coin}, []basics.Address{who, other}
			r := w.ends(c, "approve", "", w.pooled(a, 3)...)
			sameLogs(t, r, ret(t, answer, []any{who[:], uint64(coin), other[:], uint64(peer)}))
			got, first := inners(t, r, 0, fmt.Sprintf("appl %d fee 0", peer))[0], byte(1)
			accounts, assets := []basics.Address{who, other}, []basics.AssetIndex{coin}
			if extra {
				first, accounts, assets = 3, append([]basics.Address{other, w.id.Address()}, accounts...), append(assets, coin)
			}
			argued(t, got, "lookup(account,asset,account,application)"+answer, []byte{first}, []byte{byte(len(assets) - 1)}, []byte{first + 1}, []byte{1})
			if fmt.Sprint(got.Txn.Accounts, got.Txn.ForeignAssets, got.Txn.ForeignApps) != fmt.Sprint(accounts, assets, []basics.AppIndex{peer}) {
				t.Fatal("wrong references", got.Txn)
			}
		}
		const row = "(uint32,bool,string)"
		const long = "(uint64,address," + row + ",address,bool,bool,uint64)"
		one := []any{uint32(9), true, "row"}
		for _, n := range []uint64{4, 5, 6} {
			a := call("askMany(uint64,uint64,address,"+row+",address)"+long, 2000, word(uint64(peer)), word(n), who[:], encode(t, row, one), other[:])
			a.Accounts = []basics.Address{who, other}
			r := w.ends(c, "approve", "", w.pooled(a, 4)...)
			sameLogs(t, r, ret(t, long, []any{n + 90, who[:], one, other[:], n > 5, n < 5, uint64(peer)}))
			args := [][]byte{word(n)}
			for i := uint64(2); i <= 12; i++ {
				args = append(args, word(i))
			}
			args = append(args, []byte{0, 13}, []byte{1}, encode(t, "("+row+",uint8,bool,bool,uint8)", []any{one, uint8(2), n > 5, n < 5, uint8(1)}))
			argued(t, r.Txns[0].Txn.EvalDelta.InnerTxns[0], "many("+strings.Repeat("uint64,", 12)+"uint16,account,"+row+",account,bool,bool,application)"+long, args...)
		}
	})
}

// answering deploys a program that logs one list, chosen by its argument. The
// first mode after the lists rejects and the next one traps.
func (w *world) answering(answers [][]string) basics.AppIndex {
	body := "txn ApplicationID\nbz ok\ntxna ApplicationArgs 1\nbtoi\nswitch"
	for i := range len(answers) + 2 {
		body += fmt.Sprintf(" m%d", i)
	}
	body += "\nerr\n"
	for i, list := range answers {
		body += fmt.Sprintf("m%d:\n", i)
		for _, text := range list {
			body += tealBytes([]byte(text)) + "\nlog\n"
		}
		body += "b ok\n"
	}
	body += fmt.Sprintf("m%d:\nint 0\nreturn\nm%d:\nerr\nok:\nint 1\nreturn", len(answers), len(answers)+1)
	return w.deploy(body, 0)
}

// A hand-written callee answers correctly, wrongly, too often or not at all.
func TestM1RemoteAnswers(t *testing.T) {
	remotes(t, func(w *world, c *compiled, _ basics.AppIndex, call func(string, uint64, ...[]byte) tx.Transaction) {
		answers := [][]string{ // logs by mode
			{ret(t, "uint64", uint64(7))}, {"\x15\x1f\x7c\x74" + string(word(7))}, {string(word(7))}, {}, {"\x15\x1f\x7c"}, {""},
			{"\x15\x1f\x7c\x75"}, {"\x15\x1f\x7c\x75" + string(word(7)[1:])}, {ret(t, "uint64", uint64(7)) + "\x00"},
			{"extra", ret(t, "uint64", uint64(8))}, {ret(t, "uint64", uint64(8)), "extra"},
			{ret(t, "string", "words")}, {"\x15\x1f\x7c\x75\x00\x06words"}, {"\x15\x1f\x7c\x75\x00\x04words"}, {"\x15\x1f\x7c\x75\x00"},
			{ret(t, "(uint64,bool)", []any{uint64(7), true})}, {ret(t, "(uint64,bool)", []any{uint64(7), false})}, {"\x15\x1f\x7c\x75" + string(word(7)) + "\x81"},
		}
		odd := w.answering(answers)
		used := map[string]int{}
		for _, m := range []struct {
			name, out string
			good      map[int]string
		}{
			{"number", "uint64", map[int]string{0: ret(t, "uint64", uint64(7)), 9: ret(t, "uint64", uint64(8))}},
			{"words", "string", map[int]string{11: ret(t, "string", "words")}},
			{"pair", "(uint64,bool)", map[int]string{8: ret(t, "(uint64,bool)", []any{uint64(7), false}), 15: ret(t, "(uint64,bool)", []any{uint64(7), true}), 16: ret(t, "(uint64,bool)", []any{uint64(7), false})}},
			{"none", "void", nil},
		} {
			for mode := range len(answers) + 2 {
				a := call(m.name+"(uint64,uint64)"+m.out, 2000, word(uint64(odd)), word(uint64(mode)))
				a.ForeignApps = []basics.AppIndex{odd}
				function := strings.ToUpper(m.name[:1]) + m.name[1:]
				source := "Odd{ApplicationID: id, Fee: 0}." + function + "(mode)"
				want, good := m.good[mode]
				switch {
				case mode >= len(answers): // the callee returns false or traps
					w.ends(c, "trap", source, a)
				case m.out == "void":
					sameLogs(t, w.ends(c, "approve", "", a))
				case good:
					sameLogs(t, w.ends(c, "approve", "", a), want)
				default:
					list := answers[mode]
					site := function // the encoding is wrong
					if len(list) == 0 || !strings.HasPrefix(list[len(list)-1], "\x15\x1f\x7c\x75") {
						site = m.name + " returned no result"
					} else if m.name == "pair" && (mode == 17 || len(list[0]) == 13) {
						site = "" // the shared check of records has the site of its first use
					}
					w.ends(c, "trap", site, a)
					used[site]++
				}
			}
		}
		if used["number returned no result"] != 6 || used["Words"] != 11 || used["Number"] == 0 {
			t.Fatal("sites", used)
		}
	})
}

func TestM1RemoteLife(t *testing.T) {
	remotes(t, func(w *world, c *compiled, _ basics.AppIndex, call func(string, uint64, ...[]byte) tx.Transaction) {
		program := func(b string) []byte { return encode(t, "string", string(teal(t, version, b))) }
		child := "txn OnCompletion\nbnz ok\nbyte 0x151f7c75\ntxna ApplicationArgs 1\nconcat\nlog\nok:\nint 1"
		r := w.ends(c, "approve", "", call("spawn(byte[],byte[],uint64)(uint64,uint64)", 2000, program(child), program("int 1"), word(5)))
		made := inners(t, r, 0, "appl 0 fee 0")[0]
		id := made.ApplicationID
		argued(t, made, "start(uint64)uint64", word(5))
		sameLogs(t, r, ret(t, "(uint64,uint64)", []any{uint64(id), uint64(5)}))
		p := w.account(w.id.Address()).AppParams[id]
		if !bytes.Equal(p.ApprovalProgram, teal(t, version, child)) || p.GlobalStateSchema.NumUint != 1 {
			t.Fatal("wrong child")
		}
		w.ends(c, "trap", "Child{ApprovalProgramPages: []bytes{Extract(approval, 0, 3), Extract(approval, 3, len(approval)-3)}, ClearStateProgram: exit, GlobalNumUint: 1, Fee: 0}.Start(n)",
			call("spawn(byte[],byte[],uint64)(uint64,uint64)", 2000, program("int 1\nerr"), program("int 1"), word(5)))
		on := func(sig string, args ...[]byte) tx.Transaction {
			a := call(sig, 2000, append([][]byte{word(uint64(id))}, args...)...)
			a.ForeignApps = []basics.AppIndex{id}
			return a
		}
		w.ends(c, "approve", "", on("change(uint64,uint64)void", word(1)))
		if _, in := w.account(w.id.Address()).AppLocalStates[id]; !in {
			t.Fatal("not opted in")
		}
		w.ends(c, "approve", "", on("update(uint64,byte[],byte[])void", program("int 1"), program("int 1")))
		if p := w.account(w.id.Address()).AppParams[id]; !bytes.Equal(p.ApprovalProgram, teal(t, version, "int 1")) {
			t.Fatal("not updated")
		}
		// The update made version one, which the source rejects.
		w.ends(c, "trap", "", on("update(uint64,byte[],byte[])void", program("int 1"), program("int 1")))
		w.ends(c, "approve", "", on("change(uint64,uint64)void", word(5)))
		if _, there := w.account(w.id.Address()).AppParams[id]; there {
			t.Fatal("not deleted")
		}
		w.ends(c, "trap", "ApplicationID: id", func() tx.Transaction {
			a := on("change(uint64,uint64)void", word(0))
			a.ApplicationArgs[1] = word(0)
			return a
		}())
	})
}

// Random signatures: the inner call must carry what the reference ABI package
// encodes, and the caller must accept exactly the canonical answers.
func TestM1RemoteSignatures(t *testing.T) {
	dirs, e := filepath.Glob(filepath.Join(os.Getenv("M1_BUILD"), "call[0-9]*"))
	check(t, e)
	if len(dirs) == 0 {
		t.Fatal("no generated signatures")
	}
	const shards = 8
	var calls, packed, members, refused atomic.Int64
	t.Run("shards", func(t *testing.T) {
		for i := range shards {
			t.Run(strconv.Itoa(i), func(t *testing.T) {
				t.Parallel()
				var w *world
				var coin basics.AssetIndex
				var echo basics.AppIndex
				for j := i; j < len(dirs); j += shards {
					name := filepath.Base(dirs[j])
					data, e := os.ReadFile(filepath.Join(dirs[j], "calls.json"))
					check(t, e)
					var plan struct {
						Args, Results []*wireNode
						Names         []string
					}
					check(t, json.Unmarshal(data, &plan))
					c := built(t, name)
					if w == nil {
						w = open(t, "TealGo", c.pair)
						defer w.l.Close()
						coin = w.must("mint", w.mint(0, "coin")).Txns[0].Txn.ApplyData.ConfigAsset
						echo = w.deploy("txn ApplicationID\nbz ready\ntxn Note\nlog", 0)
					}
					w.code, w.id = c.pair, 0
					create := w.create(0, 0, 0, 0, "")
					create.ExtraProgramPages = 3
					w.must(name, create)
					w.must("fund", w.pay(0, 1_000_000))
					rng, who := rand.New(rand.NewSource(int64(j))), w.addrs[7]
					tuple := func(list []*wireNode) (string, func() []any) {
						var parts []string
						for _, n := range list {
							parts = append(parts, n.Wire)
						}
						return "(" + strings.Join(parts, ",") + ")", func() (v []any) {
							for _, n := range list {
								v = append(v, n.sample(rng, 2))
							}
							return
						}
					}
					out, result := tuple(plan.Results)
					switch len(plan.Results) {
					case 0:
						out = "void"
					case 1:
						out = plan.Results[0].Wire
					}
					for range 6 {
						// What the caller passes on, and what the callee should get.
						own, ownTypes := [][]byte{}, []string{"uint64", "byte[]", "address", "uint64"}
						var inner [][]byte
						var kinds []string
						var values, ownValues []any
						before, accounts, assets, apps := []string{}, byte(0), byte(0), byte(0)
						for k, n := range plan.Args {
							switch kind := plan.Names[k]; {
							case n != nil:
								v := n.sample(rng, 2)
								ownTypes, ownValues = append(ownTypes, n.Wire), append(ownValues, v)
								kinds, values = append(kinds, n.Wire), append(values, v)
							case kind == "account":
								accounts++
								kinds, values = append(kinds, "uint8"), append(values, accounts)
							case kind == "asset":
								kinds, values = append(kinds, "uint8"), append(values, assets)
								assets++
							case kind == "application":
								apps++
								kinds, values = append(kinds, "uint8"), append(values, apps)
							default:
								before = append(before, map[string]string{"pay": "pay 7 fee 0", "txn": "pay 8 fee 0", "axfer": "axfer 0 fee 0"}[kind])
							}
						}
						if len(kinds) > 15 {
							packed.Add(1)
						}
						pack := func(kinds []string, values []any) (list [][]byte) {
							for k := range kinds {
								if k == 14 && len(kinds) > 15 {
									return append(list, encode(t, "("+strings.Join(kinds[14:], ",")+")", values[14:]))
								}
								list = append(list, encode(t, kinds[k], values[k]))
							}
							return
						}
						inner = pack(kinds, values)
						var answer []byte
						good := true
						if len(plan.Results) > 0 {
							var v any = result()
							if len(plan.Results) == 1 {
								v = v.([]any)[0]
							}
							raw := encode(t, out, v)
							if rng.Intn(3) == 0 && len(raw) > 0 {
								raw[rng.Intn(len(raw))] ^= 1 << rng.Intn(8)
							} else if rng.Intn(6) == 0 {
								raw = raw[:len(raw)-1]
							}
							kind, e := abi.TypeOf(out)
							check(t, e)
							good, answer = canonical(kind, raw), append([]byte("\x15\x1f\x7c\x75"), raw...)
						}
						own = pack(ownTypes, append([]any{uint64(echo), answer, who[:], uint64(coin)}, ownValues...))
						a := w.app(1, method("forward("+strings.Join(ownTypes, ",")+")"+out), own...)
						a.Fee.Raw = 20_000
						a.Accounts, a.ForeignApps, a.ForeignAssets = []basics.Address{who}, []basics.AppIndex{echo}, []basics.AssetIndex{coin}
						r := w.run(name, w.pooled(a, 14)...)
						if strings.Contains(r.FailureMessage, "cost budget") || strings.Contains(r.FailureMessage, "tx too big") {
							t.Fatal("test needs smaller values", name, r.FailureMessage)
						}
						if (r.FailureMessage == "") != good {
							t.Fatalf("%s: good %v: %s: %x", name, good, r.FailureMessage, answer)
						}
						list := r.Txns[0].Txn.EvalDelta.InnerTxns
						if !good {
							refused.Add(1)
						} else {
							inners(t, r, 0, append(before, fmt.Sprintf("appl %d fee 0", echo))...)
							if out != "void" {
								sameLogs(t, r, string(answer))
							}
						}
						got := list[len(list)-1]
						argued(t, got, "probe("+strings.Join(plan.Names, ",")+")"+out, inner...)
						if len(got.Txn.Accounts) != int(accounts) || len(got.Txn.ForeignAssets) != int(assets) || len(got.Txn.ForeignApps) != int(apps) {
							t.Fatal("wrong references", name)
						}
						calls.Add(1)
						members.Add(int64(len(before)))
					}
				}
			})
		}
	})
	t.Logf("%d programs, %d calls to random signatures, %d packed tails, %d transaction arguments, %d answers refused", len(dirs), calls.Load(), packed.Load(), members.Load(), refused.Load())
	if min(packed.Load(), members.Load(), refused.Load()) < 20 {
		t.Fatal("generator lost one kind")
	}
}

// eventLog encodes an event without compiler code.
func eventLog(t *testing.T, name, wire string, v ...any) string {
	return string(unhex(method(name+wire))) + string(encode(t, wire, v))
}

func TestM1Events(t *testing.T) {
	fixture(t, "events", func(w *world, c *compiled) {
		w.ends(c, "approve", "", w.create(0, 0, 0, 0, ""))
		swapped := func(a, b uint64) string { return eventLog(t, "Swapped", "(uint64,uint64)", a, b) }
		// The log that ARC-28 prints for Swapped(42,100).
		example := string(unhex("1ccbd925000000000000002a0000000000000064"))
		if swapped(42, 100) != example {
			t.Fatal("wrong model")
		}
		sameLogs(t, w.ends(c, "approve", "", w.app(1, method("swap(uint64,uint64)void"), word(42), word(100))), example)
		const moved = "(bool,bool,string,(uint16,uint16),(uint16,uint16)[],address,byte[])"
		who := w.addrs[3]
		for n := range 4 {
			var trail []any
			for i := range n {
				trail = append(trail, []any{uint16(i), uint16(1000 * i)})
			}
			v := []any{n%2 == 0, n > 1, strings.Repeat("é", n), []any{uint16(300 + n), uint16(2)}, trail, who[:], bytes.Repeat([]byte{byte(n)}, 40*n)}
			r := w.ends(c, "approve", "", w.app(1, method("move("+moved+")uint64"), encode(t, moved, v)), w.app(2, method("plain()void")))
			sameLogs(t, r, eventLog(t, "Moved", moved, v...), swapped(uint64(300+n), 7), ret(t, "uint64", uint64(n)))
			logged(t, r, 1, "no event")
		}
		// 1,024 bytes fit in the logs of one call: 53 of them are fixed here.
		fixed := len(eventLog(t, "Moved", moved, true, false, "", []any{uint16(1), uint16(2)}, []any{}, make([]byte, 32), []byte{}))
		r := w.ends(c, "approve", "", w.app(1, method("fill(uint64)void"), word(uint64(1024-fixed))))
		if len(logs(r)[0]) != 1024 {
			t.Fatal("not full")
		}
		w.ends(c, "trap", "", w.app(1, method("fill(uint64)void"), word(uint64(1025-fixed))))
		join := w.app(4, "")
		join.OnCompletion = tx.OptInOC
		w.ends(c, "approve", "", join)
		join.OnCompletion = tx.ClearStateOC
		left := w.addrs[4]
		sameLogs(t, w.ends(c, "approve", "", join), eventLog(t, "Left", "(address)", left[:]))
	})
}

type listedEvent struct {
	Name string
	Args []struct{ Name, Type string }
}

// The same contract built with PuyaPy must have the same effects: every inner
// transaction, log, fee and state entry.
func TestM1Puya(t *testing.T) {
	dir := os.Getenv("M1_PUYA")
	if dir == "" {
		t.Skip("m1/run.sh found no PuyaPy")
	}
	load := func(name string) []byte { b, e := os.ReadFile(filepath.Join(dir, name)); check(t, e); return b }
	original := pair{load("Caller.approval.bin"), load("Caller.clear.bin")}
	// Both list the same events, apart from their order and descriptions.
	var lists [2]struct {
		Events  []listedEvent
		Methods []struct {
			Name   string
			Events []listedEvent
		}
	}
	check(t, json.Unmarshal(load("Caller.arc56.json"), &lists[0]))
	check(t, json.Unmarshal(buildFile(t, "parity", "contract.arc56.json"), &lists[1]))
	for i := range lists {
		slices.SortFunc(lists[i].Events, func(a, b listedEvent) int { return strings.Compare(a.Name, b.Name) })
	}
	if len(lists[0].Events) != 2 || !reflect.DeepEqual(lists[0].Events, lists[1].Events) {
		t.Fatal("other events", lists)
	}
	for i, m := range lists[0].Methods {
		if n := lists[1].Methods[i]; m.Name != n.Name || fmt.Sprint(m.Events) != fmt.Sprint(n.Events) {
			t.Fatal("other events of", m.Name)
		}
	}
	number := func(n uint64) string { return ret(t, "uint64", n) }
	answers := [][]string{{number(7)}, {"extra", number(8)}, {number(8), "extra"}, {}, {"\x15\x1f\x7c"}, {"\x15\x1f\x7d\x75" + string(word(1))},
		{number(1) + "\x00"}, {number(1)[:11]}, {ret(t, "string", "words")}, {ret(t, "string", "")}, {ret(t, "string", "words") + "ss"}}
	runs := both(t, "puya", original, built(t, "parity"), func(w *world) {
		create := w.create(0, 0, 0, 0, "")
		create.ExtraProgramPages = 1
		w.must("create", create)
		w.must("fund", w.pay(0, 5_000_000))
		odd := w.answering(answers)
		coin := w.must("mint", w.mint(0, "coin")).Txns[0].Txn.ApplyData.ConfigAsset
		// The name of a step is the place where the TealGo form must fail.
		step := func(site, sig string, fee uint64, args ...[]byte) {
			t.Helper()
			a := w.app(1, method(sig), append([][]byte{word(uint64(odd))}, args...)...)
			a.Fee.Raw, a.ForeignApps, a.ForeignAssets = fee, []basics.AppIndex{odd}, []basics.AssetIndex{coin}
			a.Accounts = []basics.Address{w.addrs[7], w.addrs[8]}
			if r := w.run(site, a); (r.FailureMessage == "") != (site == "") {
				t.Fatalf("%s %s %q: %s", w.arm, sig, site, r.FailureMessage)
			}
		}
		const ask, call = "ask(uint64,uint64,uint64)uint64", "Callee{ApplicationID: id, Fee: fee}.Number(mode)"
		for mode, site := range []string{"", "", "number returned no result", "number returned no result", "number returned no result", "number returned no result",
			"Number", "Number", "Number", "Number", "Number", call, call} {
			step(site, ask, 2000, word(uint64(mode)), word(0))
		}
		for _, fees := range [][3]uint64{{1000, 1000, 1}, {1999, 1, 1}, {1999, 0, 0}, {1000, 999, 0}, {1000, 5000, 1}, {9000, 3, 1}} {
			step(map[uint64]string{0: call}[fees[2]], ask, fees[0], word(0), word(fees[1]))
		}
		for _, x := range []struct {
			mode uint64
			site string
		}{{8, ""}, {9, ""}, {10, "Words"}, {0, "Words"}, {3, "words returned no result"}} {
			step(x.site, "words(uint64,uint64)string", 2000, word(x.mode))
		}
		who, other := w.addrs[7], w.addrs[8]
		for _, s := range []string{"", "text", strings.Repeat("long", 100)} {
			step("", "tell(uint64,string)void", 2000, encode(t, "string", s))
			for _, n := range []uint64{5, 6} {
				step("", "many(uint64,uint64,string)void", 2000, word(n), encode(t, "string", s))
			}
		}
		const paid = "Callee{ApplicationID: id, Fee: 0}.Deposit(0, itxn.Payment{Receiver: who, Amount: amount, Fee: 0})"
		step("", "pay(uint64,address,uint64)uint64", 3000, who[:], word(1234))
		step(paid, "pay(uint64,address,uint64)uint64", 2999, who[:], word(1234))
		step(paid, "pay(uint64,address,uint64)uint64", 3000, who[:], word(5_000_000))
		step("", "refer(uint64,address,address,uint64)void", 2000, who[:], other[:], word(uint64(coin)))
		step("", "refer(uint64,address,address,uint64)void", 2000, who[:], who[:], word(uint64(coin)))
		for _, args := range [][][]byte{{word(42), word(100)}, {word(top), word(0)}} {
			r := w.must("swap", w.app(1, method("swap(uint64,uint64)void"), args...))
			sameLogs(t, r, string(unhex("1ccbd925"))+string(args[0])+string(args[1]))
		}
		for on := range 2 {
			for _, s := range []string{"", "text", "zażółć"} {
				w.must("mix", w.app(1, method("mix(bool,string,address)uint64"), encode(t, "bool", on == 1), encode(t, "string", s), who[:]))
			}
		}
		// Both top up equally often. The raw budgets differ, so only the
		// promise is logged. The amounts keep clear of the exact switch.
		for calls, n := range []uint64{0, 700, 1400, 2100, 2800} {
			for _, sig := range []string{"credit(uint64)bool", "own(uint64)bool"} {
				a := w.app(1, method(sig), word(n))
				if sig[0] == 'c' {
					a.Fee.Raw += 1000 * uint64(calls)
				}
				r := w.must(sig, a)
				if sameLogs(t, r, ret(t, "bool", true)); len(r.Txns[0].Txn.EvalDelta.InnerTxns) != calls {
					t.Fatal("wrong number of calls", n, len(r.Txns[0].Txn.EvalDelta.InnerTxns))
				}
			}
		}
		short := w.app(1, method("credit(uint64)bool"), word(2100))
		short.Fee.Raw = 3999
		if r := w.run("EnsureBudget(n, GroupCredit)", short); r.FailureMessage == "" {
			t.Fatal("not paid")
		}
	}, func(a record) string { return a.Name })
	peak := [2]int{}
	for i := range runs {
		for _, step := range runs[i].Steps {
			peak[i] = max(peak[i], step.Cost)
		}
	}
	t.Logf("puya: %d groups, bytes %v vs %v, peak cost %v", len(runs[0].Steps), runs[0].Sizes, runs[1].Sizes, peak)
	save(t, "M1-puya", runs)
}
