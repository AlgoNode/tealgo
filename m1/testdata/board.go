// Package board sells space for messages. It shares its owner, its switch and
// the fee with another contract.
//
//tealgo:app global=2,1
package board

import "github.com/AlgoNode/tealgo/m1/testdata/shared/fees"
import control "github.com/AlgoNode/tealgo/m1/testdata/shared/owner"
import "github.com/AlgoNode/tealgo/m1/testdata/shared/pause"

const (
	perByte uint64 = 100
	cut     uint64 = 250
)

var posts = Global[uint64]("posts")

// Posted has the author's share of the price, which the owner owes.
type Posted struct {
	Number uint64
	Share  uint64
	Text   string
}

//tealgo:bare create NoOp
func Create() {
	control.Start()
	posts = 0
}

//tealgo:method call NoOp name=transfer_ownership
func HandOver(to address) { control.Hand(to) }

//tealgo:method
func Stop(on bool) { pause.Set(on) }

//tealgo:readonly
func Owner() address { return control.Current }

//tealgo:method
func Post(payment pay, text string) uint64 {
	pause.Running()
	Assert(payment.Receiver == control.Current, "receiver")
	size := len(bytes(text))
	Assert(size > 0 && size <= 64, "size")
	Assert(payment.Amount == size*perByte, "price")
	number := posts + 1
	posts = number
	Emit(Posted{Number: number, Share: fees.Of(payment.Amount, cut).Net, Text: text})
	return number
}

//tealgo:method
func Reset() {
	control.Only()
	posts = 0
}

//tealgo:method call DeleteApplication
func Remove() {
	control.Only()
	Assert(pause.Stopped.GetOr(0) == 1, "still running")
}

//tealgo:clear
func Clear() bool { return true }
