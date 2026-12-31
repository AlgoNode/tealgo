// Package factory creates applications from programs that it holds, uses them
// and replaces their programs. A test compares each program with its own build.
//
//tealgo:app global=1,0 extra=5
package factory

const (
	label bytes  = "double"
	fast  uint64 = 2
)

var single = Program("m1/testdata/embedded/counter.go", Template("STEP", 1), Template("LABEL", "single"))
var double = Program("m1/testdata/embedded/counter.go", Template("LABEL", label), Template("STEP", fast))
var better = Program("m1/testdata/embedded/better.go")
var digits = Program("m1/testdata/embedded/digits.go")
var escrow = Program("m1/testdata/embedded/escrow.go", Template("MOST", 50_000))

var sold = Global[uint64]("sold")

type Counter interface {
	Create(start uint64) uint64
	Add(n uint64) uint64
	Update()
	Remove() uint64
}

type Digits interface {
	Digit(n uint64) uint64
}

//tealgo:bare create NoOp
func Start() { sold = 0 }

// Open creates a counter by its method and returns its ID and its answer.
//
//tealgo:method
func Open(from uint64, twice bool, fee uint64) (uint64, uint64) {
	first := 0
	if twice {
		first = Counter{Program: double, Fee: fee}.Create(from)
	} else {
		first = Counter{Program: single, Fee: fee}.Create(from)
	}
	return InnerField(0, CreatedApplicationID), first
}

// OpenDigits creates by a bare call, behind a payment in the same group.
//
//tealgo:method
func OpenDigits(to address, amount uint64) uint64 {
	itxn.Submit(itxn.Payment{Receiver: to, Amount: amount, Fee: 0}, itxn.ApplicationCall{Program: digits, Note: "digits", Fee: 0})
	return InnerField(1, CreatedApplicationID)
}

//tealgo:method
func Add(id, n uint64) uint64 { return Counter{ApplicationID: id, Fee: 0}.Add(n) }

// Improve and enlarge update through the program that runs so far. The first
// keeps the sizes of the application.
//
//tealgo:method
func Improve(id uint64) {
	Counter{ApplicationID: id, OnCompletion: 4, Program: better, Fee: 0}.Update()
}

// Enlarge states sizes of its own. The ledger takes all three from the update
// unless all are zero.
//
//tealgo:method
func Enlarge(id, pages, uints, texts uint64) {
	Counter{ApplicationID: id, OnCompletion: 4, Program: digits, ExtraProgramPages: pages, GlobalNumUint: uints, GlobalNumByteSlice: texts, Fee: 0}.Update()
}

//tealgo:method
func Digit(id, n uint64) uint64 { return Digits{ApplicationID: id, Fee: 0}.Digit(n) }

// Improved tells whether an application runs exactly the better counter. It
// fails for the digits, which are too long for one value.
//
//tealgo:readonly
func Improved(id uint64) bool {
	approval, there := AppParam(id, AppApprovalProgram)
	exit, _ := AppParam(id, AppClearStateProgram)
	return there && approval == better.Approval() && exit == better.Clear()
}

//tealgo:method
func Remove(id uint64) uint64 {
	return Counter{ApplicationID: id, OnCompletion: 5, Fee: 0}.Remove()
}

//tealgo:method
func Discard(id uint64) {
	itxn.Submit(itxn.ApplicationCall{ApplicationID: id, OnCompletion: 5, Fee: 0})
}

// Buy trusts only payments that the escrow's program has signed.
//
//tealgo:method
func Buy(payment pay) uint64 {
	Assert(payment.Sender == escrow.Address(), "not from the escrow")
	Assert(payment.Receiver == app.Address, "receiver")
	sold += payment.Amount
	return sold
}

//tealgo:clear
func Clear() bool { return true }
