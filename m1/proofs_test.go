//go:build goavm_m0

package logic

import (
	"bytes"
	"crypto/elliptic"
	"encoding/json"
	"fmt"
	"math/big"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/algorand/go-algorand/crypto"
	"github.com/algorand/go-algorand/data/basics"
	tx "github.com/algorand/go-algorand/data/transactions"
	"golang.org/x/crypto/sha3"
)

// proof is one call of the proofs contract. The source operation at site must
// trap if want is empty.
type proof struct {
	sig   string
	args  [][]byte
	units uint64 // budget from inner calls
	key   []byte // travels in the next call of the group
	site  string
	want  string
}

var groupNames = []string{"BN254g1", "BN254g2", "BLS12_381g1", "BLS12_381g2"}

func blob(b []byte) []byte { return append([]byte{byte(len(b) >> 8), byte(len(b))}, b...) }

// proofCases lists calls whose answers come from published vectors or from the
// definitions in proofs_model_test.go.
func proofCases(t *testing.T) (list []proof) {
	r := rand.New(rand.NewSource(77))
	random := func(n int) []byte { b := make([]byte, n); r.Read(b); return b }
	below := func(n *big.Int) *big.Int { return new(big.Int).Rand(r, n) }
	wide := func(n *big.Int) []byte { return n.FillBytes(make([]byte, 32)) }
	flip := func(b []byte, at int) []byte { b = bytes.Clone(b); b[at] ^= 1; return b }
	add := func(p proof) { list = append(list, p) }

	// Curve operations. A nil answer is a trap.
	curve := func(op string, g int, a, b []byte, want []byte) {
		t.Helper()
		p := proof{args: [][]byte{word(uint64(g)), blob(a), blob(b)}}
		chunks, kind := uint64(len(b)/groups[g].size/2/groups[g].deg), "byte[]"
		full := ""
		switch op {
		case "add":
			p.sig, full = "add(uint64,byte[],byte[])byte[]", "CurveAdd(%s, a, b)"
		case "mul":
			p.sig, full = "mul(uint64,byte[],byte[])byte[]", "CurveScalarMul(%s, a, b)"
		case "map":
			p.sig, full, p.args = "mapped(uint64,byte[])byte[]", "CurveMapTo(%s, a)", p.args[:2]
		case "inside":
			p.sig, full, p.args, kind = "inside(uint64,byte[])bool", "CurveSubgroupCheck(%s, a)", p.args[:2], "bool"
		case "msm":
			p.sig, full = "msm(uint64,uint64,byte[],byte[])byte[]", "CurveMultiScalarMul(%s, a, b)"
			p.units = []uint64{3600, 7200, 6500, 14850}[g] + []uint64{90, 270, 95, 485}[g]*uint64(len(b)/32+1) + 200
		case "pair":
			p.sig, full, kind = "pair(uint64,uint64,byte[],byte[])bool", "CurvePairingCheck(%s, a, b)", "bool"
			// The node counts the second operand in points of the first group.
			p.units = 8200 + 7400*(chunks+1)
			if g > 1 {
				p.units = 13200 + 10000*(chunks+1)
			}
		}
		if p.units > 0 {
			// PuyaPy gains 3 units less from each call for budget. This amount takes
			// the same number of calls in both forms, up to about 190 calls.
			p.units = 640 + (p.units/679+1)*679 - 100
			p.args = append([][]byte{word(p.units)}, p.args...)
		}
		p.site = fmt.Sprintf(full, groupNames[g])
		if kind == "bool" && want != nil {
			p.want = ret(t, "bool", want[0] == 1)
		} else if want != nil {
			p.want = ret(t, "string", string(want))
		}
		add(p)
	}
	yes, no := []byte{1}, []byte{0}
	truth := map[bool][]byte{true: yes, false: no}

	var vectors []struct{ Name, Op, Group, A, B, Want string }
	raw, e := os.ReadFile(filepath.Join(os.Getenv("GOAVM_ROOT"), "m1/testdata/vectors.json"))
	check(t, e)
	check(t, json.Unmarshal(raw, &vectors))
	base := make([]spot, 4)
	for _, v := range vectors {
		a, b := unhex(v.A), unhex(v.B)
		if v.Op == "recover" {
			p := proof{sig: "recover(byte[],uint64,byte[],byte[])(byte[],byte[])", site: "RecoverECDSA(Secp256k1, digest, id, r, s)",
				args: [][]byte{blob(a[:32]), word(uint64(a[32] - 27)), blob(b[:32]), blob(b[32:])}}
			if v.Want != "trap" {
				key := recovered(a[:32], int(a[32]-27), new(big.Int).SetBytes(b[:32]), new(big.Int).SetBytes(b[32:]))
				h := sha3.NewLegacyKeccak256()
				h.Write(k1.wire(key))
				if !bytes.Equal(h.Sum(nil)[12:], unhex(v.Want)) {
					t.Fatal("the model recovers another key")
				}
				p.want = ret(t, "(string,string)", []any{string(k1.wire(key)[:32]), string(k1.wire(key)[32:])})
			}
			add(p)
			continue
		}
		g := map[string]int{"BN254g1": 0, "BN254g2": 1, "BLS12_381g1": 2, "BLS12_381g2": 3}[v.Group]
		var want []byte
		switch {
		case v.Want == "trap":
		case v.Op == "pair":
			want = []byte{v.Want[0] - '0'}
			curve("pair", g^1, b, a, want) // the same pairs from the other side
		default:
			want = unhex(v.Want)
		}
		curve(v.Op, g, a, b, want)
		if v.Op == "mul" && want != nil && !bytes.Equal(groups[g].wire(groups[g].multiple(groups[g].point(a), new(big.Int).SetBytes(b))), want) {
			t.Fatal("the model multiplies differently", v.Name)
		}
		if strings.Contains(v.Name, "(1*g") {
			base[g] = groups[g].point(a)
		}
		if v.Name == "two_point_match_2" {
			base[0], base[1] = &[2]el{small(1, 0), small(2, 0)}, groups[1].point(b[:128])
		}
	}

	for g, c := range groups {
		if base[g] == nil || c.multiple(base[g], c.r) != nil {
			t.Fatal("wrong generator", g)
		}
		size := len(c.wire(nil))
		some := func() spot { return c.multiple(base[g], below(c.r)) }
		stray := c.stray(1 + int64(g))
		outside := c.multiple(stray, c.r) != nil
		if outside != (g > 0) {
			t.Fatal("the first group of BN254 is the whole curve, the others are not")
		}
		p, q := some(), some()
		wp, wq, inf := c.wire(p), c.wire(q), make([]byte, size)
		minus := &[2]el{p[0], c.minus(small(0, 0), p[1])}
		big1 := c.wire(p) // the same point with a number that is not reduced
		if n := new(big.Int).Add(new(big.Int).SetBytes(big1[:c.size]), c.p); n.BitLen() <= 8*c.size {
			n.FillBytes(big1[:c.size])
		} else {
			big1 = bytes.Repeat([]byte{255}, size)
		}
		curve("add", g, wp, wq, c.wire(c.sum(p, q)))
		curve("add", g, wp, wp, c.wire(c.sum(p, p)))
		curve("add", g, wp, c.wire(minus), inf)
		curve("add", g, inf, wq, wq)
		curve("add", g, c.wire(stray), wq, c.wire(c.sum(stray, q))) // no subgroup needed
		for _, bad := range [][]byte{nil, wp[1:], append(bytes.Clone(wp), 0), big1, flip(wp, size-1), flip(inf, size-1)} {
			curve("add", g, bad, wq, nil)
			curve("add", g, wq, bad, nil)
			curve("mul", g, bad, []byte{1}, nil)
			curve("inside", g, bad, nil, nil)
			if len(bad) > 0 {
				curve("pair", g, slicesOf(wp, bad)[:size+len(bad)], make([]byte, 2*len(groups[g^1].wire(nil))), nil)
			}
			curve("msm", g, bad, wide(big.NewInt(1)), nil)
		}
		// Scalars have up to 32 bytes and need not be reduced.
		for _, s := range [][]byte{nil, {0}, {7}, {0, 0, 3}, random(31), random(32), wide(c.r), wide(new(big.Int).Add(c.r, big.NewInt(1))), bytes.Repeat([]byte{255}, 32)} {
			curve("mul", g, wp, s, c.wire(c.multiple(p, new(big.Int).SetBytes(s))))
		}
		curve("mul", g, inf, random(32), inf)
		curve("mul", g, c.wire(stray), []byte{9}, c.wire(c.multiple(stray, big.NewInt(9))))
		curve("mul", g, wp, make([]byte, 33), nil)
		// A sum with a point outside the subgroup is right for short scalars.
		short := new(big.Int).Lsh(big.NewInt(3), 100)
		curve("msm", g, c.wire(stray), wide(short), c.wire(c.multiple(stray, short)))
		curve("msm", g, slicesOf(c.wire(stray), wp, wq), slicesOf(wide(short), wide(short), wide(short)),
			c.wire(c.multiple(c.sum(stray, c.sum(p, q)), short)))
		// The subgroup.
		curve("inside", g, inf, nil, yes)
		curve("inside", g, wp, nil, yes)
		curve("inside", g, c.wire(stray), nil, truth[!outside])
		// Sums.
		for _, n := range []int{1, 2, 5} {
			var points, scalars []byte
			var total spot
			for range n {
				at, by := some(), below(c.r)
				points, scalars, total = append(points, c.wire(at)...), append(scalars, wide(by)...), c.sum(total, c.multiple(at, by))
			}
			curve("msm", g, points, scalars, c.wire(total))
		}
		curve("msm", g, slicesOf(wp, wp), slicesOf(wide(big.NewInt(2)), wide(new(big.Int).Sub(c.r, big.NewInt(2)))), inf)
		curve("msm", g, nil, nil, nil)
		curve("msm", g, wp, nil, nil)
		curve("msm", g, wp, []byte{1}, nil)
		curve("msm", g, wp, make([]byte, 64), nil)
		curve("msm", g, slicesOf(wp, wq), make([]byte, 32), nil)
		// Pairings: e(a*P, Q) * e(-P, a*Q) = 1, and nothing else does.
		o := groups[g^1]
		a, far := below(c.r), o.multiple(base[g^1], below(c.r))
		left := slicesOf(c.wire(c.multiple(p, a)), c.wire(minus))
		curve("pair", g, left, slicesOf(o.wire(far), o.wire(o.multiple(far, a))), yes)
		curve("pair", g, left, slicesOf(o.wire(far), o.wire(o.multiple(far, new(big.Int).Add(a, big.NewInt(1))))), no)
		curve("pair", g, inf, o.wire(far), yes)
		curve("pair", g, wp, o.wire(far), no)
		curve("pair", g, nil, nil, nil)
		curve("pair", g, wp, nil, nil)
		curve("pair", g, slicesOf(wp, wp), o.wire(far), nil)
		curve("pair", g, o.wire(far), wp, nil)
		if outside {
			curve("pair", g, c.wire(stray), o.wire(far), nil)
			curve("pair", g^1, o.wire(far), c.wire(stray), nil)
		}
	}
	// Maps. The first group takes a number of any length below the modulus.
	for g, c := range groups {
		if g < 2 {
			for i := range 6 {
				u := el{below(c.p), new(big.Int)}
				if g == 1 {
					u[1] = below(c.p)
				}
				if i == 0 {
					u = small(0, 0)
				}
				curve("map", g, c.wire(&[2]el{u, u})[:32*c.deg], nil, c.wire(svdw(c, u)))
			}
			if g == 0 {
				curve("map", g, nil, nil, c.wire(svdw(c, small(0, 0))))
				curve("map", g, []byte{5}, nil, c.wire(svdw(c, small(5, 0))))
				curve("map", g, append([]byte{0, 0}, wide(big.NewInt(5))...), nil, c.wire(svdw(c, small(5, 0))))
			}
		}
		over := bytes.Repeat(c.p.FillBytes(make([]byte, c.size)), c.deg)
		curve("map", g, over, nil, nil)
		if c.deg == 2 {
			curve("map", g, nil, nil, nil)
			curve("map", g, make([]byte, c.size), nil, nil)
			curve("map", g, make([]byte, 2*c.size+1), nil, nil)
		}
	}

	// Key recovery and compressed keys.
	recover := func(digest []byte, id uint64, r, s []byte, key spot) {
		p := proof{sig: "recover(byte[],uint64,byte[],byte[])(byte[],byte[])", site: "RecoverECDSA(Secp256k1, digest, id, r, s)",
			args: [][]byte{blob(digest), word(id), blob(r), blob(s)}}
		if key != nil {
			b := k1.wire(key)
			p.want = ret(t, "(string,string)", []any{string(b[:32]), string(b[32:])})
		}
		add(p)
	}
	for range 4 {
		secret, nonce, digest := below(k1.r), below(k1.r), random(32)
		key, at := k1.multiple(k1Base, secret), k1.multiple(k1Base, nonce)
		x := new(big.Int).Mod(at[0][0], k1.r)
		s := new(big.Int).Mul(x, secret)
		s.Add(s, new(big.Int).SetBytes(digest)).Mul(s, new(big.Int).ModInverse(nonce, k1.r)).Mod(s, k1.r)
		id := int(at[1][0].Bit(0))
		if !bytes.Equal(k1.wire(recovered(digest, id, x, s)), k1.wire(key)) {
			t.Fatal("the model does not find the key")
		}
		recover(digest, uint64(id), wide(x), wide(s), key)
		recover(digest, uint64(id^1), wide(x), wide(s), recovered(digest, id^1, x, s))
		recover(digest, uint64(id^1), wide(x), wide(new(big.Int).Sub(k1.r, s)), key) // the other form of s
		recover(flip(digest, 3), uint64(id), wide(x), wide(s), recovered(flip(digest, 3), id, x, s))
		recover(digest, uint64(id)+4, wide(x), wide(s), nil)
		recover(digest, 1<<63, wide(x), wide(s), nil)
		recover(digest[1:], uint64(id), wide(x), wide(s), nil)
		recover(append(digest, 0), uint64(id), wide(x), wide(s), nil)
		recover(digest, uint64(id), wide(x)[1:], wide(s), nil)
		recover(digest, uint64(id), wide(x), append(wide(s), 0), nil)
		recover(digest, uint64(id), make([]byte, 32), wide(s), nil)
		recover(digest, uint64(id), wide(x), make([]byte, 32), nil)
		recover(digest, uint64(id), wide(k1.r), wide(s), nil)
		recover(digest, uint64(id)+2, wide(x), wide(s), nil) // x plus the order is no number of the field
		// Only the joint length counts.
		recover(digest, uint64(id), append(wide(x), wide(s)[0]), wide(s)[1:], key)
	}
	// Numbers 2 and 3 mean that x is at least the order, which only a search finds.
	for x := new(big.Int).Set(k1.r); ; x.Add(x, big.NewInt(1)) {
		if _, ok := k1.root(k1.curve(el{x, new(big.Int)})); ok && x.Cmp(k1.r) > 0 {
			low, s, digest := new(big.Int).Sub(x, k1.r), below(k1.r), random(32)
			for _, id := range []int{2, 3} {
				recover(digest, uint64(id), wide(low), wide(s), recovered(digest, id, low, s))
			}
			break
		}
	}
	open := func(curve uint64, key []byte, x, y *big.Int) {
		p := proof{sig: "decompress(uint64,byte[])(byte[],byte[])", args: [][]byte{word(curve), blob(key)},
			site: []string{"DecompressECDSA(Secp256k1, key)", "DecompressECDSA(Secp256r1, key)"}[curve]}
		if x != nil {
			p.want = ret(t, "(string,string)", []any{string(wide(x)), string(wide(y))})
		}
		add(p)
	}
	for i := range 4 {
		p := k1.multiple(k1Base, below(k1.r))
		x, y := elliptic.P256().ScalarBaseMult(random(32))
		for curve, at := range [][2]*big.Int{{p[0][0], p[1][0]}, {x, y}} {
			prime := []*big.Int{k1.p, elliptic.P256().Params().P}[curve]
			key := append([]byte{2 + byte(at[1].Bit(0))}, wide(at[0])...)
			open(uint64(curve), key, at[0], at[1])
			open(uint64(curve), flip(key, 0), at[0], new(big.Int).Sub(prime, at[1]))
			if i > 0 {
				continue
			}
			for _, bad := range [][]byte{nil, key[1:], key[:32], append(bytes.Clone(key), 0), append([]byte{4}, key[1:]...), append([]byte{0}, key[1:]...),
				append([]byte{2}, wide(prime)...), append([]byte{4}, slicesOf(wide(at[0]), wide(at[1]))...)} {
				open(uint64(curve), bad, nil, nil)
			}
			for n := bytes.Clone(key); ; n[32]++ { // the next number that is no coordinate
				on := false
				if curve == 1 {
					x, _ := elliptic.UnmarshalCompressed(elliptic.P256(), n)
					on = x != nil
				} else {
					_, on = k1.root(k1.curve(el{new(big.Int).SetBytes(n[1:]), new(big.Int)}))
				}
				if !on {
					open(uint64(curve), n, nil, nil)
					break
				}
			}
		}
	}

	// The three examples of draft-irtf-cfrg-vrf-03, appendix A.4, in part.
	vrf := func(data, pi, key, want []byte, ok bool) {
		p := proof{sig: "vrf(byte[],byte[],byte[])(byte[],bool)", args: [][]byte{blob(data), blob(pi), blob(key)}, site: "VerifyVRF(VrfAlgorand, data, proof, key)"}
		if want != nil {
			p.want = ret(t, "(string,bool)", []any{string(want), ok})
		}
		add(p)
	}
	for _, v := range [][4]string{
		{"", "d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a",
			"b6b4699f87d56126c9117a7da55bd0085246f4c56dbc95d20172612e9d38e8d7ca65e573a126ed88d4e30a46f80a666854d675cf3ba81de0de043c3774f061560f55edc256a787afe701677c0f602900",
			"5b49b554d05c0cd5a5325376b3387de59d924fd1e13ded44648ab33c21349a603f25b84ec5ed887995b33da5e3bfcb87cd2f64521c4c62cf825cffabbe5d31cc"},
		{"72", "3d4017c3e843895a92b70aa74d1b7ebc9c982ccf2ec4968cc0cd55f12af4660c",
			"ae5b66bdf04b4c010bfe32b2fc126ead2107b697634f6f7337b9bff8785ee111200095ece87dde4dbe87343f6df3b107d91798c8a7eb1245d3bb9c5aafb093358c13e6ae1111a55717e895fd15f99f07",
			"94f4487e1b2fec954309ef1289ecb2e15043a2461ecc7b2ae7d4470607ef82eb1cfa97d84991fe4a7bfdfd715606bc27e2967a6c557cfb5875879b671740b7d8"},
	} {
		data, key, pi, beta := unhex(v[0]), unhex(v[1]), unhex(v[2]), unhex(v[3])
		none := make([]byte, 64)
		vrf(data, pi, key, beta, true)
		vrf(append(bytes.Clone(data), 0), pi, key, none, false)
		for _, at := range []int{0, 33, 50, 79} {
			vrf(data, flip(pi, at), key, none, false)
		}
		vrf(data, pi, flip(key, 1), none, false)
		vrf(data, make([]byte, 80), make([]byte, 32), none, false)
		vrf(data, pi[1:], key, nil, false)
		vrf(data, append(bytes.Clone(pi), 0), key, nil, false)
		vrf(data, pi, key[1:], nil, false)
		vrf(data, pi, append(bytes.Clone(key), 0), nil, false)
		vrf(data, key, pi, nil, false)
	}

	// The node's library signs and the model judges.
	signer, e := crypto.GenerateFalcon1024Signer(crypto.FalconSeed{7})
	check(t, e)
	key := signer.PublicKey[:]
	falcon := func(data, sig, key []byte) {
		p := proof{sig: "falcon(byte[],byte[])bool", args: [][]byte{blob(data), blob(sig)}, key: key, site: "VerifyFalcon(FalconDet1024, data, sig, Extract(key, 2, len(key)-2))"}
		if len(key) == 1793 {
			p.want = ret(t, "bool", falconOK(10, key, sig, data))
		}
		add(p)
	}
	for i, data := range [][]byte{nil, []byte("message"), random(400)} {
		sig, e := signer.SignBytes(data)
		check(t, e)
		if !falconOK(10, key, sig, data) || falconOK(10, key, sig, append(data, 1)) {
			t.Fatal("the model judges differently")
		}
		falcon(data, sig, key)
		falcon(append(bytes.Clone(data), 1), sig, key)
		for _, at := range []int{0, 1, 2, 500, len(sig) - 1} {
			falcon(data, flip(sig, at), key)
		}
		if i == 0 {
			for _, bad := range [][]byte{nil, sig[:1], sig[:len(sig)-1], append(bytes.Clone(sig), 0), make([]byte, len(sig))} {
				falcon(data, bad, key)
			}
			falcon(data, sig, flip(key, 0))
			falcon(data, sig, flip(key, 900))
			falcon(data, sig, key[1:])
			falcon(data, sig, append(bytes.Clone(key), 0))
			falcon(data, sig, key[:897])
		}
	}

	// Hashes over field elements.
	for curve, order := range []*big.Int{bnOrder, blsOrder} {
		for _, h := range []struct {
			sig, site string
			of        func([]byte) []byte
		}{
			{"mimc(uint64,byte[])byte[]", []string{"MiMC(BN254Mp110, data)", "MiMC(BLS12_381Mp111, data)"}[curve],
				func(b []byte) []byte { return mimcOf(order, 110+curve, b) }},
			{"poseidon(uint64,byte[])byte[]", []string{"Poseidon2(BN254t2, data)", "Poseidon2(BLS12_381t2, data)"}[curve],
				func(b []byte) []byte {
					return poseidonOf(order, []string{"Poseidon2-BN254", "Poseidon2-BLS12_381"}[curve]+"[t=2,rF=6,rP=50,d=5]", b)
				}},
		} {
			most := wide(new(big.Int).Sub(order, big.NewInt(1)))
			for _, data := range [][]byte{make([]byte, 32), most, wide(below(order)), slicesOf(most, wide(below(order))), bytes.Repeat(wide(below(order)), 9),
				nil, make([]byte, 31), make([]byte, 33), wide(order), slicesOf(most, wide(order)), bytes.Repeat([]byte{255}, 32)} {
				p := proof{sig: h.sig, site: h.site, args: [][]byte{word(uint64(curve)), blob(data)}}
				good := len(data) > 0 && len(data)%32 == 0
				for i := 0; good && i < len(data); i += 32 {
					good = new(big.Int).SetBytes(data[i:i+32]).Cmp(order) < 0
				}
				if good {
					p.want = ret(t, "string", string(h.of(data)))
				}
				add(p)
			}
		}
	}
	return list
}

