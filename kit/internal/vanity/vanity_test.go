package vanity

import (
	"context"
	"crypto/ed25519"
	"errors"
	"math"
	"math/rand/v2"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/algorand/go-algorand-sdk/v2/types"
)

func TestNew(t *testing.T) {
	for _, c := range []struct{ word, place, want string }{
		{"", Start, "invalid KEYWORD"}, {"abc", Start, "invalid KEYWORD"}, {"A1", Start, "invalid KEYWORD"}, {"A B", Anywhere, "invalid KEYWORD"},
		{strings.Repeat("A", 59), Start, "only 58"}, {strings.Repeat("A", 57) + "B", Start, "no address ends with B"},
		{"AB", End, "no address ends with B"}, {"AB", Start, ""}, {"AB", Anywhere, ""}, {"BA", End, ""}, {"Z4", End, ""},
	} {
		_, err := New(c.word, c.place)
		if (err == nil) != (c.want == "") || err != nil && !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s at %s: %v", c.word, c.place, err)
		}
	}
}

// TestLast compares the letters that an address can end with to all endings.
func TestLast(t *testing.T) {
	seen := map[byte]bool{}
	for i := range 2000 {
		a := types.Address{byte(i), byte(i >> 8)}.String()
		seen[a[size-1]] = true
	}
	for i := range len(letters) {
		if c := letters[i]; seen[c] != strings.ContainsRune(last, rune(c)) {
			t.Errorf("%c: seen at the end %v", c, seen[c])
		}
	}
}

// TestChance counts matches among many addresses.
func TestChance(t *testing.T) {
	const n = 400_000
	searches := []*Search{{"A", Start}, {"BC", Start}, {"A", End}, {"BA", End}, {"B", Anywhere}, {"AE", Anywhere}, {"BB", Anywhere}, {"QRA", Anywhere}}
	hits := make([]int, len(searches))
	var a types.Address
	random := rand.NewChaCha8([32]byte{1})
	for range n {
		random.Read(a[:])
		text := a.String()
		for j, s := range searches {
			if s.match(text) {
				hits[j]++
			}
		}
	}
	for j, s := range searches {
		want := s.Chance() * n
		if d := math.Abs(float64(hits[j]) - want); d > 6*math.Sqrt(want)+want/20 {
			t.Errorf("%s at %s: %d of %d addresses, want about %.0f", s.word, s.place, hits[j], n, want)
		}
	}
}

func TestTime(t *testing.T) {
	s := &Search{"ABCD", Start} // one of 1,048,576
	if got := s.Time(1<<20, 0.5); got < 690*time.Millisecond || got > 696*time.Millisecond {
		t.Error(got)
	}
	if got := (&Search{strings.Repeat("A", 40), Start}).Time(1e6, 0.5); got != math.MaxInt64 {
		t.Error(got)
	}
}

func TestRun(t *testing.T) {
	for _, s := range []*Search{{"AB", Start}, {"A", End}, {"CAT", Anywhere}} {
		var tried atomic.Uint64
		private, err := s.Run(t.Context(), 2, &tried)
		if err != nil {
			t.Fatal(err)
		}
		address := types.Address(private.Public().(ed25519.PublicKey)).String()
		if !s.match(address) || !strings.Contains(address, s.word) || tried.Load() == 0 {
			t.Error(s, address, tried.Load())
		}
	}
	ctx, stop := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer stop()
	var tried atomic.Uint64
	if _, err := (&Search{"ABCDEFGHIJ", Start}).Run(ctx, 2, &tried); !errors.Is(err, context.DeadlineExceeded) || tried.Load() < 100 {
		t.Error(err, tried.Load())
	}
}
