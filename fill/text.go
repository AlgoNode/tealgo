package fill

import (
	"encoding/base32"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"

	"github.com/AlgoNode/tealgo/internal/account"
)

// The texts of values are those of the compiler for templates, see "Values of
// templates" in docs/TealGo.md. TestFillAsBuild compares the two.

var (
	arrayType  = regexp.MustCompile(`^\[([1-9][0-9]{0,3})\]byte$`)
	numberType = regexp.MustCompile(`^(?:byte|uint([1-9][0-9]{0,2})|ufixed([1-9][0-9]{0,2})x([1-9][0-9]{0,2}))$`)
	whole      = regexp.MustCompile(`^(0|[1-9](_?[0-9])*|0[xX](_?[0-9a-fA-F])+|0[bB](_?[01])+|0[oO](_?[0-7])+)$`)
	decimal    = regexp.MustCompile(`^([0-9](_?[0-9])*)\.([0-9](_?[0-9])*)$`)
)

// number returns the bits and the decimals of a type of numbers, or zero.
func number(t string) (bits, decimals int) {
	m := numberType.FindStringSubmatch(t)
	if m == nil {
		return 0, 0
	}
	bits, _ = strconv.Atoi(m[1] + m[2])
	decimals, _ = strconv.Atoi("0" + m[3])
	if t == "byte" {
		bits = 8
	}
	if bits%8 != 0 || bits > 512 {
		return 0, 0
	}
	return bits, decimals
}

// sizeOf returns the bytes that a value of a type has in the program.
func sizeOf(t string) (int, error) {
	if m := arrayType.FindStringSubmatch(t); m != nil {
		return strconv.Atoi(m[1])
	}
	bits, _ := number(t)
	switch {
	case bits > 0:
		return bits / 8, nil
	case t == "bool":
		return 1, nil
	case t == "address":
		return 32, nil
	}
	return 0, errors.New("unknown type")
}

func parse(t, text string) ([]byte, error) {
	size, err := sizeOf(t)
	if err != nil {
		return nil, err
	}
	bits, decimals := number(t)
	switch {
	case t == "bool":
		if text != "true" && text != "false" {
			return nil, errors.New("a bool is true or false")
		}
		return map[string][]byte{"true": {1}, "false": {0}}[text], nil
	case t == "address":
		data, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(text)
		if err != nil || len(data) != 36 || account.Text([32]byte(data)) != text {
			return nil, errors.New("an address has 58 characters, A to Z and 2 to 7, and its checksum must be right")
		}
		return data[:32], nil
	case bits == 0:
		data, err := hex.DecodeString(strings.TrimPrefix(text, "0x"))
		if !strings.HasPrefix(text, "0x") {
			var plain string
			if plain, err = strconv.Unquote(text); strings.HasPrefix(text, "'") {
				err = errors.New("one character")
			}
			data = []byte(plain)
		}
		if err != nil || len(data) != size {
			return nil, fmt.Errorf("%s takes 0x and %d hex digits, or a quoted text of %d bytes", t, 2*size, size)
		}
		return data, nil
	}
	digits, base := text, 0
	if decimals > 0 {
		m := decimal.FindStringSubmatch(text)
		if m == nil {
			return nil, fmt.Errorf("%s takes a number with a point, such as 1.25", t)
		}
		part := strings.ReplaceAll(m[3], "_", "")
		if len(part) > decimals {
			return nil, fmt.Errorf("%s has at most %d decimals", t, decimals)
		}
		digits, base = strings.ReplaceAll(m[1], "_", "")+part+strings.Repeat("0", decimals-len(part)), 10
	} else if !whole.MatchString(text) {
		return nil, fmt.Errorf("%s takes a number such as 4711", t)
	}
	n, ok := new(big.Int).SetString(digits, base)
	if !ok || n.BitLen() > bits {
		return nil, fmt.Errorf("the number does not fit %s", t)
	}
	return n.FillBytes(make([]byte, size)), nil
}

// text writes the bytes of a value in the form of a manifest.
func text(t string, data []byte) string {
	bits, decimals := number(t)
	switch {
	case t == "bool":
		return strconv.FormatBool(data[0] == 1)
	case t == "address":
		return account.Text([32]byte(data))
	case bits == 0:
		return "0x" + hex.EncodeToString(data)
	}
	out := new(big.Int).SetBytes(data).String()
	if decimals > 0 {
		out = strings.Repeat("0", max(0, decimals+1-len(out))) + out
		out = out[:len(out)-decimals] + "." + out[len(out)-decimals:]
	}
	return out
}
