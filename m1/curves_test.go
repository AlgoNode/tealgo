//go:build goavm_m0

package logic

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"math/big"
	"testing"

	"github.com/algorand/go-algorand/crypto/secp256k1"
)

func TestM1Ed25519(t *testing.T) {
	fixture(t, "curves", func(w *world, c *compiled) {
		w.ends(c, "approve", "", w.create(0, 0, 0, 0, ""))
		pub, priv, e := ed25519.GenerateKey(rand.Reader)
		check(t, e)
		other, _, e := ed25519.GenerateKey(rand.Reader)
		check(t, e)
		flip := func(b []byte, at int) []byte { b = bytes.Clone(b); b[at] ^= 1; return b }
		// The bound form signs a hash of the program together with the data.
		program := sha512.Sum512_256(append([]byte("Program"), c.pair.approval...))
		wrap := map[string]func([]byte) []byte{
			"bare":  func(data []byte) []byte { return data },
			"bound": func(data []byte) []byte { return append(append([]byte("ProgData"), program[:]...), data...) },
		}
		for _, name := range []string{"bare", "bound"} {
			message := wrap[name]
			sel := method(name + "(byte[],byte[],byte[])bool")
			try := func(outcome string, want bool, data, sig, key []byte) {
				t.Helper()
				arg := func(b []byte) []byte { return encode(t, "string", string(b)) }
				r := w.ends(c, outcome, "", w.pooled(w.app(1, sel, arg(data), arg(sig), arg(key)), 4)...)
				if outcome == "approve" {
					if got := len(sig) == 64 && ed25519.Verify(key, message(data), sig); got != want {
						t.Fatal("bad vector")
					}
					sameLogs(t, r, ret(t, "bool", want))
				}
			}
			for _, data := range [][]byte{nil, []byte("message"), bytes.Repeat([]byte{7}, 300)} {
				sig := ed25519.Sign(priv, message(data))
				try("approve", true, data, sig, pub)
				try("approve", false, append(bytes.Clone(data), 0), sig, pub)
				try("approve", false, data, flip(sig, 0), pub)
				try("approve", false, data, flip(sig, 40), pub)
				try("approve", false, data, sig, other)
				try("trap", false, data, sig[1:], pub)
				try("trap", false, data, append(sig, 0), pub)
				try("trap", false, data, sig, pub[1:])
				try("trap", false, data, pub, sig)
				for swapped, wrong := range wrap {
					if swapped != name {
						try("approve", false, data, ed25519.Sign(priv, wrong(data)), pub)
					}
				}
			}
		}
	})
}

// The P-256 vectors come from crypto/ecdsa, which also judges every answer. Go
// has no secp256k1, so those come from the node's signer and only differ from a
// valid signature in the listed way.
func TestM1ECDSA(t *testing.T) {
	fixture(t, "curves", func(w *world, c *compiled) {
		w.ends(c, "approve", "", w.create(0, 0, 0, 0, ""))
		pad := func(n *big.Int) []byte { return n.FillBytes(make([]byte, 32)) }
		call := func(curve, outcome string, want bool, digest, r, s, x, y []byte) {
			t.Helper()
			var args [][]byte
			for _, b := range [][]byte{digest, r, s, x, y} {
				args = append(args, encode(t, "string", string(b)))
			}
			res := w.ends(c, outcome, "", w.pooled(w.app(1, method(curve+"(byte[],byte[],byte[],byte[],byte[])bool"), args...), 5)...)
			if outcome == "approve" {
				sameLogs(t, res, ret(t, "bool", want))
			}
		}
		flip := func(b []byte) []byte { b = bytes.Clone(b); b[9] ^= 1; return b }
		for _, message := range []string{"one", "two", "three"} {
			digest := sha256.Sum256([]byte(message))
			for _, curve := range []string{"r1", "k1"} {
				var r, s, x, y, n *big.Int
				if curve == "r1" {
					key, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
					check(t, e)
					r, s, e = ecdsa.Sign(rand.Reader, key, digest[:])
					check(t, e)
					x, y, n = key.X, key.Y, key.Params().N
				} else {
					seed := sha256.Sum256([]byte("key " + message))
					x, y = secp256k1.S256().ScalarBaseMult(seed[:])
					sig, e := secp256k1.Sign(digest[:], seed[:])
					check(t, e)
					r, s, n = new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:64]), secp256k1.S256().Params().N
				}
				high := new(big.Int).Sub(n, s) // the other valid spelling of s
				vectors := []struct {
					want               bool
					digest, r, s, x, y []byte
				}{
					{true, digest[:], pad(r), pad(s), pad(x), pad(y)},
					{curve == "r1", digest[:], pad(r), pad(high), pad(x), pad(y)}, // secp256k1 accepts only the lower half
					{false, flip(digest[:]), pad(r), pad(s), pad(x), pad(y)},
					{false, digest[:], flip(pad(r)), pad(s), pad(x), pad(y)},
					{false, digest[:], pad(r), flip(pad(s)), pad(x), pad(y)},
					{false, digest[:], pad(s), pad(r), pad(x), pad(y)},
					{false, digest[:], pad(r), pad(s), pad(y), pad(x)}, // not on the curve
					{false, digest[:], pad(r), pad(s), flip(pad(x)), pad(y)},
					{false, digest[:], make([]byte, 32), make([]byte, 32), pad(x), pad(y)},
				}
				for _, v := range vectors {
					if curve == "r1" && v.want != (elliptic.P256().IsOnCurve(new(big.Int).SetBytes(v.x), new(big.Int).SetBytes(v.y)) &&
						ecdsa.Verify(&ecdsa.PublicKey{Curve: elliptic.P256(), X: new(big.Int).SetBytes(v.x), Y: new(big.Int).SetBytes(v.y)}, v.digest, new(big.Int).SetBytes(v.r), new(big.Int).SetBytes(v.s))) {
						t.Fatal("bad vector")
					}
					call(curve, "approve", v.want, v.digest, v.r, v.s, v.x, v.y)
				}
				// Each curve refuses the other one's signatures.
				call(map[string]string{"r1": "k1", "k1": "r1"}[curve], "approve", false, digest[:], pad(r), pad(s), pad(x), pad(y))
				call(curve, "trap", false, digest[1:], pad(r), pad(s), pad(x), pad(y))
				call(curve, "trap", false, append(digest[:], 0), pad(r), pad(s), pad(x), pad(y))
			}
		}
	})
}
