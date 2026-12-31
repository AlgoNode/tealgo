//tealgo:app global=1,2 local=1,0 extra=1
package context

const kept uint64 = 200

//tealgo:bare create NoOp
func Start() {}

//tealgo:method create NoOp
func Born(self application, n uint64, who address) uint64 {
	GPut("n", n)
	GPut("b", "abc")
	GPut("a", who)
	return ApplicationID(self) // zero, unlike app.ID
}

//tealgo:bare call NoOp
func Idle() {}

//tealgo:method call OptIn
func Join(n uint64) { LPut(txn.Sender, "n", n) }

//tealgo:readonly
func OnAny(t txn) uint64 { return t.GroupIndex }

//tealgo:readonly
func OnPay(t pay) uint64 { return t.GroupIndex }

//tealgo:readonly
func OnAxfer(t axfer) uint64 { return t.GroupIndex }

//tealgo:readonly
func OnAppl(t appl) uint64 { return t.GroupIndex }

//tealgo:readonly
func OnAcfg(t acfg) uint64 { return t.GroupIndex }

//tealgo:readonly
func OnAfrz(t afrz) uint64 { return t.GroupIndex }

//tealgo:readonly
func OnKeyreg(t keyreg) uint64 { return t.GroupIndex }

// The transactions leave no gap between the argument slots.
//
//tealgo:readonly
func Mixed(payment pay, n uint64, who account, any txn, on bool, coin asset, sent axfer) (uint64, uint64, uint64, address, bool, uint64, uint64) {
	Assert(payment.Receiver == app.Address, "receiver")
	return payment.GroupIndex, payment.Amount + n, any.GroupIndex, Account(who), on, AssetID(coin), sent.AssetAmount
}

//tealgo:readonly
func Fifteen(a, b uint64, t txn, c, d, e, f, g, h, i, j, k, l, m, n, o uint64) uint64 {
	return t.GroupIndex + a + b + c + d + e + f + g + h + i + j + k + l + m + n + o
}

//tealgo:readonly
func Refs(who account, what application, coin asset) (address, uint64, uint64) {
	return Account(who), ApplicationID(what), AssetID(coin)
}

func mark(n, v uint64) uint64 {
	Log(Itob(n))
	return v
}

// The handle is evaluated before the index, and neither is checked alone.
//
//tealgo:readonly
func Member(i, at uint64) address {
	_ = Group(99)
	h := Group(i)
	_ = h.Fee
	return Group(mark(1, i)).Accounts[mark(2, at)]
}

func flag(on bool) bytes {
	if on {
		return "t"
	}
	return "f"
}

//tealgo:readonly
func Foreign(form, id uint64, who address, key bytes) bytes {
	switch form {
	case 0:
		v, ok := OtherGlobal[uint64](id, key)
		return Itob(v) + flag(ok)
	case 1:
		v, ok := OtherGlobal[bytes](id, key)
		return v + flag(ok)
	case 2:
		v, ok := OtherGlobal[address](id, key)
		return AddressBytes(v) + flag(ok)
	case 3:
		c, ok := OtherGlobalRaw(id, key)
		if ok {
			return CellBytes(c)
		}
		return Itob(CellUint(c))
	case 4:
		v, ok := OtherLocal[uint64](id, who, key)
		return Itob(v) + flag(ok)
	case 5:
		c, ok := OtherLocalRaw(id, who, key)
		return Itob(CellUint(c)) + flag(ok)
	default:
		return flag(OptedIn(who, id))
	}
}

//tealgo:readonly
func Funds(who address) (uint64, uint64, uint64) {
	return Balance(who), MinBalance(who), OnlineStake()
}

//tealgo:readonly
func Created(i uint64) uint64 { return CreatedID(i) }

// Both resources come from earlier members of the same group.
//
//tealgo:readonly
func Fresh(coin acfg, child appl, who account) (uint64, uint64, address, uint64, uint64, address) {
	id := CreatedID(coin.GroupIndex)
	total, ok := AssetParam(id, AssetTotal)
	Assert(ok && id == coin.CreatedAssetID)
	held, has := Holding(Account(who), id, AssetBalance)
	Assert(has)
	manager, _ := AssetParam(id, AssetManager)
	at := child.CreatedApplicationID
	n, found := OtherGlobal[uint64](at, "n")
	Assert(found && at == CreatedID(child.GroupIndex))
	creator, exists := AppParam(at, AppCreator)
	Assert(exists)
	return total, held, manager, at, n, creator
}

func three(a, b, c uint64) (uint64, uint64, uint64) { return c, a, b }

// Exported slots sit where the compiler would otherwise keep its own values.
//
//tealgo:readonly
func Export(n uint64, data bytes) uint64 {
	ScratchPut(0, n)
	ScratchPut(1, data)
	ScratchPut(2, "x")
	ScratchPut(kept, len(data))
	a, b, c := three(n, n+1, n+2)
	d, e, f := three(a*b, b+c, a+c)
	x := a + (b+(c+(d+(e+f))))*mark(3, n)
	before := ScratchGet[bytes](2)
	ScratchPut(2, x)
	Assert(ScratchGet[uint64](0) == n && ScratchGet[bytes](1) == data && before == "x", "kept")
	c1 := ScratchRaw(1)
	Assert(CellBytes(c1) == data && ScratchGet[uint64](7) == 0)
	return a + b + c + d + e + f + x
}

//tealgo:readonly
func ScratchKind(form uint64) uint64 {
	ScratchPut(3, "word")
	switch form {
	case 0:
		return len(ScratchGet[bytes](3))
	case 1:
		return ScratchGet[uint64](3)
	case 2:
		return len(ScratchGet[bytes](4)) // never written, so integer zero
	default:
		return CellUint(ScratchRaw(4))
	}
}

//tealgo:readonly
func Imports(form, i uint64) bytes {
	switch form {
	case 0:
		return Itob(GroupScratch[uint64](i, 0)) + GroupScratch[bytes](i, 1) + Itob(GroupScratch[uint64](i, 2)) + Itob(GroupScratch[uint64](i, kept))
	case 1:
		return GroupScratch[bytes](i, 0)
	case 2:
		return Itob(GroupScratch[uint64](i, 1))
	case 3:
		return Itob(CellUint(GroupScratchRaw(i, 255)))
	default:
		c := GroupScratchRaw(i, 1)
		return CellBytes(c)
	}
}

// Every read here is legal in a clear program.
//
//tealgo:clear
func Clear() bool {
	ScratchPut(0, 9)
	coin, ok := AssetParam(CreatedID(0), AssetName)
	joined := OptedIn(txn.Sender, app.ID)
	n, has := OtherLocal[uint64](app.ID, txn.Sender, "n")
	GPut("n", n+Group(0).ConfigAssetTotal+global.GroupSize+ScratchGet[uint64](0))
	return ok && coin == "gold" && joined && has && Balance(txn.Sender) >= global.MinBalance
}
