// Test fixture. Both calls of each library function give one parameter the same
// constant, so the optimized program does without that parameter.
//
//tealgo:app
package constants

import "tealgo/math"
import "tealgo/send"

//tealgo:bare create NoOp
func Create() {}

//tealgo:method
func Give(to address, n uint64) { send.Payment(to, n, 0) }

//tealgo:method
func GiveMore(to address, n uint64) { send.Payment(to, n+1, 0) }

//tealgo:method
func Rate(a, b uint64) uint64 { return math.MulDivRound(a, b, 1000) }

//tealgo:method
func RateMore(a, b uint64) uint64 { return math.MulDivRound(a, b+1, 1000) }

// GCD assigns both of its parameters.
//
//tealgo:method
func Divisor(a uint64) uint64 { return math.GCD(a, 360) }

//tealgo:method
func DivisorMore(a uint64) uint64 { return math.GCD(a+1, 360) }

//tealgo:clear
func Clear() bool { return true }
