// Package logged fails with errors that log their code first, as ARC-65
// describes it. The test deploys it twice and compares the log and the place of
// each failure, also of an inner call.
//
//tealgo:app global=1,0
package logged

import "github.com/AlgoNode/tealgo/m1/testdata/shared/gate"

var (
	ErrZero   = errors.Logged("Zero", "the amount is zero")
	ErrLimit  = errors.Logged("Limit:at most 100", "more than a call can take")
	ErrLate   = errors.Logged("Late", "too late")
	ErrOdd    = errors.Logged("Odd_1", "an odd amount")
	ErrFull   = errors.Logged("Full", "the total is too large")
	ErrSilent = errors.New("without a log")
)

type Peer interface {
	Take(amount uint64, open bool) uint64
}

var total = Global[uint64]("t")

//tealgo:bare create NoOp
func Create() { total = 0 }

//tealgo:bare call NoOp
func Idle() {}

// half fails in a function, with values of its callers on the stack.
func half(n uint64) uint64 {
	if n%2 == 1 {
		panic(ErrOdd)
	}
	return n / 2
}

// Take changes the state and logs before some of its checks.
//
//tealgo:method
func Take(amount uint64, open bool) uint64 {
	gate.Pass(open)
	Assert(amount > 0, ErrZero)
	total += amount
	Log("taken")
	Assert(amount <= 100, ErrLimit)
	Assert(amount != 77, ErrSilent)
	return 1000 + half(amount)*2 + half(amount+total%2)
}

// Sum fails in a round of a loop, with ErrZero as in take.
//
//tealgo:method
func Sum(list []uint64) uint64 {
	all := 0
	for _, n := range list {
		Assert(n > 0, ErrZero)
		Assert(all <= 1000, ErrFull)
		all += n
	}
	return all
}

// Kind fails in the cases of a switch and behind it.
//
//tealgo:method
func Kind(n uint64) uint64 {
	switch n {
	case 1:
		panic(ErrLate)
	case 2:
		Assert(total == 5, ErrLate)
	case 3:
		panic(ErrSilent)
	case 4:
		panic(gate.ErrShut)
	}
	if n > 10 {
		panic(ErrLimit)
	}
	return n
}

// Relay calls another copy. Its own failure behind an inner call logs too.
//
//tealgo:method
func Relay(to uint64, amount uint64, open bool) uint64 {
	got := Peer{ApplicationID: to, Fee: 0}.Take(amount, open)
	Assert(got != 1006, ErrLate)
	return got
}

// Noisy logs many times before it fails. The log of the error needs a place of
// its own among the 32 and room in the 1,024 bytes.
//
//tealgo:method
func Noisy(times uint64, size uint64, ok bool) {
	for range min(times, 32) {
		Log(ZeroBytes(size))
	}
	Assert(ok, ErrLate)
}

//tealgo:readonly
func Look(least uint64) uint64 {
	Assert(total >= least, ErrZero)
	return total
}

//tealgo:clear
func Clear() bool { return true }