// group makes the transactions of a case.
func (w *world) proving(p proof) []tx.Transaction {
	a := w.app(1, method(p.sig), p.args...)
	if p.units > 0 {
		a.Fee.Raw = 1000 * (p.units/682 + 3)
		return []tx.Transaction{a}
	}
	group := w.pooled(a, 16)
	if p.key != nil {
		group[1] = w.app(2, method("carry(byte[])void"), blob(p.key))
	}
	return group
}

func TestM1Proofs(t *testing.T) {
	fixture(t, "proofs", func(w *world, c *compiled) {
		create := w.create(0, 0, 0, 0, "")
		create.ExtraProgramPages = 1
		w.ends(c, "approve", "", create)
		w.must("fund", w.pay(0, 1_000_000))
		traps := 0
		list := proofCases(t)
		for i, p := range list {
			if p.want == "" {
				w.ends(c, "trap", p.site, w.proving(p)...)
				traps++
				continue
			}
			r := w.ends(c, "approve", "", w.proving(p)...)
			if got := logs(r)[0]; got != p.want {
				t.Fatalf("case %d, %s: %x, want %x", i, p.site, got, p.want)
			}
		}
		// Outside the subgroup the node multiplies wrongly by long scalars, as the
		// specification says.
		for g, c := range groups[1:] {
			at, long := c.stray(2), new(big.Int).Lsh(big.NewInt(1), 200)
			p := proof{sig: "mul(uint64,byte[],byte[])byte[]", args: [][]byte{word(uint64(g + 1)), blob(c.wire(at)), blob(long.Bytes())}}
			if r := w.ends(built(t, "proofs"), "approve", "", w.proving(p)...); logs(r)[0] == ret(t, "string", string(c.wire(c.multiple(at, long)))) {
				t.Fatal("the node now multiplies points outside the subgroup, change the specification")
			}
		}
		// A clear program may use them too.
		for _, action := range []tx.OnCompletion{tx.OptInOC, tx.ClearStateOC} {
			a := w.app(1, "")
			a.OnCompletion = action
			w.ends(c, "approve", "", a)
		}
		if _, still := w.account(w.addrs[1]).AppLocalStates[w.id]; still {
			t.Fatal("not cleared")
		}
		t.Logf("proofs: %d cases, %d of them traps", len(list), traps)
	})
}

