// Package vanity looks for accounts whose address has a word in it.
package vanity

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/algorand/go-algorand-sdk/v2/types"
)

// The places of the word.
const (
	Start    = "start"
	Anywhere = "anywhere"
	End      = "end"
)

const (
	letters = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"
	size    = 58 // characters of an address
	// last has the letters that an address can end with: 58 characters have 290
	// bits, an address has 288, so the last two are zero.
	last = "AEIMQUY4"
)

// Search is a word and its place in the address.
type Search struct{ word, place string }

// New checks that there are such addresses.
func New(word, place string) (*Search, error) {
	switch {
	case word == "" || strings.Trim(word, letters) != "":
		return nil, errors.New("invalid KEYWORD. Allowed: uppercase letters A-Z and numbers 2-7")
	case len(word) > size:
		return nil, fmt.Errorf("an address has only %d characters", size)
	case (place == End || len(word) == size) && !strings.Contains(last, word[len(word)-1:]):
		return nil, fmt.Errorf("no address ends with %s: the last character is always one of %s", word[len(word)-1:], strings.Join(strings.Split(last, ""), ", "))
	}
	return &Search{word, place}, nil
}

func (s *Search) match(address string) bool {
	switch s.place {
	case Start:
		return strings.HasPrefix(address, s.word)
	case End:
		return strings.HasSuffix(address, s.word)
	}
	return strings.Contains(address, s.word)
}

// Chance is the share of addresses that match. For a word anywhere it takes the
// places as independent, which is right for all but words such as AAAA.
func (s *Search) Chance() float64 {
	n := len(s.word)
	inside := math.Pow(1.0/float64(len(letters)), float64(n))
	end := 0.0
	if strings.Contains(last, s.word[n-1:]) {
		end = inside * float64(len(letters)) / float64(len(last))
	}
	switch {
	case s.place == End || n == size:
		return end
	case s.place == Start:
		return inside
	}
	return -math.Expm1(float64(size-n)*math.Log1p(-inside) + math.Log1p(-end))
}

// Time is how long a search takes at a number of addresses per second, for a
// share of all searches such as 0.5. A search has no memory: this counts from
// now on, however long it has been running.
func (s *Search) Time(rate, share float64) time.Duration {
	seconds := math.Log1p(-share) / math.Log1p(-s.Chance()) / rate
	if !(seconds < math.MaxInt64/float64(time.Second)) {
		return math.MaxInt64 // 292 years
	}
	return time.Duration(seconds * float64(time.Second))
}

// Run looks for an account on a number of cores until it has one or the context
// ends. tried counts the addresses while it runs.
func (s *Search) Run(ctx context.Context, cores int, tried *atomic.Uint64) (ed25519.PrivateKey, error) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	found, failed := make(chan ed25519.PrivateKey, cores), make(chan error, cores)
	var all sync.WaitGroup
	for range cores {
		all.Go(func() {
			for ctx.Err() == nil {
				public, private, err := ed25519.GenerateKey(nil)
				if err != nil {
					failed <- err
					return
				}
				tried.Add(1)
				if s.match(types.Address(public).String()) {
					found <- private
					return
				}
			}
		})
	}
	defer all.Wait()
	defer stop()
	select {
	case private := <-found:
		return private, nil
	case err := <-failed:
		return nil, err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
