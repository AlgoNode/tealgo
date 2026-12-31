// Package savings names storage as Go names variables and maps, and it names
// its errors. The test has the same functions on Go maps and compares results,
// logs, failures and the whole state.
//
//tealgo:app global=9,1 local=5,0
package savings

type Goal struct {
	Amount uint64
	Open   bool
	Marks  [3]uint64
}

var ErrOwner = errors.New("only the owner")

var (
	ErrPaused = errors.New("paused")
	ErrZero   = errors.New(zero)
	ErrClosed = errors.New("goal is closed")
	ErrAbsent = errors.New("no such goal")
	ErrUnused = errors.New("nothing fails with this")
)

const zero = "amount is zero"

var owner = Global[address]("o")
var paused = Global[uint64]("p")
var total = Global[uint64]("t")
var levels = GlobalMap[uint8, uint64]("l")
var credits = Local[uint64]("c")
var marks = LocalMap[uint64, uint64]("m")
var balances = BoxMap[address, uint64]("b")
var goals = BoxMap[uint64, Goal]("g")
var best = Box[Goal]("best")

//tealgo:bare create NoOp
func Create() {
	owner = txn.Sender
	paused = 0
	total = 0
}

//tealgo:bare call OptIn
func Join() { credits = 0 }

// at shows how often and when its argument is evaluated.
func at(n uint64) uint64 {
	Log(Itob(n))
	return n
}

func running() { Assert(paused == 0, ErrPaused) }

//tealgo:method
func Pause(on uint64) {
	Assert(txn.Sender == owner, ErrOwner)
	paused = on
}

// Deposit is the counter that may not exist yet.
//
//tealgo:method
func Deposit(who address, amount uint64) uint64 {
	running()
	if amount == 0 {
		panic(ErrZero)
	}
	balances[who] = balances.GetOr(who, 0) + amount
	total += amount
	credits++
	credits[who] += 2
	return balances[who]
}

// Move fails if there is no entry to take from, and drops an empty one.
//
//tealgo:method
func Move(to address, amount uint64) {
	from := txn.Sender
	running()
	balances[from] -= amount
	if left, ok := balances[from]; ok && left == 0 {
		delete(balances, from)
	}
	before, found := balances[to]
	if !found {
		before = 0
	}
	balances[to] = before + amount
	credits--
}

//tealgo:method
func Swap(a, b address) {
	balances[a], balances[b] = balances[b], balances[a]
}

//tealgo:readonly
func Look(who address, k uint64) (uint64, bool, uint64, bool, uint64) {
	have, ok := balances[who]
	var mark, marked = marks[who][k]
	return have, ok, mark, marked, total
}

// Climb changes several entries, whose keys and values log their order.
//
//tealgo:method
func Climb(i, j, x uint64) (uint64, uint64) {
	levels[Narrow[uint8](at(i))] = levels.GetOr(Narrow[uint8](i), 1)
	levels[Narrow[uint8](at(i))] *= at(x)
	k := j
	k, levels[Narrow[uint8](at(j))], total = at(x), levels[Narrow[uint8](at(i))]+1, total+at(k)
	return k, levels[Narrow[uint8](j)]
}

// Note keeps one number for each account and key. Zero drops it.
//
//tealgo:method
func Note(who address, k, x uint64) uint64 {
	if x == 0 {
		delete(marks[who], k)
		return 0
	}
	marks[who][k] = x
	marks[who][at(k)] <<= 1
	return marks[who][k]
}

// Save changes a copy of a goal and writes it back.
//
//tealgo:method
func Save(id, i, amount uint64) (uint64, bool) {
	if _, ok := goals[id]; !ok {
		goals[id] = Goal{Open: true}
	}
	Assert(goals[id].Open, ErrClosed)
	goal := goals[id]
	goal.Marks[i] += amount
	goal.Amount += amount
	goal.Open = goal.Amount < 100
	goals[id] = goal
	if top, ok := best.Get(); !ok || top.Amount < goal.Amount {
		best = goals[id]
	}
	return best.Marks[i], best.Open
}

// Drop fails where the entry that it has just read is missing.
//
//tealgo:method
func Drop(id uint64) uint64 {
	goal, ok := goals[id]
	if !ok {
		panic(ErrAbsent)
	}
	delete(goals, id)
	_ = best.Delete()
	return goal.Amount
}

//tealgo:clear
func Clear() bool {
	total -= credits
	return paused == 0
}
