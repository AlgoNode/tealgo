//tealgo:app extra=1
package limits

//tealgo:bare create NoOp
func Create() {}

func short(x bytes) biguint {
	Assert(len(x) <= 64, "long")
	return BigBytes(x)
}

// Byte math that AVM 13 takes too. Every operand has at most 64 bytes.
//
//tealgo:readonly
func Math(op uint64, x, y bytes, old bool) {
	if old {
		a, b := LegacyBytes(x), LegacyBytes(y)
		switch op {
		case 0:
			Log(Magnitude(a + b))
		case 1:
			Log(Magnitude(a - b))
		case 2:
			Log(Magnitude(a * b))
		case 3:
			Log(Magnitude(a / b))
		case 4:
			Log(Magnitude(a % b))
		case 5:
			Log(Magnitude(LegacySqrt(a)))
		default:
			compare(a == b, a != b, a < b, a <= b, a > b, a >= b)
		}
		return
	}
	a, b := short(x), BigBytes("")
	if op != 5 {
		b = short(y)
	}
	switch op {
	case 0:
		Log(Magnitude(a + b))
	case 1:
		Log(Magnitude(a - b))
	case 2:
		Log(Magnitude(a * b))
	case 3:
		Log(Magnitude(a / b))
	case 4:
		Log(Magnitude(a % b))
	case 5:
		Log(Magnitude(BigSqrt(a)))
	default:
		compare(a == b, a != b, a < b, a <= b, a > b, a >= b)
	}
}

func compare(a, b, c, d, e, f bool) {
	Log(Encode([6]bool{a, b, c, d, e, f}))
}

// Narrow brings each step back to a width that the next one can take.
//
//tealgo:readonly
func Chain(rows [4]uint256, d uint256) uint256 {
	sum := rows[0]
	for _, row := range rows {
		product := Big(sum) * Big(row)
		sum = Narrow[uint256](product / Big(d))
		sum = Narrow[uint256](Big(sum) + Big(d))
	}
	return sum
}

// The offsets behind the new text move, more than one large number can hold.
//
//tealgo:readonly
func Rename(names []string, at uint64, name string) []string {
	names[at] = name
	return names
}

//tealgo:readonly
func Digests(data bytes) {
	Log(Hash(sha256, data))
	Log(Hash(keccak256, data))
	Log(Hash(sha512_256, data))
	Log(Hash(sha3_256, data))
	Log(Hash(sha512, data))
}

//tealgo:clear
func Clear() bool { return true }
