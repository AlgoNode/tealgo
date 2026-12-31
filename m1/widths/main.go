// Command widths writes four contracts that together use every integer width
// and a fixed-point type of each size, and the same contracts for PuyaPy.
package main

import (
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	for part := range 4 {
		write(part)
	}
}

func write(part int) {
	var teal, puya strings.Builder
	teal.WriteString("//tealgo:app extra=3\npackage widths\n\n//tealgo:bare create NoOp\nfunc Start() {}\n")
	// PuyaPy checks the length of a number, not its value. The division by one
	// drops the leading zeros and stays, because the compiler does not know it.
	fmt.Fprintf(&puya, "from typing import Literal as L\n\nfrom algopy import ARC4Contract, Global, arc4\n\n\nclass Widths%d(ARC4Contract):\n", part)
	for bits := 128*part + 8; bits <= 128*part+128; bits += 8 {
		most := new(big.Int).Lsh(big.NewInt(1), uint(bits))
		most.Sub(most, big.NewInt(1))
		decimals := bits * 5 / 16
		digits := fmt.Sprintf("%0*d", decimals+1, most)
		at := len(digits) - decimals
		decimal := digits[:at] + "." + digits[at:]
		big := map[bool]string{true: "Big"}[bits > 64]
		number, fixed := fmt.Sprintf("arc4.%sUIntN[L[%d]]", big, bits), fmt.Sprintf("arc4.%sUFixedNxM[L[%d], L[%d]]", big, bits, decimals)
		fmt.Fprintf(&teal, `
//tealgo:method
func U%[1]d(x uint%[1]d, y uint%[1]d) (uint%[1]d, bool, bool, bool) { return y, x == y, x < y, %[2]d == x }

//tealgo:method
func N%[1]d(x uint512) uint%[1]d { return Narrow[uint%[1]d](x) }

//tealgo:method
func F%[1]d(x ufixed%[1]dx%[3]d, y ufixed%[1]dx%[3]d) (ufixed%[1]dx%[3]d, bool, bool) { return y, x == y, %[4]s == x }
`, bits, most, decimals, decimal)
		fmt.Fprintf(&puya, `
    @arc4.abimethod
    def u%[1]d(self, x: %[2]s, y: %[2]s) -> tuple[%[2]s, bool, bool, bool]:
        return y, x == y, x < y, x == %[4]d

    @arc4.abimethod
    def n%[1]d(self, x: arc4.UInt512) -> %[2]s:
        return %[2]s(x.as_biguint() // Global.group_size)

    @arc4.abimethod
    def f%[1]d(self, x: %[3]s, y: %[3]s) -> tuple[%[3]s, bool, bool]:
        return y, x == y, x == %[3]s("%[5]s")
`, bits, number, fixed, most, decimal)
	}
	teal.WriteString("\n//tealgo:clear\nfunc Clear() bool { return true }\n")
	for name, text := range map[string]string{".go": teal.String(), ".py": puya.String()} {
		if err := os.WriteFile(filepath.Join(os.Args[1], fmt.Sprint("widths", part, name)), []byte(text), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
}
