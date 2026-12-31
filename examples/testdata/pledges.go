// Package pledges holds Algos for a term and shares rewards among those who
// stay. A longer term has more weight. The sums of rewards for each unit of
// weight only rise, so a payout needs one subtraction for each pledge.
//
//tealgo:app global=6,2 local=1,0 extra=1
package pledges

import "tealgo/send"

type Status uint64

const (
	Closed Status = iota
	Open
	Ending
)

// Allows tells whether new pledges are welcome.
func (s Status) Allows() bool { return s == Open }

const (
	scale     uint64 = 1_000_000_000_000
	perMember uint64 = 100_000 // of the balance that a member record needs
)

// Pledge is one amount with its term. An empty slot has the amount zero.
type Pledge struct {
	Amount uint64
	Weight uint64
	Until  uint64
	Seen   uint128
}

type Member struct {
	Pledges [4]Pledge
	Earned  uint64
	Marks   [4]bool
}

func (p Pledge) Due(sum uint128) uint64 {
	return Narrow[uint64]((Big(sum) - Big(p.Seen)) * Big(p.Weight) / Big(scale))
}

// Settle moves what the pledges have earned to the member.
func (m *Member) Settle(sum uint128) {
	for i, p := range m.Pledges {
		if p.Amount == 0 {
			continue
		}
		m.Earned += p.Due(sum)
		m.Pledges[i].Seen = sum
	}
}

// Free is the first empty slot.
func (m *Member) Free() uint64 {
	for i, p := range m.Pledges {
		if p.Amount == 0 {
			return i
		}
	}
	panic("no free slot")
}

// Idle tells that no slot is in use.
func (m Member) Idle() bool { return m.Marks == [4]bool{} }

type Term struct {
	Seconds uint64
	Factor  uint64
}

// Rewarded tells how much came in and what each unit of weight got.
type Rewarded struct {
	Amount uint64
	Sum    uint128
}

var ErrStatus = errors.New("not in this state")

var owner = Global[address]("owner")
var sums = Global[bytes]("sum") // a uint128
var status = Global[Status]("status")
var weight = Global[uint64]("weight")
var pledged = Global[uint64]("pledged")
var members = Global[uint64]("members")
var visits = Local[uint64]("visits")
var records = BoxMap[address, Member]("m")
var terms = Box[[]Term]("terms")

func shared() uint128 { return Decode[uint128](sums) }

func onlyOwner() { Assert(txn.Sender == owner, "only the owner") }

//tealgo:create
func Create() {
	owner = txn.Sender
	status = Closed
	weight, pledged, members = 0, 0, 0
	sums = ZeroBytes(16)
}

// Offer adds a term. The terms cannot change while pledges are open.
//
//tealgo:method
func Offer(seconds, factor uint64) uint64 {
	onlyOwner()
	Assert(status == Closed, ErrStatus)
	Assert(factor > 0 && factor <= 100, "factor")
	list, _ := terms.Get() // none before the first call
	Assert(len(list) < 8, "too many terms")
	for _, t := range list {
		Assert(t.Seconds != seconds, "term exists")
	}
	list = append(list, Term{Seconds: seconds, Factor: factor})
	terms = list
	return len(list)
}

//tealgo:method
func Move(next Status) {
	onlyOwner()
	switch next {
	case Open:
		Assert(status == Closed && terms.Exists(), ErrStatus)
	case Ending:
		Assert(status == Open, ErrStatus)
	default:
		Assert(status == Ending && pledged == 0, ErrStatus)
	}
	status = next
}

// DoPledge needs a payment with the amount, and for a new member also with the
// balance that the record needs.
//
//tealgo:method call NoOp name=pledge
func DoPledge(deposit pay, amount, term uint64) (slot uint64) {
	Assert(status.Allows(), ErrStatus)
	Assert(deposit.Receiver == app.Address, "deposit goes elsewhere")
	who := deposit.Sender
	m, known := records[who]
	want := amount
	if !known {
		want += perMember
		members++
	}
	Assert(amount > 0 && deposit.Amount == want, "amount of the deposit")
	kind := terms[term]
	m.Settle(shared())
	slot = m.Free()
	heavy := amount * kind.Factor
	m.Pledges[slot] = Pledge{Amount: amount, Weight: heavy, Until: global.LatestTimestamp + kind.Seconds, Seen: shared()}
	m.Marks[slot] = true
	records[who] = m
	weight += heavy
	pledged += amount
	return
}

// Reward shares a payment among all pledges by their weight.
//
//tealgo:method
func Reward(deposit pay) {
	Assert(deposit.Receiver == app.Address, "deposit goes elsewhere")
	Assert(weight > 0, "nobody to share with")
	next := Narrow[uint128](Big(shared()) + Big(deposit.Amount)*Big(scale)/Big(weight))
	sums = Encode(next)
	Emit(Rewarded{Amount: deposit.Amount, Sum: next})
}

// Take pays one pledge back after its term, or at any time once all end.
//
//tealgo:method
func Take(slot uint64) uint64 {
	who := txn.Sender
	m := records[who]
	m.Settle(shared())
	p := m.Pledges[slot]
	Assert(p.Amount > 0, "slot is empty")
	Assert(global.LatestTimestamp >= p.Until || status == Ending, "too early")
	m.Pledges[slot] = Pledge{}
	m.Marks[slot] = false
	weight -= p.Weight
	pledged -= p.Amount
	records[who] = m
	send.Payment(who, p.Amount, 0)
	return p.Amount
}

//tealgo:method
func Collect() (paid uint64) {
	who := txn.Sender
	m := records[who]
	m.Settle(shared())
	paid = m.Earned
	m.Earned = 0
	if m.Idle() {
		delete(records, who)
		members--
		send.Payment(who, paid+perMember, 0)
		return
	}
	records[who] = m
	if paid > 0 {
		send.Payment(who, paid, 0)
	}
	return
}

// Sweep settles several members in one call, so that they can see their
// earnings without a call of their own.
//
//tealgo:method
func Sweep(who []address) uint64 {
	Assert(len(who) <= 8, "too many members")
	EnsureBudget(700*(1+len(who)), GroupCredit)
	done := 0
	for _, member := range who {
		m, ok := records[member]
		if !ok {
			continue
		}
		m.Settle(shared())
		records[member] = m
		done++
	}
	return done
}

//tealgo:readonly
func Earned(who address) (total uint64, open [4]bool) {
	m := records[who]
	m.Settle(shared())
	return m.Earned, m.Marks
}

//tealgo:readonly
func State() (Status, uint64, uint64, uint64) {
	return status, weight, pledged, members
}

//tealgo:bare call OptIn
func Join() { visits = 0 }

//tealgo:method call NoOp,CloseOut
func Visit(note string) uint64 {
	Assert(len(note) <= 64, "note is too long")
	Assert(ValidUTF8(bytes(note)), "note is no text")
	visits++
	Log("visit:" + bytes(note))
	return visits
}

//tealgo:bare call DeleteApplication
func Destroy() {
	onlyOwner()
	Assert(members == 0 && status != Open, "still in use")
	_ = terms.Delete()
	itxn.Submit(itxn.Payment{Receiver: owner, Amount: 0, CloseRemainderTo: owner, Fee: 0})
}

//tealgo:clear
func Clear() bool { return visits.GetOr(txn.Sender, 0) < 1_000 }
