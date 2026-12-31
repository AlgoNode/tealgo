// Package forms uses bit operators on wide integers, loops with a start and a
// step or without a name, blocks, a group of storage and characters. The test has the same functions in Go and compares what they return
// and log.
//
//tealgo:app extra=1
package forms

type Mask uint256

type Place uint64

type Row struct {
	Bits Mask
	Wide [2]uint512
}

const (
	low  Mask = 1<<64 - 1
	rest Mask = ^low &^ (1 << 255)
	five      = 5
)

const nine uint512 = 1<<9 - 1

const far Place = 40

var (
	marks = BoxMap[uint64, Mask]("m")
	total = Global[uint64]("t")

	ErrMany = errors.New("too many turns")
)

//tealgo:bare create NoOp
func Create() { total = 0 }

//tealgo:bare call OptIn
func Join() {}

//tealgo:method
func Lend() {}

// at shows how often and when its argument is evaluated.
func at(n uint64) uint64 {
	Log(Itob(n))
	return n
}

func seen(m Mask) Mask {
	Log(Encode(m))
	return m
}

//tealgo:method
func Bits128(x, y uint128) (uint128, uint128, uint128, uint128, uint128) {
	return x & y, x | y, x ^ y, x &^ y, ^x
}

//tealgo:method
func Bits72(x, y uint72) (uint72, uint72, uint72, uint72, uint72) {
	return y & x, y | x, y ^ x, x &^ y, ^x
}

//tealgo:method
func Bits120(x, y uint120) (uint120, uint120, uint120, uint120, uint120) {
	return x & y, x | y, x ^ y, x &^ y, ^x
}

//tealgo:method
func Bits136(x, y uint136) (uint136, uint136, uint136, uint136, uint136) {
	return x & y, x | y, x ^ y, x &^ y, ^x
}

//tealgo:method
func Bits256(x, y uint256) (uint256, uint256, uint256, uint256, uint256) {
	return x & y, x | y, x ^ y, x &^ y, ^x
}

//tealgo:method
func Bits512(x, y uint512) (uint512, uint512, uint512, uint512, uint512) {
	return x & y, x | y, x ^ y, x &^ y, ^x
}

// Masks mixes constants, literals, calls and assignments with an operator.
//
//tealgo:method
func Masks(m Mask, row Row, i uint64) (Mask, Row, bool) {
	row.Bits |= seen(m&low) ^ seen(m&rest)
	row.Bits &^= 0xff00
	row.Wide[at(i)] ^= ^row.Wide[1-i]
	row.Wide[1-i] &= nine
	return 6 | ^m&^low, row, m&1 == 1 && row.Bits^m != 0
}

// Keep changes a mask in a box.
//
//tealgo:method
func Keep(k uint64, on Mask, off Mask) Mask {
	if _, ok := marks[k]; !ok {
		marks[k] = 0
	}
	marks[k] |= on
	marks[k] &^= off
	return marks[k]
}

// Climb visits the numbers from one to another in steps of one size.
//
//tealgo:method
func Climb(size, from, to uint64) (uint64, uint64, uint64) {
	turns, sum, last := 0, 0, 0
	switch size {
	case 1:
		for i := from; i < to; i++ {
			turns, sum, last = turns+1, AddWrap(sum, i), i
		}
	case 2:
		for i := 0; i < to; i += 2 {
			turns, sum, last = turns+1, AddWrap(sum, i), i
		}
	case 5:
		for i := from; i < to; i += five {
			turns, sum, last = turns+1, AddWrap(sum, i), i
		}
	case 8:
		for i := from; i < to; i += 1 << 3 {
			turns, sum, last = turns+1, AddWrap(sum, i), i
		}
	default:
		for i := from; i < to; i += 9223372036854775808 {
			turns, sum, last = turns+1, AddWrap(sum, i), i
		}
	}
	return turns, sum, last
}

// Bounded has a loop that takes all turns of its bound from 4 to 84.
//
//tealgo:method
func Bounded(from, to uint64) uint64 {
	Assert(from >= 4)
	Assert(to <= 84)
	sum := 0
	for i := from; i < to; i += 8 {
		sum += i * i
	}
	return sum
}

// Fixed has loops with constants alone.
//
//tealgo:method
func Fixed(x uint64) uint64 {
	for i := 3; i < 30; i += 9 {
		x = AddWrap(x*2%1_000_003, i)
	}
	for i := 7; i < 7; i += 3 {
		x = 0
	}
	for p := Place(five); p < far; p += 7 {
		x += uint64(p)
	}
	return x
}

// Moving shows when start and limit are evaluated, and has every way out.
//
//tealgo:method
func Moving(from, to, gap uint64) (uint64, uint64) {
	sum := 0
	start := from
outer:
	for i := at(start); i < at(to); i += 3 {
		start += 100
		if i%4 == 1 {
			to--
			continue
		}
		for j := i + gap; j < to; j += 2 {
			sum += j
			if j%7 == 3 {
				continue outer
			}
			if j%11 == 5 {
				break
			}
			if sum > 300 {
				break outer
			}
			if sum == 77 {
				return i, j
			}
		}
		to -= min(to, 1)
	}
	return start, sum
}

// Rounds has loops without a name, and blocks that use one name for two types.
//
//tealgo:method
func Rounds(n uint64, row [3]uint64, list []uint64) (uint64, uint64, uint64) {
	Assert(n <= 50, ErrMany)
	sum := 0
	for range at(n) {
		n++
		sum += 2
		if sum%7 == 6 {
			continue
		}
		sum++
		if sum > 90 {
			break
		}
	}
	for range 3 {
		sum = sum*2 + 1
	}
	for range row {
		row[0]++
		sum += row[0]
	}
	for range list {
		list = append(list, sum)
		sum += 5
	}
	{
		kept := sum
		sum += kept % 100
	}
	{
		kept := row
		sum += kept[1] ^ kept[2]
		if sum%5 == 0 {
			total += 1
			return total, sum, 0
		}
	}
	total += 2
	return total, sum, len(list)
}

// Shout changes small letters to large ones and counts some characters.
//
//tealgo:method
func Shout(s string) (string, uint64, uint64) {
	text, digits, high := bytes(s), 0, 0
	for i := range len(text) {
		c := text[i]
		if 'a' <= c && c <= 'z' {
			text = SetByte(text, i, ByteAt(text, i)-'a'+'A')
		} else if c >= '0' && c <= '9' {
			digits++
		} else if c == 'é' || c == '\'' {
			high++
		}
	}
	return string(text) + string("!"), digits, high
}

// Spell writes the digits of a number.
//
//tealgo:method
func Spell(n uint64) string {
	text := Itob(n%10 + '0')[7:]
	for n >= 10 {
		n /= 10
		text = Itob(n%10 + '0')[7:] + text
	}
	return string(StringBytes("#") + text)
}

//tealgo:clear
func Clear() bool {
	sum := Decode[uint128](ZeroBytes(16))
	for i := 1; i < 20; i += 6 {
		sum = ^sum ^ 5
		if i == 13 {
			break
		}
	}
	return sum != 0
}
