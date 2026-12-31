//go:build goavm_m0

package logic

import (
	"bytes"
	"math/big"
	"math/rand"
	"testing"

	"github.com/algorand/go-algorand/data/basics"
	tx "github.com/algorand/go-algorand/data/transactions"
)

// The contracts of examples/testdata against models in Go, with calls from a
// fixed seed. m1/ledger.sh runs these tests, m1/run.sh does not.

// player makes random calls and has the state that the model expects.
type player struct {
	*world
	c     *compiled
	rng   *rand.Rand
	lends basics.AppIndex // its calls lend budget
	extra []tx.BoxRef
	coins []basics.AssetIndex
}

// play creates an example and funds it.
func play(t *testing.T, name string, schema [4]uint64, sel string, use func(p *player), args ...[]byte) {
	fixture(t, name, func(w *world, c *compiled) {
		p := &player{world: w, c: c, rng: rand.New(rand.NewSource(63))}
		p.lends = w.deploy("", 0)
		w.id = 0
		create := w.create(schema[0], schema[1], schema[2], schema[3], sel, args...)
		create.ExtraProgramPages = 1
		w.ends(c, "approve", "", create)
		w.must("fund", w.pay(0, 10_000_000))
		use(p)
	})
}

// call sends the deposits and one call. A site says where it has to fail, with
// "?" for an operation without a message. Without a site the call has to log
// want last, or nothing if want is empty.
func (p *player) call(who int, site, want, sig string, deposits []tx.Transaction, args ...[]byte) {
	p.t.Helper()
	a := p.app(who, method(sig), args...)
	a.Fee.Raw, a.Boxes, a.ForeignAssets = 6000, p.extra, p.coins
	group := append(deposits[:len(deposits):len(deposits)], a)
	for i := range 4 {
		lend := p.app(who, "")
		lend.ApplicationID = p.lends
		lend.Note = word(uint64(i))
		group = append(group, lend)
	}
	if site == "?" {
		p.ends(p.c, "trap", "", group...)
		return
	} else if site != "" {
		p.ends(p.c, "trap", site, group...)
		return
	}
	r := p.ends(p.c, "approve", "", group...)
	got := r.Txns[len(deposits)].Txn.EvalDelta.Logs
	if want == "" && len(got) == 0 {
		return
	}
	if len(got) == 0 || got[len(got)-1] != want {
		p.t.Fatalf("%s: logs %x, want %x", sig, got, want)
	}
}

// first returns the message of the first condition that does not hold.
func first(checks ...any) string {
	for i := 0; i < len(checks); i += 2 {
		if !checks[i].(bool) {
			return checks[i+1].(string)
		}
	}
	return ""
}

func (p *player) one(n uint64) string { return ret(p.t, "uint64", n) }

func (p *player) name(prefix string, who int) string { return prefix + string(p.addrs[who][:]) }

func muldiv(a, b, c uint64) uint64 {
	n := new(big.Int).Mul(new(big.Int).SetUint64(a), new(big.Int).SetUint64(b))
	return n.Div(n, new(big.Int).SetUint64(c)).Uint64()
}

