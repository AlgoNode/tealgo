//tealgo:app
package usage

var ErrLong = errors.New("long")

// Each method has a run that takes exactly the proven most of everything.

var notes = BoxMap[uint64, bytes]("n:")

//tealgo:bare create NoOp
func Create() {}

//tealgo:bare call NoOp
func Quota() {}

// The length of an operand decides the price.
//
//tealgo:method
func Digest(data bytes) {
	Assert(len(data) <= 200, ErrLong)
	Log(Hash(sha256, data+data))
}

// Nothing limits this one but the longest value.
//
//tealgo:method
func Anything(data bytes) { Log(Hash(sha256, data)) }

// steps does more work for a longer tail.
func steps(data bytes) bytes {
	for range 3 {
		data = Hash(sha256, data)
	}
	return data
}

// One helper has several callers with operands of different length.
//
//tealgo:method
func Callers(data bytes) {
	Assert(len(data) == 64, "width")
	short := steps("ab")
	long := steps(data + data + data)
	for range 2 {
		short = steps(short + long)
	}
	Log(short)
}

// Only one of the arms runs. The dear one is not the longest.
//
//tealgo:method
func Arms(which uint64, data bytes) {
	Assert(len(data) <= 100, ErrLong)
	out := "none"
	switch which {
	case 0:
		for range 4 {
			out = Hash(sha256, out)
		}
	case 1:
		out = Itob(which) + Itob(which+1) + Itob(which+2)
	default:
		out = Hash(sha3_256, data)
	}
	Log(out)
}

// A jump out of the inner loop, one to its next turn and one out of both.
//
//tealgo:method
func Jumps(stop, skip, end uint64) {
	seen := 0
	for i := 0; i < 4; i++ {
		if i == end {
			break
		}
		for j := range 5 {
			if j == skip {
				continue
			}
			if j == stop {
				break
			}
			seen += i * j
		}
	}
	Log(Itob(seen))
}

// Every turn may log, and a last line follows.
//
//tealgo:method
func Lines(count uint64) {
	for i := range 6 {
		if i < count {
			Log(Itob(i))
		}
	}
	Log("end")
}

//tealgo:method
func Store(count uint64) {
	for i := range 3 {
		if i < count {
			notes[i] = Itob(i) + "note"
		}
	}
	BoxPut("fixed", "0123456789")
}

// A group in each turn, with a call from the second turn on.
//
//tealgo:method
func Send(count, other uint64) {
	for i := range 3 {
		if i < count {
			InnerBegin(pay)
			InnerSet(Receiver, app.Address)
			InnerFee(0)
			InnerNext(appl)
			InnerSet(ApplicationID, other)
			InnerFee(0)
			InnerSubmit()
		}
	}
}

//tealgo:clear
func Clear() bool {
	Log("bye")
	return true
}
