// Package stations publishes the readings of measuring stations. Each station
// has one account that may report, and a report may move only so far from the
// one before. The contract routes its calls itself, so it decides the order of
// every check.
//
//tealgo:app global=40,24
package stations

import "tealgo/tx"

const (
	percent = 100
	most    = 16 // stations at a time
)

var (
	ErrAction  = errors.New("only plain calls")
	ErrWidth   = errors.New("argument has a wrong length")
	ErrKeeper  = errors.New("only the keeper")
	ErrNominee = errors.New("only the nominee")
)

var keeper = Global[address]("keeper")
var nominee = Global[address]("nominee")
var limit = Global[uint64]("limit")
var count = Global[uint64]("count")
var reporters = GlobalMap[uint64, address]("r")
var values = GlobalMap[uint64, uint64]("v")
var times = GlobalMap[uint64, uint64]("t")
var silent = GlobalMap[uint64, uint64]("s")

//tealgo:router
//tealgo:wire create NoOp open(uint64)void
//tealgo:wire call NoOp nominate(address)void
//tealgo:wire call NoOp accept()void
//tealgo:wire call NoOp set_limit(uint64)void
//tealgo:wire call NoOp add_station(uint64,address)void
//tealgo:wire call NoOp replace_reporter(uint64,address)void
//tealgo:wire call NoOp silence(uint64,bool)void
//tealgo:wire call NoOp drop_station(uint64)void
//tealgo:wire call NoOp report(uint64,uint64)void
//tealgo:wire call NoOp latest(uint64)(uint64,uint64)
//tealgo:wire call NoOp reporter(uint64)address
//tealgo:wire call NoOp stations()uint64
func Approve() bool {
	Assert(txn.OnCompletion == tx.ActionNoOp, ErrAction)
	if txn.ApplicationID == 0 {
		Assert(txn.ApplicationArgs[0] == Selector("open(uint64)void"), "create with open")
		open()
		return true
	}
	switch txn.ApplicationArgs[0] {
	case Selector("report(uint64,uint64)void"):
		report()
	case Selector("latest(uint64)(uint64,uint64)"):
		latest()
	case Selector("reporter(uint64)address"):
		reply(AddressBytes(reporters[station()]))
	case Selector("stations()uint64"):
		reply(Itob(count))
	case Selector("accept()void"):
		accept()
	default:
		keep()
	}
	return true
}

// keep has the calls that only the keeper may make.
func keep() {
	Assert(txn.Sender == keeper, ErrKeeper)
	switch txn.ApplicationArgs[0] {
	case Selector("nominate(address)void"):
		next := addressAt(1)
		Assert(next != txn.Sender, "nominee is the keeper")
		nominee = next
	case Selector("set_limit(uint64)void"):
		setLimit(number(1))
	case Selector("add_station(uint64,address)void"):
		addStation()
	case Selector("replace_reporter(uint64,address)void"):
		id := station()
		Assert(reporters.Exists(id), "replace: no such station")
		reporters[id] = addressAt(2)
	case Selector("silence(uint64,bool)void"):
		silence()
	case Selector("drop_station(uint64)void"):
		dropStation()
	default:
		panic("no such method")
	}
}

func number(i uint64) uint64 {
	raw := txn.ApplicationArgs[i]
	Assert(len(raw) == 8, ErrWidth)
	return Btoi(raw)
}

func addressAt(i uint64) address {
	raw := txn.ApplicationArgs[i]
	Assert(len(raw) == 32, ErrWidth)
	who := AsAddress(raw)
	Assert(who != Zero(), "zero address")
	return who
}

func station() uint64 { return number(1) }

func reply(result bytes) { Log("\x15\x1f\x7c\x75" + result) }

func open() {
	keeper = txn.Sender
	count = 0
	setLimit(number(1))
}

func setLimit(next uint64) {
	Assert(next > 0 && next <= percent, "limit is a percentage")
	limit = next
}

func accept() {
	next, ok := nominee.Get()
	Assert(ok, "nobody is nominated")
	Assert(txn.Sender == next, ErrNominee)
	keeper = next
	nominee.Delete()
}

func addStation() {
	id := station()
	who := addressAt(2)
	Assert(id != 0, "station zero")
	Assert(!reporters.Exists(id), "station exists")
	Assert(count < most, "too many stations")
	reporters[id] = who
	count++
}

func silence() {
	id := station()
	raw := txn.ApplicationArgs[2]
	Assert(len(raw) == 1, ErrWidth)
	Assert(reporters.Exists(id), "silence: no such station")
	if Decode[bool](raw) {
		silent[id] = 1
	} else {
		delete(silent, id)
	}
}

func dropStation() {
	id := station()
	Assert(reporters.Exists(id), "drop: no such station")
	delete(reporters, id)
	delete(values, id)
	delete(times, id)
	delete(silent, id)
	count--
}

// report takes any first value. Each later one stays within the limit.
func report() {
	id := station()
	value := number(2)
	who, known := reporters[id]
	Assert(known, "report: no such station")
	Assert(txn.Sender == who, "only the reporter of the station")
	Assert(!silent.Exists(id), "station is silent")
	Assert(value > 0, "reading is zero")
	if last, ok := values[id]; ok {
		step := MulDiv(last, limit, percent)
		Assert(value <= last+step, "reading is too high")
		Assert(value+step >= last, "reading is too low")
	}
	values[id] = value
	times[id] = global.LatestTimestamp
}

func latest() {
	id := station()
	value, ok := values[id]
	Assert(ok, "no reading yet")
	reply(Itob(value) + Itob(times[id]))
}

//tealgo:clear
func Clear() bool { return true }