func TestExamplesStations(t *testing.T) {
	play(t, "stations", [4]uint64{40, 24}, method("open(uint64)void"), func(p *player) {
		type post struct {
			who               int
			known, on, silent bool
			value, time       uint64
		}
		posts, keeper, nominee, limit, count := map[uint64]*post{}, 0, -1, uint64(20), uint64(0)
		at := func(id uint64) *post {
			if posts[id] == nil {
				posts[id] = &post{}
			}
			return posts[id]
		}
		add := func(who int, id uint64, reporter int) {
			s := at(id)
			site := first(who == keeper, "only the keeper", id != 0, "station zero", !s.known, "station exists", count < 16, "too many stations")
			p.call(who, site, "", "add_station(uint64,address)void", nil, word(id), p.addrs[reporter][:])
			if site == "" {
				s.known, s.who, count = true, reporter, count+1
			}
		}
		for range 400 {
			who, other, id := p.rng.Intn(3), p.rng.Intn(3), uint64(p.rng.Intn(7))
			if p.rng.Intn(3) > 0 {
				who = keeper
			}
			s := at(id)
			switch op := p.rng.Intn(16); op {
			case 0:
				site := first(who == keeper, "only the keeper", other != who, "nominee is the keeper")
				p.call(who, site, "", "nominate(address)void", nil, p.addrs[other][:])
				if site == "" {
					nominee = other
				}
			case 1:
				site := first(nominee >= 0, "nobody is nominated", who == nominee, "only the nominee")
				p.call(who, site, "", "accept()void", nil)
				if site == "" {
					keeper, nominee = who, -1
				}
			case 2:
				next := uint64(p.rng.Intn(104))
				site := first(who == keeper, "only the keeper", next > 0 && next <= 100, "limit is a percentage")
				p.call(who, site, "", "set_limit(uint64)void", nil, word(next))
				if site == "" {
					limit = next
				}
			case 3, 4:
				add(who, id, other)
			case 5:
				site := first(who == keeper, "only the keeper", s.known, "replace: no such station")
				p.call(who, site, "", "replace_reporter(uint64,address)void", nil, word(id), p.addrs[other][:])
				if site == "" {
					s.who = other
				}
			case 6:
				on := p.rng.Intn(3) == 0
				site := first(who == keeper, "only the keeper", s.known, "silence: no such station")
				p.call(who, site, "", "silence(uint64,bool)void", nil, word(id), encode(t, "bool", on))
				if site == "" {
					s.silent = on
				}
			case 7:
				if p.rng.Intn(3) > 0 {
					continue
				}
				site := first(who == keeper, "only the keeper", s.known, "drop: no such station")
				p.call(who, site, "", "drop_station(uint64)void", nil, word(id))
				if site == "" {
					*s, count = post{}, count-1
				}
			case 8:
				site := first(s.on, "no reading yet")
				p.call(who, site, ret(t, "(uint64,uint64)", []any{s.value, s.time}), "latest(uint64)(uint64,uint64)", nil, word(id))
			case 9:
				if !s.known {
					p.call(who, "?", "", "reporter(uint64)address", nil, word(id))
					continue
				}
				p.call(who, "", ret(t, "address", p.addrs[s.who][:]), "reporter(uint64)address", nil, word(id))
			case 10:
				p.call(who, "", p.one(count), "stations()uint64", nil)
			case 11:
				p.call(who, first(who == keeper, "only the keeper", false, "no such method"), "", "close()void", nil)
			case 12:
				p.call(who, "argument has a wrong length", "", "report(uint64,uint64)void", nil, word(id)[1:], word(1))
			default:
				if p.rng.Intn(8) > 0 {
					who = s.who
				}
				value := s.value + uint64(p.rng.Intn(600))
				value -= min(value, uint64(p.rng.Intn(600)))
				step := s.value * limit / 100
				site := first(s.known, "report: no such station", who == s.who, "only the reporter of the station", !s.silent, "station is silent", value > 0, "reading is zero",
					!s.on || value <= s.value+step, "reading is too high", !s.on || value+step >= s.value, "reading is too low")
				now := p.now()
				p.call(who, site, "", "report(uint64,uint64)void", nil, word(id), word(value))
				if site == "" {
					s.value, s.time, s.on = value, now, true
				}
			}
		}
		for id := range uint64(20) {
			add(keeper, id, 1)
		}
	}, word(20))
}

func TestExamplesLabels(t *testing.T) {
	play(t, "labels", [4]uint64{2, 8}, method("create(uint64)void"), func(p *player) {
		labels := map[uint64]string{}
		for range 150 {
			who, n := p.rng.Intn(2), uint64(p.rng.Intn(7))
			switch p.rng.Intn(6) {
			case 0, 1, 2:
				code := bytes.TrimLeft(word(n), "\x00")
				if p.rng.Intn(4) == 0 {
					code = make([]byte, p.rng.Intn(6)) // zeros in front do not count
					n = 0
				}
				text := make([]byte, p.rng.Intn(90))
				site := first(who == 0, `Assert(txn.Sender == GMust[address]("owner"))`, len(code) <= 4, "code is too long", n < 5, "no such label")
				if site == "" {
					labels[n] = string(text)
				}
				p.call(who, site, p.one(uint64(len(labels))), "put(byte[],byte[])uint64", nil, encode(t, "string", string(code)), encode(t, "string", string(text)))
			case 3, 4:
				text, known := labels[n]
				p.call(who, "", ret(t, "(string,bool)", []any{text, known}), "get(uint64)(byte[],bool)", nil, word(n))
			default:
				if p.rng.Intn(3) > 0 {
					p.call(who, "", ret(t, "string", string(p.addrs[0][:])), "owner()byte[]", nil)
					continue
				}
				p.call(who, first(who == 0, `Assert(txn.Sender == GMust[address]("owner"))`), p.one(uint64(len(labels))), "reset()uint64", nil)
				if who == 0 {
					clear(labels)
				}
			}
		}
	}, word(5))
}

