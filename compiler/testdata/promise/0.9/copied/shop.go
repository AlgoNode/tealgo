// Package shop has packages of another repository beside its go.mod.
//
//tealgo:app
package shop

import "example.org/kit/sum"

//tealgo:bare create NoOp
func Create() {}

//tealgo:method
func Buy(price, tax uint64) uint64 { return sum.Middle(price, tax) + sum.Extra }

//tealgo:clear
func Clear() bool { return true }