// The same calls against the PuyaPy form of the contract. PuyaPy 5.8.1 does not
// know Poseidon2, so those calls run against a contract of a later version.
func TestM1PuyaProofs(t *testing.T) { againstPuya(t, "proofs", "Proofs", poseidonCases(t, false)) }

func TestM1PuyaPoseidon(t *testing.T) {
	dir := os.Getenv("M1_PUYA")
	if _, e := os.Stat(filepath.Join(dir, "Poseidon.approval.bin")); dir == "" || e != nil {
		t.Skip("m1/run.sh found no PuyaPy 5.10.1")
	}
	againstPuya(t, "proofs", "Poseidon", poseidonCases(t, true))
}

// poseidonCases returns the calls of Poseidon2 or all others.
func poseidonCases(t *testing.T, on bool) []proof {
	return slices.DeleteFunc(proofCases(t), func(p proof) bool { return strings.HasPrefix(p.sig, "poseidon") != on })
}

func againstPuya(t *testing.T, name, class string, list []proof) {
	dir := os.Getenv("M1_PUYA")
	if dir == "" {
		t.Skip("m1/run.sh found no PuyaPy")
	}
	load := func(name string) []byte { b, e := os.ReadFile(filepath.Join(dir, name)); check(t, e); return b }
	label, original := "puya-"+strings.ToLower(class), pair{load(class + ".approval.bin"), load(class + ".clear.bin")}
	try := func(w *world, list []proof) {
		create := w.create(0, 0, 0, 0, "")
		create.ExtraProgramPages = 1
		w.must("create", create)
		w.must("fund", w.pay(0, 1_000_000))
		for _, p := range list {
			if r := w.run(p.site, w.proving(p)...); (r.FailureMessage == "") != (p.want != "") {
				t.Fatalf("%s %s: %s", w.arm, p.site, r.FailureMessage)
			} else if p.want != "" {
				sameLogs(t, r, p.want)
			}
		}
	}
	// So many calls for budget that the two forms need different numbers of
	// them. Such a call has to give the right answer, which TestM1Proofs asks of
	// TealGo, but the records differ.
	costly := func(p proof) bool { return p.units >= 100_000 }
	if slices.ContainsFunc(list, costly) {
		w := open(t, "PuyaPy", original)
		defer w.l.Close()
		try(w, slices.DeleteFunc(slices.Clone(list), func(p proof) bool { return !costly(p) }))
		t.Logf("%s-costly: %d groups, same answers with another number of calls for budget", label, len(w.records)-2)
		list = slices.DeleteFunc(slices.Clone(list), costly)
	}
	runs := both(t, label, original, built(t, name), func(w *world) { try(w, list) }, func(a record) string { return a.Name })
	peak := [2]int{}
	for i := range runs {
		for _, step := range runs[i].Steps {
			peak[i] = max(peak[i], step.Cost)
		}
	}
	t.Logf("%s: %d groups, bytes %v vs %v, peak cost %v", label, len(runs[0].Steps), runs[0].Sizes, runs[1].Sizes, peak)
	save(t, "M1-"+label, runs)
}

