module github.com/AlgoNode/tealgo

go 1.27.0

require (
	filippo.io/edwards25519 v1.1.1
	github.com/rogpeppe/go-internal v1.16.0
	golang.org/x/mod v0.27.0
)

// TealGo packages, which the go command cannot build.
ignore (
	./contracts
	./cryptolab/chaintree
	./cryptolab/commitment
	./x/exp/contingent
	./x/exp/fairshare
	./cryptolab/field31
	./cryptolab/hashchain
	./cryptolab/hashsig
	./cryptolab/hybrid
	./cryptolab/ivrf
	./cryptolab/kdf
	./cryptolab/lottery
	./x/exp/matching
	./cryptolab/merkle
	./x/exp/netting
	./cryptolab/polynomial
	./cryptolab/pqauth
	./x/exp/quota
	./cryptolab/reedsolomon
	./x/exp/reserves
	./x/exp/rewards
	./cryptolab/sampler
	./cryptolab/sortedset
	./cryptolab/transparency
	./x/beacon
	./x/claims
	./x/examples
	./x/ratelimit
	./x/rewards
	./x/upgrade
)
