//go:build goavm_m0

package logic

import (
	"bytes"
	"crypto/sha256"
	"crypto/sha3"
	"crypto/sha512"
	"fmt"
	"math/big"
	"math/rand"
	"regexp"
	"slices"
	"strings"
	"testing"

	tx "github.com/algorand/go-algorand/data/transactions"
)

// A source that builds for AVM 13 and 14 gives the same results on both.
// m1/run.sh runs this once for each version and compares the records.
func TestM1Limits(t *testing.T) {
	fixture(t, "limits", func(w *world, c *compiled) {
		create := w.create(0, 0, 0, 0, "")
		create.ExtraProgramPages = 1
		w.ends(c, "approve", "", create)
		rng := rand.New(rand.NewSource(81))
		some := func(n int) []byte { b := make([]byte, n); rng.Read(b); return b }
		text := func(b []byte) []byte { return encode(t, "string", string(b)) }
		pairs := [][2][]byte{{nil, nil}, {{0, 0, 5}, {5}}, {some(64), some(64)}, {some(65), {1}}, {{1}, some(65)}, {some(64), some(3)}, {some(20), some(40)}, {append([]byte{0}, some(64)...), {1}}, {some(33), nil}}
		math := method("math(uint64,byte[],byte[],bool)void")
		for op := range uint64(7) {
			for _, p := range pairs {
				for _, flag := range []byte{0, 128} {
					want, ok := largeModel(op, p[0], p[1], true)
					if op == 6 && ok {
						n := whole(p[0]).Cmp(whole(p[1]))
						want = []string{string(encode(t, "bool[6]", []any{n == 0, n != 0, n < 0, n <= 0, n > 0, n >= 0}))}
					}
					call := []tx.Transaction{w.app(1, math, word(op), text(p[0]), text(p[1]), []byte{flag}), w.app(2, math, word(1), text(nil), text(nil), []byte{0})}
					if !ok {
						w.ends(c, "trap", "", call...)
						continue
					}
					sameLogs(t, w.ends(c, "approve", "", call...), want...)
				}
			}
		}
		chain := method("chain(uint256[4],uint256)uint256")
		for range 20 {
			d := new(big.Int).Rand(rng, pow2(uint(200+rng.Intn(57))))
			var rows []any
			for range 4 {
				rows = append(rows, new(big.Int).Rand(rng, pow2(uint(200+rng.Intn(57)))))
			}
			sum, ok := rows[0].(*big.Int), true
			for _, row := range rows {
				sum = new(big.Int).Mul(sum, row.(*big.Int))
				sum.Quo(sum, d)
				ok = ok && sum.BitLen() <= 256
				sum.Add(sum, d)
				ok = ok && sum.BitLen() <= 256
			}
			call := []tx.Transaction{w.app(1, chain, encode(t, "uint256[4]", rows), d.FillBytes(make([]byte, 32))), w.app(2, math, word(1), text(nil), text(nil), []byte{0})}
			if ok {
				sameLogs(t, w.ends(c, "approve", "", call...), ret(t, "uint256", sum))
			} else {
				w.ends(c, "trap", "", call...)
			}
		}
		rename := method("rename(string[],uint64,string)string[]")
		for _, n := range []int{1, 2, 31, 34, 60} {
			var names []any
			for i := range n {
				names = append(names, strings.Repeat("n", i%4))
			}
			for _, at := range []int{0, n / 2, n - 1, n} {
				for _, name := range []string{"", "longer"} {
					call := []tx.Transaction{w.app(1, rename, encode(t, "string[]", names), word(uint64(at)), text([]byte(name)))}
					for range 9 { // idle calls lend budget
						call = append(call, w.app(2, math, word(1), text(nil), text(nil), []byte{0}))
					}
					if at == n {
						w.ends(c, "trap", "names[at]", call...)
						continue
					}
					want := slices.Clone(names)
					want[at] = name
					sameLogs(t, w.ends(c, "approve", "", call...), ret(t, "string[]", want))
				}
			}
		}
		for _, n := range []int{0, 32, 1000} {
			data := some(n)
			r := w.ends(c, "approve", "", w.app(1, method("digests(byte[])void"), text(data)), w.app(2, math, word(1), text(nil), text(nil), []byte{0}))
			a, b, d, e := sha256.Sum256(data), sha512.Sum512_256(data), sha3.Sum256(data), sha512.Sum512(data)
			if got := logs(r); len(got) != 5 || got[0] != string(a[:]) || got[2] != string(b[:]) || got[3] != string(d[:]) || got[4] != string(e[:]) {
				t.Fatalf("digests %x", got)
			}
		}
	})
}

