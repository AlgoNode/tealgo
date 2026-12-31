// Package budget raises the opcode budget on request.
//
//tealgo:app
package budget

//tealgo:bare create NoOp
//tealgo:bare call NoOp
func Idle() {}

// Credit logs what is left before and after.
//
//tealgo:method
func Credit(n uint64) (uint64, uint64) {
	before := global.OpcodeBudget
	EnsureBudget(n, GroupCredit)
	return before, global.OpcodeBudget
}

//tealgo:method
func Own(n uint64) (uint64, uint64) {
	before := global.OpcodeBudget
	EnsureBudget(n, AppAccount)
	return before, global.OpcodeBudget
}

// Work hashes with a budget for exactly that.
//
//tealgo:method
func Work(ensure bool, rounds uint64) bytes {
	if ensure {
		EnsureBudget(rounds*160+500, GroupCredit)
	}
	x := ZeroBytes(32)
	for i := range 200 {
		if i == rounds {
			break
		}
		x = Hash(keccak256, x)
	}
	return x
}

//tealgo:method
func Twice(a, b uint64) uint64 {
	EnsureBudget(a, GroupCredit)
	itxn.Submit(itxn.Payment{Receiver: app.Address, Amount: 1, Fee: 0})
	paid := InnerField(0, Amount)
	EnsureBudget(b, AppAccount)
	return paid
}

//tealgo:clear
func Clear() bool { return true }
