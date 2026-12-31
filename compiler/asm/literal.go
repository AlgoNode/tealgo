package asm

import (
	"bytes"
	"crypto/sha512"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// maxBytes is the longest AVM byte string.
const maxBytes = 4096

// named holds the constants of int: actions of application calls and types of
// transactions, with their older long names.
var named = map[string]uint64{
	"NoOp": 0, "OptIn": 1, "CloseOut": 2, "ClearState": 3, "UpdateApplication": 4, "DeleteApplication": 5,
	"unknown": 0, "pay": 1, "keyreg": 2, "acfg": 3, "axfer": 4, "afrz": 5, "appl": 6, "stpf": 7, "hb": 8,
	"Payment": 1, "KeyRegistration": 2, "AssetConfig": 3, "AssetTransfer": 4, "AssetFreeze": 5, "ApplicationCall": 6,
}

// word reads a number in the notation of Go: decimal, 0x, 0o, 0b or a leading 0.
func word(s string) (uint64, error) {
	n, err := strconv.ParseUint(s, 0, 64)
	if errors.Is(err, strconv.ErrRange) {
		return 0, fmt.Errorf("%s does not fit 64 bits", s)
	}
	if err != nil {
		return 0, fmt.Errorf("%q is not a number", s)
	}
	return n, nil
}

// literal reads one byte constant and returns how many words it takes.
func literal(ts []token) ([]byte, int, error) {
	s := ts[0].text
	name, rest, call := strings.Cut(s, "(")
	var decode func(string) ([]byte, error)
	switch name {
	case "base64", "b64":
		decode = base64.StdEncoding.DecodeString
	case "base32", "b32":
		decode = func(s string) ([]byte, error) {
			if strings.Contains(s, "=") {
				return base32.StdEncoding.DecodeString(s)
			}
			return base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(s)
		}
	}
	size := 1
	var b []byte
	var err error
	switch {
	case decode != nil:
		if !call {
			if len(ts) == 1 {
				return nil, 1, fmt.Errorf("%s needs a value", s)
			}
			rest, size = ts[1].text, 2
		} else if at := strings.Index(rest, ")"); at < 0 || at != len(rest)-1 {
			return nil, 1, fmt.Errorf("%s must end with its first closing parenthesis", s)
		} else {
			rest = rest[:at]
		}
		if b, err = decode(rest); err != nil {
			err = fmt.Errorf("%s: %w", name, err)
		}
	case strings.HasPrefix(s, "0x"):
		if b, err = hex.DecodeString(s[2:]); err != nil {
			err = fmt.Errorf("%.40s: %w", s, err)
		}
	case strings.HasPrefix(s, `"`):
		b, err = quoted(s)
	default:
		err = fmt.Errorf("%.40s is not a byte constant", s)
	}
	if err == nil && len(b) > maxBytes {
		err = fmt.Errorf("a constant of %d bytes, more than %d", len(b), maxBytes)
	}
	return b, size, err
}

// quoted reads a string with the escapes \n \r \t \\ \" and \xHH.
func quoted(s string) ([]byte, error) {
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return nil, fmt.Errorf("%.40s is not a complete string", s)
	}
	s = s[1 : len(s)-1]
	var out []byte
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' {
			out = append(out, s[i])
			continue
		}
		if i++; i == len(s) {
			return nil, errors.New("the string ends within an escape")
		}
		if s[i] == 'x' {
			b, err := hex.DecodeString(s[i+1 : min(i+3, len(s))])
			if err != nil || len(b) != 1 {
				return nil, errors.New(`\x needs two hex digits`)
			}
			out = append(out, b[0])
			i += 2
			continue
		}
		at := strings.IndexByte(`nrt\"`, s[i])
		if at < 0 {
			return nil, fmt.Errorf(`unknown escape \%c`, s[i])
		}
		out = append(out, "\n\r\t\\\""[at])
	}
	return out, nil
}

// address reads an account address and checks its form and its checksum.
func address(s string) ([]byte, error) {
	encoding := base32.StdEncoding.WithPadding(base32.NoPadding)
	b, err := encoding.DecodeString(s)
	if err != nil || len(b) != 36 {
		return nil, fmt.Errorf("%.80s is not an address", s)
	}
	if sum := sha512.Sum512_256(b[:32]); !bytes.Equal(b[32:], sum[28:]) {
		return nil, fmt.Errorf("the checksum of %s is wrong", s)
	}
	if encoding.EncodeToString(b) != s {
		return nil, fmt.Errorf("%s is not the usual form of this address", s)
	}
	return b[:32], nil
}

// selector hashes a method signature, which it does not check.
func selector(s string) ([]byte, error) {
	b, err := quoted(s)
	if err != nil {
		return nil, err
	}
	sum := sha512.Sum512_256(b)
	return sum[:4], nil
}