// Long operands that a program only checks later. AVM 13 stops at them and AVM 14
// at the check, with the same end.
func TestM1Late(t *testing.T) {
	fixture(t, "late", func(w *world, c *compiled) {
		w.ends(c, "approve", "", w.create(0, 1, 0, 0, ""))
		rng := rand.New(rand.NewSource(82))
		some := func(zeros, n int) []byte { b := make([]byte, zeros+n); rng.Read(b[zeros:]); return b }
		pairs := [][2][]byte{{nil, nil}, {some(0, 8), some(0, 8)}, {some(8, 8), some(24, 8)}, {some(0, 64), some(0, 64)}, {some(0, 65), {1}}, {{1}, some(0, 65)},
			{some(60, 5), {1}}, {{1}, some(60, 5)}, {some(0, 32), some(0, 32)}, {some(0, 30), some(0, 34)}, {some(0, 33), some(0, 32)}, {some(0, 100), some(0, 9)},
			{some(110, 10), some(0, 9)}, {some(44, 20), some(52, 12)}, {some(44, 20), some(52, 11)}, {bytes.Repeat([]byte{255}, 64), {255}}}
		for op := range uint64(7) {
			for _, p := range pairs {
				a, b := whole(p[0]), whole(p[1])
				short := len(p[0]) <= 64 && len(p[1]) <= 64
				var want []string
				switch op {
				case 0, 4:
					want = []string{string(new(big.Int).Add(a, b).Bytes())}
				case 1:
					want = []string{string(new(big.Int).Mul(a, b).Bytes())}
				case 2:
					n := new(big.Int).Mul(a, b)
					n.Add(n, big.NewInt(7)).Add(n, a)
					short, want = short && n.BitLen() <= 512, []string{string(n.Bytes())}
				case 3:
					n := new(big.Int).Mul(a, b)
					if short = short && n.BitLen() <= 256; short {
						want = []string{string(n.FillBytes(make([]byte, 32)))}
					}
				default:
					n := new(big.Int).SetUint64(op)
					short, want = true, []string{string(n.Bytes()), string(new(big.Int).SetUint64(3 * op).Bytes()), string(n.FillBytes(make([]byte, 32))), "\x80"}
				}
				call := w.app(1, method("math(uint64,byte[],byte[])void"), word(op), encode(t, "string", string(p[0])), encode(t, "string", string(p[1])))
				if !short {
					w.ends(c, "trap", "", call)
					continue
				}
				sameLogs(t, w.ends(c, "approve", "", call), want...)
			}
		}
	})
}

// The node must take operands up to the limit of the table and no longer ones.
func TestM1OperandLimit(t *testing.T) {
	limited := 0
	w := open(t, "TealGo", pair{})
	defer w.l.Close()
	for _, line := range strings.Split(strings.TrimSpace(string(read(t, "GOAVM_ROOT", fmt.Sprintf("compiler/avm/v%d.tsv", version), ""))), "\n") {
		f := strings.Split(line, "\t")
		if f[0] != "op" || f[1] != "bsqrt" && !regexp.MustCompile(`^b[^a-z]`).MatchString(f[1]) {
			continue
		}
		long := strings.HasPrefix(f[4], "bigint")
		if long {
			limited++
		}
		for _, sizes := range [][2]int{{64, 64}, {65, 1}, {1, 65}} {
			a, b := sizes[0], sizes[1]
			body := fmt.Sprintf("#pragma typetrack false\nbyte 0x%s\n", strings.Repeat("ff", a))
			if strings.Contains(f[4], ",") {
				body += fmt.Sprintf("byte 0x%s01\n", strings.Repeat("00", b-1))
			} else if a == 1 {
				continue
			}
			call := w.app(1, "")
			call.ApplicationID = 0
			call.ApprovalProgram, call.ClearStateProgram = teal(t, version, body+f[1]+"\npop\nint 1"), teal(t, version, "int 1")
			r := w.run(f[1], call)
			if refused := strings.Contains(r.FailureMessage, "math attempted on large byte-array"); refused != (long && max(a, b) > 64) || !refused && r.FailureMessage != "" {
				t.Errorf("%s of %d and %d bytes: %q", f[1], a, b, r.FailureMessage)
			}
		}
	}
	if want := map[int]int{13: 12, 14: 0}[version]; limited != want {
		t.Errorf("%d instructions have a limit, want %d", limited, want)
	}
}
