//go:build goavm_m0

package logic

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"fmt"
	"math/big"
	"testing"

	tx "github.com/algorand/go-algorand/data/transactions"
	"github.com/algorand/go-algorand/ledger/simulation"
	"github.com/algorand/go-sumhash"
	"golang.org/x/crypto/sha3"
)

// pooled adds bare calls until the group can pay for one large verification.
func (w *world) pooled(call tx.Transaction, calls int) []tx.Transaction {
	group := []tx.Transaction{call}
	for len(group) < calls {
		group = append(group, w.app(1+len(group)%3, ""))
	}
	return group
}

// Go's crypto/rsa decides every expectation, never a copy of the lowering.
func TestM1RSA(t *testing.T) {
	t.Setenv("GODEBUG", "rsa1024min=0") // the oracle must accept 512-bit keys
	fixture(t, "signatures", func(w *world, c *compiled) {
		create := w.create(0, 0, 0, 0, "")
		create.ExtraProgramPages = 1
		w.ends(c, "approve", "", create)
		aliases := 0
		data := bytes.Repeat([]byte("signed attributes "), 9)[:150]
		for _, bits := range []int{512, 1024, 2048, 4096} {
			key, e := rsa.GenerateKey(rand.Reader, bits)
			check(t, e)
			size, n := bits/8, key.N
			raw := func(x *big.Int) []byte { return x.FillBytes(make([]byte, size)) }
			// apply signs an arbitrary block, valid or not.
			apply := func(block []byte) []byte { return raw(new(big.Int).Exp(new(big.Int).SetBytes(block), key.D, n)) }
			calls := map[int]int{512: 2, 1024: 3, 2048: 6, 4096: 16}[bits]
			for _, h := range []struct {
				name string
				hash crypto.Hash
			}{{"sha256", crypto.SHA256}, {"sha512", crypto.SHA512}} {
				if bits == 512 && h.hash == crypto.SHA512 {
					continue // rejected by the compiler
				}
				hashed := func(data []byte) []byte { f := h.hash.New(); f.Write(data); return f.Sum(nil) }
				sel := method(fmt.Sprintf("rsa%d%s(byte[],byte[],byte[])bool", bits, h.name))
				var last simulation.TxnGroupResult
				try := func(outcome string, data, sig, modulus []byte) {
					t.Helper()
					arg := func(b []byte) []byte { return encode(t, "string", string(b)) }
					r := w.ends(c, outcome, "", w.pooled(w.app(1, sel, arg(data), arg(sig), arg(modulus)), calls)...)
					last = r
					if outcome != "approve" {
						return
					}
					pub := &rsa.PublicKey{N: new(big.Int).SetBytes(modulus), E: 65537}
					sameLogs(t, r, ret(t, "bool", rsa.VerifyPKCS1v15(pub, h.hash, hashed(data), sig) == nil))
				}
				sig, e := rsa.SignPKCS1v15(nil, key, h.hash, hashed(data))
				check(t, e)
				modulus := raw(n)
				try("approve", data, sig, modulus)
				t.Logf("%d bits %s: cost %d with %d bare calls", bits, h.name, w.records[len(w.records)-1].Cost, calls-1)
				if got := logs(last)[0]; got != ret(t, "bool", true) {
					t.Fatal("valid signature refused")
				}
				if bits < 4096 || h.hash == crypto.SHA512 {
					flip := func(b []byte, at int) []byte { b = bytes.Clone(b); b[at] ^= 1; return b }
					try("approve", flip(data, 3), sig, modulus)
					try("approve", nil, sig, modulus)
					for _, at := range []int{0, size / 2, size - 1} {
						try("approve", data, flip(sig, at), modulus)
					}
					try("approve", data, sig, flip(modulus, size-2))
					try("approve", data, make([]byte, size), modulus)
					try("approve", data, modulus, modulus)
					// The recovered block of each forgery is almost right.
					good := new(big.Int).Exp(new(big.Int).SetBytes(sig), big.NewInt(65537), n).FillBytes(make([]byte, size))
					tail := size - h.hash.Size() - 20 // the zero before DigestInfo
					var blocks [][]byte
					for _, at := range []int{1, 2, tail - 1, tail, tail + 1, tail + 16, size - 1} {
						blocks = append(blocks, flip(good, at))
					}
					// Short padding followed by the digest and free bytes at the end.
					early := append([]byte{0, 1, 255, 255, 255, 255, 255, 255, 255, 255}, good[tail:]...)
					if len(early) <= size {
						blocks = append(blocks, append(early, make([]byte, size-len(early))...))
					}
					for _, block := range blocks {
						try("approve", data, apply(block), modulus)
					}
					// The same residue above the modulus has a second spelling.
					room := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), uint(bits)), n)
					found := aliases
					for i := range 4096 {
						other := fmt.Appendf(nil, "message %d", i)
						s, e := rsa.SignPKCS1v15(nil, key, h.hash, hashed(other))
						check(t, e)
						if x := new(big.Int).SetBytes(s); x.Cmp(room) < 0 {
							try("approve", other, raw(x.Add(x, n)), modulus)
							if logs(last)[0] != ret(t, "bool", false) {
								t.Fatal("accepted a signature above the modulus")
							}
							aliases++
							break
						}
						if i == 200 && bits == 4096 {
							break // rare for this modulus, smaller sizes cover it
						}
					}
					if aliases == found { // keep the number of groups fixed
						try("approve", data, raw(new(big.Int).Sub(n, big.NewInt(1))), modulus)
					}
					try("trap", data, sig[1:], modulus)
					try("trap", data, append([]byte{0}, sig...), modulus)
					try("trap", data, sig, modulus[1:])
					try("trap", data, sig, append([]byte{0}, modulus...))
					low := bytes.Clone(modulus)
					low[0] &= 0x7f
					try("trap", data, sig, low)
				}
			}
		}
		if aliases == 0 {
			t.Fatal("no signature above the modulus was tried")
		}
	})
}

