// Package account has the contract accounts of signature programs, for the
// compiler and for package fill.
package account

import (
	"crypto/sha512"
	"encoding/base32"
	"errors"

	"filippo.io/edwards25519"
)

// Of hashes a program to the address of its contract account.
func Of(program []byte) [32]byte {
	return sha512.Sum512_256(append([]byte("Program"), program...))
}

// Text prints an address with its checksum.
func Text(address [32]byte) string {
	sum := sha512.Sum512_256(address[:])
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(append(address[:], sum[28:]...))
}

// Keyless reports whether no private key can exist for an address, because it
// is no point of Ed25519's curve.
func Keyless(address [32]byte) bool {
	_, err := new(edwards25519.Point).SetBytes(address[:])
	return err != nil
}

// Salted is the account of a program by the signature scheme ls, which AVM 14
// comes with. The address commits to the program and to a salt outside of it, the
// lowest one that gives an address without a private key. The node does the same
// in basics.CanonicalAddressSalt.
func Salted(program []byte) (address [32]byte, salt byte, err error) {
	for salt := range 256 {
		if address := sha512.Sum512_256(append([]byte("PQAls"+string([]byte{byte(salt)})), program...)); Keyless(address) {
			return address, byte(salt), nil
		}
	}
	return address, 0, errors.New("no salt gives an address without a private key")
}

// Move writes the lowest salt from 0 to 127 into the last byte of a program
// that gives an address without a private key.
func Move(program []byte) error {
	for salt := range 128 {
		if program[len(program)-1] = byte(salt); Keyless(Of(program)) {
			return nil
		}
	}
	return errors.New("no salt gives an address without a private key")
}
