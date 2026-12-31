// Package hello returns a greeting as an ABI byte string.
//
//tealgo:app
package hello

//tealgo:create
func Create() {}

//tealgo:readonly
func Greet(name bytes) bytes {
	Assert(len(name) > 0 && len(name) <= 32, "name length")
	return "Hello, " + name
}

//tealgo:clear
func Clear() bool { return true }