func TestExamplesExchange(t *testing.T) {
	play(t, "exchange", [4]uint64{6, 1}, method("create(uint64)void"), func(p *player) {
		for range 2 {
			mint := p.mint(0, "coin")
			mint.AssetParams = basics.AssetParams{Total: 1 << 50}
			p.coins = append(p.coins, p.must("mint", mint).Txns[0].Txn.ApplyData.ConfigAsset)
		}
		for who := range 3 {
			p.extra = append(p.extra, tx.BoxRef{Name: []byte(p.name("s", who))})
			if who > 0 {
				for _, coin := range p.coins {
					p.must("join", p.move(who, who, coin, 0), p.move(0, who, coin, 1<<40))
				}
			}
		}
		give := func(who, coin int, amount uint64) tx.Transaction {
			a := p.move(who, who, p.coins[coin], amount)
			a.AssetReceiver = p.id.Address()
			return a
		}
		pair := func(a, b uint64) []byte { return append(word(a), word(b)...) }
		a, b := word(uint64(p.coins[0])), word(uint64(p.coins[1]))
		p.call(1, "only the creator", "", "open(uint64,uint64)void", nil, a, b)
		p.call(0, "order of the assets", "", "open(uint64,uint64)void", nil, b, a)
		p.call(0, "", "", "open(uint64,uint64)void", nil, a, b)
		p.call(0, "market is open", "", "open(uint64,uint64)void", nil, a, b)
		p.call(1, "market has no reserves", "", "swap(axfer,uint64)uint64", []tx.Transaction{give(1, 0, 5)}, word(0))
		p.call(1, "first deposit is too small", "", "join(axfer,axfer,uint64)uint64", []tx.Transaction{give(1, 0, 1000), give(1, 1, 1000)}, word(0))
		p.call(1, "", p.one(6_000_000-1000), "join(axfer,axfer,uint64)uint64", []tx.Transaction{give(1, 0, 4_000_000), give(1, 1, 9_000_000)}, word(1))
		held, all := [2]uint64{4_000_000, 9_000_000}, uint64(6_000_000)
		shares := map[int]uint64{1: all - 1000}
		answer := func(in uint64, coin int) uint64 {
			net := in - (in*30+9_999)/10_000
			return muldiv(net, held[1-coin], held[coin]+net)
		}
		const least = "less than the caller accepts"
		for range 300 {
			who, coin, in := p.rng.Intn(3), p.rng.Intn(2), uint64(p.rng.Intn(1<<uint(1+p.rng.Intn(21))))
			wants := uint64(p.rng.Intn(3) / 2) // now and then one too many
			switch p.rng.Intn(7) {
			case 0:
				p.call(who, "", p.one(answer(in, coin)), "quote(uint64,uint64)uint64", nil, word(uint64(p.coins[coin])), word(in))
			case 1, 2:
				out := answer(in, coin)
				site := first(in > 0, "deposit is empty", wants == 0 && out > 0, least)
				p.call(who, site, p.one(out), "swap(axfer,uint64)uint64", []tx.Transaction{give(who, coin, in)}, word(out+wants))
				if site == "" {
					held[coin], held[1-coin] = held[coin]+in, held[1-coin]-out
				}
			case 3:
				other := uint64(p.rng.Intn(1 << 20))
				made := min(muldiv(in, all, held[0]), muldiv(other, all, held[1]))
				site := first(in > 0 && other > 0, "deposit is empty", wants == 0 && made > 0, least)
				p.call(who, site, p.one(made), "join(axfer,axfer,uint64)uint64", []tx.Transaction{give(who, 0, in), give(who, 1, other)}, word(made+wants))
				if site == "" {
					held[0], held[1], all, shares[who] = held[0]+in, held[1]+other, all+made, shares[who]+made
				}
			case 4:
				have, known := shares[who]
				amount := min(in, have+wants)
				x, y := muldiv(held[0], amount, all), muldiv(held[1], amount, all)
				site := first(amount > 0, "no shares", known, "?", have >= amount, "not enough shares", wants == 0, least)
				p.call(who, site, ret(t, "(uint64,uint64)", []any{x, y}), "leave(uint64,(uint64,uint64))(uint64,uint64)", nil, word(amount), pair(x, y+wants))
				if site == "" {
					held[0], held[1], all, shares[who] = held[0]-x, held[1]-y, all-amount, have-amount
					if have == amount {
						delete(shares, who)
					}
				}
			case 5:
				to := p.rng.Intn(3)
				have, known := shares[who]
				amount := min(in, have)
				p.call(who, first(to != who, "receiver", known, "?"), "", "give(address,uint64)void", nil, p.addrs[to][:], word(amount))
				if to != who && known {
					shares[who], shares[to] = have-amount, shares[to]+amount
					if have == amount {
						delete(shares, who)
					}
				}
			default:
				p.call(who, "", ret(t, "((uint64,uint64),uint64)", []any{[]any{held[0], held[1]}, all}), "reserves()((uint64,uint64),uint64)", nil)
				p.call(who, "", p.one(shares[coin]), "of(address)uint64", nil, p.addrs[coin][:])
			}
		}
	}, word(30))
}

