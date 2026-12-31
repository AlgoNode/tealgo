package front

import (
	"go/ast"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/ir"
)

// hashes lists the algorithm tokens of Hash.
var hashes = map[string]bool{"sha256": true, "keccak256": true, "sha512_256": true, "sha3_256": true, "sha512": true, "sumhash512": true}

// rsaHash is the end of a PKCS#1 v1.5 encoding: a zero byte and the DER
// DigestInfo header of RFC 8017, section 9.2, before the digest itself.
var rsaHash = map[string]struct {
	header string
	size   int
}{
	"sha256": {"\x00\x30\x31\x30\x0d\x06\x09\x60\x86\x48\x01\x65\x03\x04\x02\x01\x05\x00\x04\x20", 32},
	"sha512": {"\x00\x30\x51\x30\x0d\x06\x09\x60\x86\x48\x01\x65\x03\x04\x02\x03\x05\x00\x04\x40", 64},
}

// rsaBytes maps each verification built-in to its modulus length.
var rsaBytes = map[string]int{"VerifyRSA512": 64, "VerifyRSA1024": 128, "VerifyRSA2048": 256, "VerifyRSA4096": 512}

// token reads a contextual algorithm name, which is never a variable.
func (b *body) token(e ast.Expr, known func(string) bool) string {
	id, ok := e.(*ast.Ident)
	if !ok || !known(id.Name) {
		b.fail(e.Pos(), "E_TYPE", "unknown or unsupported algorithm")
	}
	return id.Name
}

func (b *body) hash(e *ast.CallExpr) *ir.Value {
	b.arity(e, "Hash", 2)
	name := b.token(e.Args[0], func(s string) bool { return hashes[s] })
	return b.one(name, ir.Bytes, b.want(e.Args[1], ir.Bytes))
}

// rsa checks a PKCS#1 v1.5 signature with public exponent 65537. The numbers
// are raw big-endian bytes, so nothing is decoded at run time. The expected
// encoding is rebuilt and compared whole, which leaves no padding to parse.
func (b *body) rsa(e *ast.CallExpr, name string) *ir.Value {
	b.arity(e, name, 4)
	size := rsaBytes[name]
	alg := b.token(e.Args[0], func(s string) bool { return rsaHash[s].size > 0 })
	h := rsaHash[alg]
	// bmodexp drops the leading zero byte, so the encoding starts at 0x01.
	fill := size - 2 - len(h.header) - h.size
	if fill < 8 {
		b.fail(e.Args[0].Pos(), "E_TYPE", "a %d-bit key is too short for %s", size*8, alg)
	}
	data, sig, key := b.want(e.Args[1], ir.Bytes), b.want(e.Args[2], ir.Bytes), b.want(e.Args[3], ir.Bytes)
	width := func(v *ir.Value, what string) {
		b.unit.rsa[v] = measured{what, uint64(size)}
		b.assert(b.one("==", ir.Bool, b.one("len", ir.Uint, v), b.num(uint64(size))), "")
	}
	width(sig, "signature")
	// A constant key that satisfies both checks needs none at run time.
	if c, ok := b.constantOf(e.Args[3]); !ok || len(c.Data) != size || c.Data[0] < 0x80 {
		width(key, "key")
		b.assert(b.one(">=", ir.Bool, b.one("getbyte", ir.Uint, key, b.num(0)), b.num(128)), "")
	}
	var ones *ir.Value
	if fill > 64 {
		ones = b.one("concat", ir.Bytes, b.raw("\x01"), b.one("b~", ir.Bytes, b.one("bzero", ir.Bytes, b.num(uint64(fill)))))
		ones = b.one("concat", ir.Bytes, ones, b.raw(h.header))
	} else {
		ones = b.raw("\x01" + strings.Repeat("\xff", fill) + h.header)
	}
	want := b.one("concat", ir.Bytes, ones, b.one(alg, ir.Bytes, data))
	got := b.one("bmodexp", ir.Bytes, sig, b.raw("\x01\x00\x01"), key)
	same := b.one("==", ir.Bool, want, got)
	// A signature of at least the modulus would be a second valid spelling.
	return b.one("&&", ir.Bool, same, b.one("b<", ir.Bool, sig, key))
}
