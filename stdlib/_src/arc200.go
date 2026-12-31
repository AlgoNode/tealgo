// Package arc200 keeps the books of an ARC-200 token: balances, allowances and
// the supply, with the events of the standard. It decides nothing about who may
// mint or burn. The contract declares the methods, see docs/STDLIB.md.
//
// Every balance and allowance above zero is one box, whose minimum balance the
// application account pays. An entry that reaches zero is deleted. The box of a
// balance is named arc200_b and the owner, that of an allowance arc200_a and the
// SHA-512/256 hash of the owner and the spender. Boxes of the contract need other
// prefixes.
//
//tealgo:package
package arc200

// Token calls a token of another application.
type Token interface {
	Arc200_name() [32]byte
	Arc200_symbol() [8]byte
	Arc200_decimals() uint8
	Arc200_totalSupply() uint256
	Arc200_balanceOf(owner address) uint256
	Arc200_transfer(to address, value uint256) bool
	Arc200_transferFrom(from address, to address, value uint256) bool
	Arc200_approve(spender address, value uint256) bool
	Arc200_allowance(owner address, spender address) uint256
}

type arc200_Transfer struct {
	from  address
	to    address
	value uint256
}

type arc200_Approval struct {
	owner   address
	spender address
	value   uint256
}

var (
	ErrBalance   = errors.New("balance too low")
	ErrAllowance = errors.New("allowance too low")
	ErrSupply    = errors.New("supply above uint256")
	ErrReceiver  = errors.Logged("Receiver", "only Burn sends to the zero address")
)

var (
	supply     = Global[bytes]("arc200_s") // Encode of a uint256
	balances   = BoxMap[address, uint256]("arc200_b")
	allowances = BoxMap[[32]byte, uint256]("arc200_a") // by pair
)

// pair is the key of an allowance. Two addresses and a prefix are too long for a name.
func pair(owner, spender address) [32]byte {
	return Decode[[32]byte](Hash(sha512_256, AddressBytes(owner)+AddressBytes(spender)))
}

// none is smaller than a plain 0, which puts 32 zero bytes into the program.
func none() uint256 { return Narrow[uint256](Big(0)) }

func TotalSupply() uint256            { return Decode[uint256](supply.GetOr(ZeroBytes(32))) }
func BalanceOf(owner address) uint256 { return balances.GetOr(owner, none()) }
func Allowance(owner, spender address) uint256 {
	return allowances.GetOr(pair(owner, spender), none())
}

func store(owner address, value biguint) {
	if value == Big(0) {
		_ = balances.Delete(owner)
	} else {
		balances.Set(owner, Narrow[uint256](value))
	}
}

func allow(owner, spender address, value biguint) {
	key := pair(owner, spender)
	if value == Big(0) {
		_ = allowances.Delete(key)
	} else {
		allowances.Set(key, Narrow[uint256](value))
	}
}

func debit(owner address, value uint256) {
	held := Big(BalanceOf(owner))
	Assert(held >= Big(value), ErrBalance)
	store(owner, held-Big(value))
}

// credit cannot pass uint256, because no balance is above the supply. A transfer
// to the zero address would log what Burn logs, but leave the supply as it is.
func credit(owner address, value uint256) {
	Assert(owner != Zero(), ErrReceiver)
	store(owner, Big(BalanceOf(owner))+Big(value))
}

// Move takes value from one balance to another. The caller must have decided
// that this is allowed. It fails for the zero address as receiver, see Burn.
func Move(from, to address, value uint256) {
	debit(from, value)
	credit(to, value)
	Emit(arc200_Transfer{from: from, to: to, value: value})
}

// Transfer moves tokens of the sender of the call.
func Transfer(to address, value uint256) bool {
	Move(txn.Sender, to, value)
	return true
}

// TransferFrom moves tokens of another account and lowers the allowance of the
// sender of the call, also one of the largest value.
func TransferFrom(from, to address, value uint256) bool {
	left := Big(Allowance(from, txn.Sender))
	Assert(left >= Big(value), ErrAllowance)
	allow(from, txn.Sender, left-Big(value))
	Move(from, to, value)
	return true
}

// Approve replaces the allowance. A spender who is quick can use the old one
// and the new one. Set it to zero first if that matters.
func Approve(spender address, value uint256) bool {
	allow(txn.Sender, spender, Big(value))
	Emit(arc200_Approval{owner: txn.Sender, spender: spender, value: value})
	return true
}

// Mint makes tokens. The contract must check who calls. It fails for the zero
// address.
func Mint(to address, value uint256) {
	total := Big(TotalSupply()) + Big(value)
	Assert(total <= BigBytes(BytesNot(ZeroBytes(32))), ErrSupply)
	supply.Set(Encode(Narrow[uint256](total)))
	credit(to, value)
	Emit(arc200_Transfer{from: Zero(), to: to, value: value})
}

// Burn destroys tokens and is the only way to do so. Its event names the zero
// address as receiver. The contract must check who calls.
func Burn(from address, value uint256) {
	debit(from, value)
	supply.Set(Encode(Narrow[uint256](Big(TotalSupply()) - Big(value))))
	Emit(arc200_Transfer{from: from, to: Zero(), value: value})
}
