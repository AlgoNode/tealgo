// Package parity is the TealGo form of puya/caller.py.
//
//tealgo:app
package parity

type Swapped struct {
	A uint64
	B uint64
}

type Mixed struct {
	On   bool
	Note string
	Who  address
	Off  bool
}

type Callee interface {
	Number(mode uint64) uint64
	Words(mode uint64) string
	Note(mode uint64, text string)
	Deposit(mode uint64, payment pay) uint64
	Refer(mode uint64, who account, coin asset, other account, target application)
	Many(uint64, uint64, uint64, uint64, uint64, uint64, uint64, uint64, uint64, uint64, uint64, uint64, uint64, uint64, string, bool, uint64)
}

//tealgo:bare create NoOp
func Create() {}

//tealgo:method
func Ask(id, mode, fee uint64) uint64 {
	return Callee{ApplicationID: id, Fee: fee}.Number(mode)
}

//tealgo:method
func Words(id, mode uint64) string { return Callee{ApplicationID: id, Fee: 0}.Words(mode) }

//tealgo:method
func Tell(id uint64, text string) { Callee{ApplicationID: id, Fee: 0}.Note(0, text) }

//tealgo:method call NoOp name=pay
func Deposit(id uint64, who address, amount uint64) uint64 {
	return Callee{ApplicationID: id, Fee: 0}.Deposit(0, itxn.Payment{Receiver: who, Amount: amount, Fee: 0})
}

//tealgo:method
func Refer(id uint64, who, other address, coin uint64) {
	Callee{ApplicationID: id, Fee: 0}.Refer(0, who, coin, other, id)
}

//tealgo:method
func Many(id, n uint64, text string) {
	Callee{ApplicationID: id, Fee: 0}.Many(0, n, n, n, n, n, n, n, n, n, n, n, n, n, text, n > 5, n+1)
}

//tealgo:method
func Swap(a, b uint64) { Emit(Swapped{A: a, B: b}) }

//tealgo:method
func Mix(on bool, note string, who address) uint64 {
	Emit(Mixed{On: on, Note: note, Who: who})
	return len(note)
}

//tealgo:method
func Credit(n uint64) bool {
	EnsureBudget(n, GroupCredit)
	return global.OpcodeBudget >= n
}

//tealgo:method
func Own(n uint64) bool {
	EnsureBudget(n, AppAccount)
	return global.OpcodeBudget >= n
}

//tealgo:clear
func Clear() bool { return true }
