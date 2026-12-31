// Package ledger reads accounts and block headers. See docs/STDLIB.md.
//
//tealgo:package
package ledger

// Durations in seconds, for sums with global.LatestTimestamp.
const (
	Minute uint64 = 60
	Hour   uint64 = 3_600
	Day    uint64 = 86_400
	Week   uint64 = 604_800
	Year   uint64 = 31_536_000 // 365 days
)

var ErrApp = errors.New("no such application")

// Spendable is what an account can pay without closing: its Algos above the
// minimum balance, or zero.
func Spendable(who address) uint64 {
	has, least := Balance(who), MinBalance(who)
	return max(has, least) - least
}

// AccountOf is the account of an application, which must exist.
func AccountOf(id uint64) address {
	who, exists := AppParam(id, AppAddress)
	Assert(exists, ErrApp)
	return who
}

// HoldsAsset tells whether the account has opted in to the asset, also with a
// balance of zero. OptedIn is the same for applications.
func HoldsAsset(who address, id uint64) bool {
	_, joined := Holding(who, id, AssetBalance)
	return joined
}

// HeaderRound is the latest round whose header every transaction can read, the
// one before its first valid round. The sender chooses the first valid round, so
// this round can be up to 1,000 rounds old.
func HeaderRound() uint64 { return txn.FirstValid - 1 }

// FeeSink is the account that gets the fees of this network.
func FeeSink() address { return Block(HeaderRound(), BlkFeeSink) }

// The next three describe the block HeaderRound. Among the last rounds the
// sender can pick the one that suits. global.LatestTimestamp is the time of the
// latest block.

func BlockTime() uint64 { return Block(HeaderRound(), BlkTimestamp) }

// Proposer is the zero address if the header names nobody.
func Proposer() address { return Block(HeaderRound(), BlkProposer) }

// Bonus is what the network paid for the block besides the fees.
func Bonus() uint64 { return Block(HeaderRound(), BlkBonus) }