// The signature comes from openssl dgst -sha256 -sign.
func TestM1FixedKey(t *testing.T) {
	fixture(t, "fixedkey", func(w *world, c *compiled) {
		w.ends(c, "approve", "", w.create(0, 0, 0, 0, ""))
		sig := unhex("42e4f93bf3732a8603b58d4d6c6b17bfc20408e709a667e3aa8a3c49a6f6391b699dda384c2ca1deaba0def2bfb42c22eec9dc767a6d99904ac2386d9249e32e2ca7bd2aa41780e7616527238a54ea909056b03624ca11eb1c8f9f6627232b6240da7aafabd5b458d2bb27af5b975711c8c6124660369aa587ae032bac32cc315beffdb9dc5893f613dfe362355976974b941ddf677bad8ac84d23de43b9382e07a790a145b321aad7a512820037f5d4ade55806f334a4f932b822aa3fb7eeabbd1c91321918986ed62e15b32f4754350ceeaf7357f52c0579302b31e7aa8b5fc781f4a5d95b1711d5de3a8e95cb5518aef7a4829373b4eec9cf311bcba484e5")
		call := func(message string, sig []byte) []tx.Transaction {
			return w.pooled(w.app(1, method("accept(byte[],byte[])void"), encode(t, "string", message), encode(t, "string", string(sig))), 5)
		}
		w.ends(c, "approve", "", call("signed by openssl", sig)...)
		w.ends(c, "trap", "signature", call("signed by OpenSSL", sig)...)
		w.ends(c, "trap", "VerifyRSA2048(sha256, message, sig, key)", call("signed by openssl", sig[1:])...)
	})
}

func TestM1Digests(t *testing.T) {
	fixture(t, "signatures", func(w *world, c *compiled) {
		create := w.create(0, 0, 0, 0, "")
		create.ExtraProgramPages = 1
		w.ends(c, "approve", "", create)
		sum := func(kind int, data []byte) []byte {
			switch kind {
			case 0:
				v := sha256.Sum256(data)
				return v[:]
			case 1:
				v := sha512.Sum512(data)
				return v[:]
			case 2:
				v := sha512.Sum512_256(data)
				return v[:]
			case 3:
				f := sha3.NewLegacyKeccak256()
				f.Write(data)
				return f.Sum(nil)
			case 4:
				v := sha3.Sum256(data)
				return v[:]
			}
			f := sumhash.New512(nil)
			f.Write(data)
			return f.Sum(nil)
		}
		for kind := range 6 {
			for _, data := range []string{"", "abc", string(bytes.Repeat([]byte{7}, 200))} {
				r := w.ends(c, "approve", "", w.pooled(w.app(1, method("digest(uint64,byte[])byte[]"), word(uint64(kind)), encode(t, "string", data)), 8)...)
				sameLogs(t, r, ret(t, "string", string(sum(kind, []byte(data)))))
			}
		}
		power := method("power(byte[],byte[],byte[])byte[]")
		for _, v := range [][3]string{{"\x04", "\x0d", "\x01\xf1"}, {"\x00\x00\x03", "", "\x07"}, {"", "\x05", "\x07"}, {"\x05", "\x02", "\x01"}, {"\xff\xff\xff\xff\xff", "\x01\x00\x01", "\x00\xfd"}, {"\x02", "\x01", ""}, {"", "", "\x07"}} {
			num := func(s string) *big.Int { return new(big.Int).SetBytes([]byte(s)) }
			call := w.pooled(w.app(1, power, encode(t, "string", v[0]), encode(t, "string", v[1]), encode(t, "string", v[2])), 2)
			if num(v[2]).Sign() == 0 || num(v[0]).Sign() == 0 && num(v[1]).Sign() == 0 {
				w.ends(c, "trap", "ModExp(base, exponent, modulus)", call...)
				continue
			}
			want := new(big.Int).Exp(num(v[0]), num(v[1]), num(v[2])).Bytes()
			sameLogs(t, w.ends(c, "approve", "", call...), ret(t, "string", string(want)))
		}
	})
}