// The holder of a Falcon-512 key pays from a contract account. The signature is
// made for the finished transaction.
func TestM1Quantum(t *testing.T) {
	signer(t, "quantum", func(w *world, c *compiled) {
		keys := func(seed byte) (key []byte, sign func([]byte) []byte) {
			k, e := crypto.GenerateFalcon512Signer(crypto.FalconSeed{seed})
			check(t, e)
			return k.PublicKey[:], func(data []byte) []byte { s, e := k.SignBytes(data); check(t, e); return s }
		}
		key, sign := keys(5)
		_, foreign := keys(6)
		otherKey, _ := keys(6)
		try := func(site string, args func(id []byte) [][]byte) {
			t.Helper()
			pay := w.pay(1, 1000)
			pay.Sender, pay.Receiver = basics.Address{}, w.addrs[2]
			pay.Lease[0] = byte(len(w.records))
			// The second transaction adds room for the arguments.
			room := w.pay(1, 1)
			room.Receiver = w.addrs[2]
			w.spend(c, site, attempt{txn: pay, late: func(a tx.Transaction) [][]byte { id := a.ID(); return args(id[:]) }}, attempt{txn: room, plain: true})
		}
		var last []byte
		try("", func(id []byte) [][]byte {
			last = sign(id)
			if !falconOK(9, key, last, id) || falconOK(9, key, last, id[1:]) || falconOK(9, otherKey, last, id) {
				t.Fatal("the model judges differently")
			}
			return [][]byte{last, key}
		})
		try(rejects, func([]byte) [][]byte { return [][]byte{last, key} }) // of another transaction
		try(rejects, func(id []byte) [][]byte { return [][]byte{foreign(id), key} })
		try(rejects, func(id []byte) [][]byte { return [][]byte{append(sign(id), 0), key} })
		try(rejects, func(id []byte) [][]byte { return [][]byte{nil, key} })
		try("key", func(id []byte) [][]byte { return [][]byte{foreign(id), otherKey} })
		try("key", func(id []byte) [][]byte { return [][]byte{sign(id), key[1:]} })
		try("func Approve(sig, key bytes) bool", func(id []byte) [][]byte { return [][]byte{sign(id)} })
	})
}

