// Package laters has a switch for the tests of values that are filled in after
// the build. No command sets it.
package laters

// Constants makes the compiler treat each named constant that a function reads
// as such a value, in applications too, and fill its value into the finished
// program. So the calls recorded for a contract test all steps from the source
// to the filled bytes.
var Constants bool

// Filled counts the places that got a value so.
var Filled int
