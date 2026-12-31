//tealgo:app
package chosen

type Row struct {
	Amount uint64
	Marks  [5]uint16
}

func noted(x uint64) uint64 {
	Log(Itob(x))
	return x
}

//tealgo:method
func Least(x uint64, y uint64) uint64 { return min(noted(x), y, noted(y)) }

//tealgo:method
func Most(x uint64, y uint256, z uint256) uint256 {
	Log(Itob(max(x, 7)))
	return max(y, z)
}

//tealgo:method
func Kind(x uint64) uint64 {
	switch x {
	case 1, 70:
		return 5
	case 300, 4, 9:
		Log("many")
	case 8:
		return 6
	default:
		return 7
	}
	return 8
}

// The texts are in use, so comparisons take fewer bytes than a match.
//
//tealgo:method
func Role(name bytes) uint64 {
	Log("administrator" + "guardian_role")
	Log("guardian_role" + "administrator")
	switch name {
	case "administrator", "guardian_role":
		return 1
	}
	return 2
}

//tealgo:method
func Empty(i uint64, x uint64) (a [20]uint64, r Row) {
	a[i] = x
	r.Amount = x
	return
}

//tealgo:clear
func Clear() bool { return true }
