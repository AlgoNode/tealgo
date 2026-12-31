// Package access knows who may do what: one owner, roles that the owner grants,
// and a pause. Every function that changes something checks the caller itself.
// See docs/STDLIB.md.
//
//tealgo:package
package access

// Role is a number that the contract names, from 1 on. Nobody can have role 0,
// which Go's iota gives to the first name.
type Role uint64

// Pauser may pause and resume, like the owner. It is the largest number, which no
// contract counts to.
const Pauser Role = 18_446_744_073_709_551_615

type holder struct {
	Role    Role
	Account address
}

var (
	owner  = Global[address]("owner")
	next   = Global[address]("next_owner")
	paused = Global[uint64]("paused")

	// Only true is ever stored. The application pays 0.0209 Algos for a box.
	holders = BoxMap[holder, bool]("role_")
)

var (
	ErrStarted = errors.Logged("Started", "there is an owner already")
	ErrOwner   = errors.Logged("Owner", "only the owner")
	ErrNext    = errors.Logged("Next", "only the next owner")
	ErrRole    = errors.Logged("Role", "the caller does not have the role")
	ErrNoRole  = errors.Logged("NoRole", "a role is a number from 1 on")
	ErrZero    = errors.Logged("Zero", "the zero address")
	ErrPaused  = errors.Logged("Paused", "the application is paused")
)

type OwnerOffered struct {
	owner address
	next  address
}

type OwnerChanged struct {
	previous address
	owner    address
}

type RoleGranted struct {
	role    uint64
	account address
}

type RoleRevoked struct {
	role    uint64
	account address
	sender  address
}

type PauseChanged struct {
	paused bool
	sender address
}

// Start names the first owner. It works once, so call it when the application is
// created. Later anybody could be faster.
func Start(first address) {
	Assert(!owner.Exists(), ErrStarted)
	Assert(first != Zero(), ErrZero)
	owner.Set(first)
	Emit(OwnerChanged{previous: Zero(), owner: first})
}

func Owner() address { return owner.Must() }

func OnlyOwner() { Assert(txn.Sender == owner.Must(), ErrOwner) }

// Offer names the next owner, who must accept. Until then the owner stays and
// can offer it to another account, or to nobody with the zero address.
func Offer(to address) {
	OnlyOwner()
	next.Set(to)
	Emit(OwnerOffered{owner: txn.Sender, next: to})
}

// Next is the account that can accept, or the zero address.
func Next() address { return next.GetOr(Zero()) }

// Accept makes the caller the owner, if it has the offer. Roles stay.
func Accept() {
	to := Next()
	Assert(to != Zero() && txn.Sender == to, ErrNext)
	previous := owner.Must()
	owner.Set(to)
	next.Delete()
	Emit(OwnerChanged{previous: previous, owner: to})
}

func Has(role Role, who address) bool { return holders.Exists(holder{Role: role, Account: who}) }

// Only fails unless the caller has the role. The owner has none by itself.
func Only(role Role) { Assert(Has(role, txn.Sender), ErrRole) }

// Grant and Revoke are for the owner. Doing it twice changes nothing.
func Grant(role Role, who address) {
	OnlyOwner()
	Assert(role != 0, ErrNoRole)
	Assert(who != Zero(), ErrZero)
	if !Has(role, who) {
		holders[holder{Role: role, Account: who}] = true
		Emit(RoleGranted{role: uint64(role), account: who})
	}
}

func remove(role Role, who address) {
	if Has(role, who) {
		delete(holders, holder{Role: role, Account: who})
		Emit(RoleRevoked{role: uint64(role), account: who, sender: txn.Sender})
	}
}

func Revoke(role Role, who address) {
	OnlyOwner()
	remove(role, who)
}

// GiveUp takes a role from the caller.
func GiveUp(role Role) { remove(role, txn.Sender) }

// SetPaused is for the owner and for accounts with the role Pauser, in both
// directions: a pauser can also resume.
func SetPaused(on bool) {
	Assert(txn.Sender == owner.Must() || Has(Pauser, txn.Sender), ErrRole)
	if on != Paused() {
		if on {
			paused.Set(1)
		} else {
			paused.Delete()
		}
		Emit(PauseChanged{paused: on, sender: txn.Sender})
	}
}

func Paused() bool { return paused.GetOr(0) != 0 }

// Running fails during a pause.
func Running() { Assert(!Paused(), ErrPaused) }
