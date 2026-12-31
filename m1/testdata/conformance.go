//tealgo:app global=2,1 local=2,1 miss=reject action=trap
package conformance

// One key, used independently in both scopes.
var shared = Global[uint64]("k")
var own = Local[uint64]("k")

// Both IDs differ while the application is being created.
//
//tealgo:create
func Start() (uint64, uint64) { return txn.ApplicationID, app.ID }

//tealgo:bare create OptIn
func Idle() {}

//tealgo:method call OptIn
func Join(n uint64) {
	shared = n + 1
	own = n
}

//tealgo:method
func Leave(who address) {
	delete(own, who)
	shared.Delete()
}

//tealgo:method
func Store(who address, kind uint64, data bytes) {
	switch kind {
	case 0:
		LPut(who, "k", 77)
	case 1:
		LPut(who, "k", data)
	case 2:
		LPut(who, "k", AsAddress(data))
	default:
		LDelete(who, "k")
	}
}

func flag(on bool) bytes {
	if on {
		return "t"
	}
	return "f"
}

func loud(n uint64) uint64 {
	Log("f")
	return n
}

//tealgo:readonly
func Load(who address, form uint64) bytes {
	switch form {
	case 0:
		n, ok := LLookup[uint64](who, "k")
		return Itob(n) + flag(ok)
	case 1:
		b, ok := LLookup[bytes](who, "k")
		return b + flag(ok)
	case 2:
		a, ok := LLookup[address](who, "k")
		return AddressBytes(a) + flag(ok)
	case 3:
		return Itob(LMust[uint64](who, "k"))
	case 4:
		return LMust[bytes](who, "k")
	case 5:
		return AddressBytes(LMust[address](who, "k"))
	case 6:
		return Itob(LGetOr[uint64](who, "k", loud(9)))
	case 7:
		return LGetOr[bytes](who, "k", "none")
	case 8:
		c, ok := LRaw(who, "k")
		return CellBytes(c) + flag(ok)
	case 9:
		c, ok := LRaw(who, "k")
		return Itob(CellUint(c)) + flag(ok)
	default:
		return flag(LExists(who, "k"))
	}
}

// The raw forms keep the node's integer zero for what is missing.
//
//tealgo:readonly
func Raws(form uint64, who address, id uint64) bytes {
	switch form {
	case 0:
		c, ok := AssetParamRaw(id, AssetName)
		return CellBytes(c) + flag(ok)
	case 1:
		c, ok := AssetParamRaw(id, AssetName)
		return Itob(CellUint(c)) + flag(ok)
	case 2:
		s, ok := AssetParam(id, AssetName)
		return s + flag(ok)
	case 3:
		c, ok := HoldingRaw(who, id, AssetBalance)
		return Itob(CellUint(c)) + flag(ok)
	case 4:
		c, ok := AppParamRaw(id, AppCreator)
		return CellBytes(c) + flag(ok)
	case 5:
		c, ok := AppParamRaw(id, AppCreator)
		return Itob(CellUint(c)) + flag(ok)
	case 6:
		c, ok := AccountParamRaw(who, AcctAuthAddr)
		return CellBytes(c) + flag(ok)
	default:
		a, ok := AccountParam(who, AcctAuthAddr)
		return AddressBytes(a) + flag(ok)
	}
}

func stop(on bool) {
	if on {
		Reject()
	}
}

// Reject ends the whole call, also from a helper after a write.
//
//tealgo:method
func Give(on bool) uint64 {
	shared = 5
	stop(on)
	return shared
}

//tealgo:method
func Logs(n, size uint64) uint64 {
	for i := range 40 {
		if i < n {
			Log(ZeroBytes(size))
		}
	}
	return n
}

//tealgo:method
func Put(key, value bytes) { GPut(key, value) }

//tealgo:method
func Box(form, a, b uint64, data bytes) bytes {
	switch form {
	case 0:
		return flag(BoxCreate("b", a))
	case 1:
		return BoxExtract("b", a, b)
	case 2:
		BoxReplace("b", a, data)
	case 3:
		BoxSplice("b", a, b, data)
	case 4:
		BoxResize("b", a)
	case 5:
		return flag(BoxDelete("b"))
	default:
		Trap()
	}
	all, ok := BoxGet("b")
	return all + flag(ok)
}

//tealgo:method
func Refs(who account, called application) (address, uint64) {
	return Account(who), ApplicationID(called)
}

//tealgo:clear
func Clear() bool { return true }
