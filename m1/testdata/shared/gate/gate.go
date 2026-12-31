// Package gate declares an error that logs its code, for every contract that
// imports it.
//
//tealgo:package
package gate

var ErrShut = errors.Logged("Shut", "the gate is shut")

// Pass refuses a call while the gate is shut.
func Pass(open bool) { Assert(open, ErrShut) }