// A key of a wrong width traps, a signature of a wrong width is only false.
func TestM1Falcon512(t *testing.T) {
	fixture(t, "falcon512", func(w *world, c *compiled) {
		w.ends(c, "approve", "", w.create(0, 0, 0, 0, ""))
		signer, e := crypto.GenerateFalcon512Signer(crypto.FalconSeed{7})
		check(t, e)
		large, e := crypto.GenerateFalcon1024Signer(crypto.FalconSeed{7})
		check(t, e)
		key, data := signer.PublicKey[:], []byte("message")
		sig, e := signer.SignBytes(data)
		check(t, e)
		foreign, e := large.SignBytes(data)
		check(t, e)
		try := func(data, sig, key []byte) string {
			t.Helper()
			call := w.pooled(w.app(1, method("verify(byte[],byte[],byte[])bool"), blob(data), blob(sig), blob(key)), 4)
			if len(key) != 897 {
				w.ends(c, "trap", "VerifyFalcon(FalconDet512, data, sig, key)", call...)
				return "trap"
			}
			want := falconOK(9, key, sig, data)
			sameLogs(t, w.ends(c, "approve", "", call...), ret(t, "bool", want))
			return fmt.Sprint(want)
		}
		changed := func(b []byte, at int) []byte { b = bytes.Clone(b); b[at] ^= 1; return b }
		longer := func(b []byte, n int) []byte { return append(bytes.Clone(b), make([]byte, n)...) }
		for i, x := range []struct {
			data, sig, key []byte
			want           string
		}{
			{data, sig, key, "true"},
			{data, sig, key[1:], "trap"},
			{data, sig, key[:896], "trap"},
			{data, sig, longer(key, 1), "trap"},
			{data, sig, nil, "trap"},
			{data, nil, large.PublicKey[:], "trap"},
			{data, nil, nil, "trap"},
			{data, sig, make([]byte, 897), "false"},
			{data, sig, large.PublicKey[:897], "false"},
			{data, sig, changed(key, 0), "false"},
			{data, sig, changed(key, 500), "false"},
			{data, nil, key, "false"},
			{data, sig[:1], key, "false"},
			{data, sig[1:], key, "false"},
			{data, sig[:len(sig)-1], key, "false"},
			{data, longer(sig, 1), key, "false"},
			{data, longer(sig, 1000-len(sig)), key, "false"},
			{data, make([]byte, len(sig)), key, "false"},
			{data, foreign[:1000], key, "false"},
			{data, changed(sig, 1), key, "false"},
			{data[1:], sig, key, "false"},
			{nil, nil, key, "false"},
		} {
			if got := try(x.data, x.sig, x.key); got != x.want {
				t.Errorf("case %d: %s, want %s", i, got, x.want)
			}
		}
	})
}