func TestExamplesPledges(t *testing.T) {
	play(t, "pledges", [4]uint64{6, 2, 1}, method("create()void"), func(p *player) {
		type slot struct {
			amount, weight, until uint64
			seen                  *big.Int
		}
		type member struct {
			slots  [4]slot
			earned uint64
		}
		p.extra = []tx.BoxRef{{Name: []byte("terms")}}
		for who := range 4 {
			p.extra = append(p.extra, tx.BoxRef{Name: []byte(p.name("m", who))})
		}
		scale, sum := big.NewInt(1_000_000_000_000), new(big.Int)
		status, weight, pledged, records := uint64(0), uint64(0), uint64(0), map[int]*member{}
		terms := [][2]uint64{{100, 1}, {1000, 3}, {0, 2}}
		deposit := func(who int, amount uint64) []tx.Transaction { return []tx.Transaction{p.pay(who, amount)} }
		settled := func(m *member) uint64 {
			total := m.earned
			for _, s := range m.slots {
				if s.amount > 0 {
					due := new(big.Int).Sub(sum, s.seen)
					due.Mul(due, new(big.Int).SetUint64(s.weight))
					total += due.Div(due, scale).Uint64()
				}
			}
			return total
		}
		settle := func(m *member) {
			m.earned = settled(m)
			for i := range m.slots {
				m.slots[i].seen = new(big.Int).Set(sum)
			}
		}
		move := func(who int, next uint64) {
			ok := next == 1 && status == 0 || next == 2 && status == 1 || next == 0 && status == 2 && pledged == 0
			site := first(who == 0, "only the owner", ok, "not in this state")
			p.call(who, site, "", "move(uint64)void", nil, word(next))
			if site == "" {
				status = next
			}
		}
		for i, term := range terms {
			p.call(0, "", p.one(uint64(i+1)), "offer(uint64,uint64)uint64", nil, word(term[0]), word(term[1]))
		}
		p.call(0, "term exists", "", "offer(uint64,uint64)uint64", nil, word(100), word(5))
		p.call(0, "factor", "", "offer(uint64,uint64)uint64", nil, word(5), word(101))
		p.call(1, "not in this state", "", "pledge(pay,uint64,uint64)uint64", deposit(1, 5), word(5), word(0))
		p.call(1, "nobody to share with", "", "reward(pay)void", deposit(1, 5))
		move(0, 1)
		for i := range 400 {
			who := 1 + p.rng.Intn(3)
			m := records[who]
			switch op := p.rng.Intn(12); {
			case i%80 == 79: // the end of a term for all, then a new start
				move(1, 2)
				move(0, 2)
				move(0, 0)
				p.call(who, "not in this state", "", "pledge(pay,uint64,uint64)uint64", deposit(who, 5), word(5), word(0))
				for who := 1; who < 4; who++ {
					for at := range uint64(4) {
						if m := records[who]; m != nil && m.slots[at].amount > 0 {
							settle(m)
							s := m.slots[at]
							p.call(who, "", p.one(s.amount), "take(uint64)uint64", nil, word(at))
							weight, pledged, m.slots[at] = weight-s.weight, pledged-s.amount, slot{}
						}
					}
				}
				move(0, 0)
				move(0, 1)
			case op < 4:
				amount, term := uint64(1+p.rng.Intn(2_000_000)), uint64(p.rng.Intn(3))
				paid := amount
				if m == nil {
					paid += 100_000
				}
				if p.rng.Intn(9) == 0 {
					p.call(who, "amount of the deposit", "", "pledge(pay,uint64,uint64)uint64", deposit(who, paid+1), word(amount), word(term))
					continue
				}
				free := 0
				for m != nil && free < 4 && m.slots[free].amount > 0 {
					free++
				}
				until := p.now() + terms[term][0]
				p.call(who, first(free < 4, "no free slot"), p.one(uint64(free)), "pledge(pay,uint64,uint64)uint64", deposit(who, paid), word(amount), word(term))
				if free == 4 {
					continue
				}
				if m == nil {
					m = &member{}
					records[who] = m
				}
				settle(m)
				heavy := amount * terms[term][1]
				m.slots[free] = slot{amount, heavy, until, new(big.Int).Set(sum)}
				weight, pledged = weight+heavy, pledged+amount
			case op < 6:
				amount := uint64(p.rng.Intn(500_000))
				if weight == 0 {
					p.call(who, "nobody to share with", "", "reward(pay)void", deposit(who, amount))
					continue
				}
				up := new(big.Int).Mul(new(big.Int).SetUint64(amount), scale)
				sum.Add(sum, up.Div(up, new(big.Int).SetUint64(weight)))
				p.call(who, "", eventLog(t, "Rewarded", "(uint64,uint128)", amount, sum), "reward(pay)void", deposit(who, amount))
			case op < 8:
				at := uint64(p.rng.Intn(4))
				if m == nil {
					p.call(who, "?", "", "take(uint64)uint64", nil, word(at))
					continue
				}
				s := m.slots[at]
				site := first(s.amount > 0, "slot is empty", p.now() >= s.until, "too early")
				p.call(who, site, p.one(s.amount), "take(uint64)uint64", nil, word(at))
				if site == "" {
					settle(m)
					weight, pledged, m.slots[at] = weight-s.weight, pledged-s.amount, slot{}
				}
			case op == 8:
				if m == nil {
					p.call(who, "?", "", "collect()uint64", nil)
					continue
				}
				settle(m)
				p.call(who, "", p.one(m.earned), "collect()uint64", nil)
				if m.earned = 0; m.slots[0].amount+m.slots[1].amount+m.slots[2].amount+m.slots[3].amount == 0 {
					delete(records, who)
				}
			case op == 9:
				known := uint64(0)
				list := []any{}
				for who := range 3 {
					list = append(list, p.addrs[who][:])
					if m := records[who]; m != nil {
						settle(m)
						known++
					}
				}
				p.call(0, "", p.one(known), "sweep(address[])uint64", nil, encode(t, "address[]", list))
			case op == 10:
				if m == nil {
					p.call(0, "?", "", "earned(address)(uint64,bool[4])", nil, p.addrs[who][:])
					continue
				}
				open := []any{}
				for _, s := range m.slots {
					open = append(open, s.amount > 0)
				}
				p.call(0, "", ret(t, "(uint64,bool[4])", []any{settled(m), open}), "earned(address)(uint64,bool[4])", nil, p.addrs[who][:])
			default:
				p.call(who, "", ret(t, "(uint64,uint64,uint64,uint64)", []any{status, weight, pledged, uint64(len(records))}), "state()(uint64,uint64,uint64,uint64)", nil)
			}
		}
	})
}
