//tealgo:app extra=3
package random

//tealgo:bare create NoOp
//tealgo:bare call NoOp
func Idle() {}

func f0() (uint64, uint64) {
switch 255 {
case 0:
switch (^uint64(6406838111236774420) >> ((4294967296 & 2) % 64)) {
case 0:
Log(("" + ("\x31\xdb\x82" + "\xa5")))
Log("")
return ((7 & 4294967295) * ((64 >> (1 % 64)) >> 32)), 4294967296
case 1:
Log((Itob(0) + Itob(17527346321581816484)))
default:
Log(Itob(((1 & 4294967295) * (2 >> 32))))
return 63, ^Len("\x2e\xd8")
}
Log(Itob(0))
default:
v0 := ((((1 & 63) & (64 / (63 | 1))) >> 1) + (((18446744073709551615 & 16990339048915655501) & ^uint64(63)) >> 1))
_ = v0
}
Log((Itob(18446744073709551615) + ("\x56\x11\xae" + "\xa7\x33\xe1\x50")))
Log(("\xfd\x14\x57" + Itob(4294967296)))
return ((2 | 15562211716912634703) % ((18446744073709551615 | 0) | 1)), ((Btoi(Itob(64)) >> Btoi(Itob(18446744073709551615))) / (Len("\x14\x3a") | 1))
}

func f1(v0 bool, v1 bytes, v2 bytes) (bool) {
v3, v4 := f0()
_ = v3
_ = v4
v5 := 3
for v5 > 0 && !(v3 >= v4) {
v5 = v5 - 1
if (v0 || v0) {
Log(v2)
v0 = (v0 || (^v4 > v5))
v6 := (((v4 / (v4 | 1)) & 255) % (((v3 >> (v5 % 64)) >> (Len(v1) % 64)) | 1))
_ = v6
} else {
Log((v1 + (v2 + v1)))
}
v7 := Itob(((v4 >> 1) + (223517513633786218 >> 1)))
_ = v7
}
v1, v2 = Itob(^v4), v1
return v0
}

func f2() (bool, uint64) {
Log(Itob((4294967296 << (7 % 64))))
v0, _ := f0()
_ = v0
return (f1(true, "", "") || !true), (((v0 ^ v0) >> 1) + ((v0 ^ v0) >> 1))
}

//tealgo:method
func Run(v0 uint64, v1 uint64, v2 bool) (uint64, bool) {
v3 := false
_ = v3
v4 := ""
_ = v4
return Len((v4 + v4)), (v4 != (v4 + v4))
}

//tealgo:clear
func Clear() bool { return true }
