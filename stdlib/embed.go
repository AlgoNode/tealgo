// Package stdlib ships TealGo source with the compiler. These files are
// compiled through the same package loader as the contract's own helpers.
package stdlib

import "embed"

//go:embed _src/*.go LICENSE
var files embed.FS

// Read returns a fresh copy. Only a single package name can follow tealgo/.
func Read(name string) ([]byte, error) {
	return files.ReadFile("_src/" + name + ".go")
}
