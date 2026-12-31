//tealgo:app extra=3
package random

//tealgo:bare create NoOp
//tealgo:bare call NoOp
func Idle() {}

func f0(v0 uint64) (bytes, bool) {
v1 := 3
for {
if v1 == 0 || !(v1 > (v0 / (v0 | 1))) { break }
v1 = v1 - 1
v2 := true
_ = v2
}
switch (^v1 ^ ^v1) {
case 0:
if true {
v3 := Itob(((Len("\x35\x4c") | 9223372036854775808) - (v0 >> 1)))
_ = v3
Log((Itob(v1) + "\xde\x16\x07"))
} else {
Log(Itob((v1 ^ v0)))
Log((Itob(v1) + Itob(v1)))
Log((("\xee\x29\x76\x04" + "\x19\x3f\xb8") + "\x96\x67\x76"))
}
Log((("\x01" + "") + Itob(v1)))
default:
v4 := (18446744073709551615 << ((^v1 * 0) % 64))
_ = v4
v5 := !true
_ = v5
}
v6 := 3
for v6 > 0 && false {
v6 = v6 - 1
Log((Itob(v1) + Itob(v1)))
}
Log(Itob((v1 & v1)))
return Itob((v6 * v0)), ((v1 <= v0) || (false || true))
}

func f1() (bool) {
if (("" == "\x23\x2d\x58\x9b") != (true == true)) {
Log(Itob((7 ^ 3238642280712712661)))
Log("\xac\xbc\x4c")
}
v0, _ := f0((18446744073709551615 >> (255 % 64)))
_ = v0
return (^uint64(255) != (4174355002817818100 | 4294967296))
}

func f2(v0 bool, v1 uint64) (uint64, bool) {
v2 := v1
_ = v2
Log(Itob((v2 << (v2 % 64))))
Assert(((v0 && f1()) || true))
if (Len("") > Len("\x79\xc6\x25\x72")) {
v0 = v0
Assert(((v2 >> (v1 % 64)) <= (v1 | v1)))
Log((("" + "\xe2") + "\xbe\x21\x53"))
} else {
Assert((((v0 && v0) && v0) || true))
}
return (v2 | (v1 % (v1 | 1))), ((v0 && v0) || v0)
}

//tealgo:method
func Run(v0 uint64, v1 uint64, v2 bool) (uint64, bool) {
if v2 {
Log((Itob(v1) + Itob(v1)))
v2 = true
Log((("\x80\x9e\x4e" + "") + Itob(v1)))
}
v3 := !(v1 < (v0 ^ v0))
_ = v3
return Len(Itob(v0)), v3
}

//tealgo:clear
func Clear() bool { return true }
