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
for v5 := range 0 {
_ = v5
break
}
Log(v1)
return (false || (v4 < v3))
}

func f2(v0 bool, v1 uint64) (bool) {
v0 = f1(f1(v0, Itob(v1), Itob(v1)), "\xe4\xf6\x22", (Itob(v1) + ("\xcd" + "\x18\xdc")))
if (f1(v0, "\xb6\xbd\xde\xfa", "") || (v0 || v0)) {
v2 := Itob(((v1 % (v1 | 1)) & ((v1 | 9223372036854775808) - (v1 >> 1))))
_ = v2
return v0
}
return false
}

//tealgo:method
func Run(v0 uint64, v1 uint64, v2 bool) (uint64, bool) {
v0, v1 = (^v0 / (223517513633786218 | 1)), (v1 << (v0 % 64))
Assert((true || true))
switch (((v0 & 4294967295) * (v0 >> 32)) >> (((v1 & 4294967295) * (v1 >> 32)) % 64)) {
case 0:
Log((("\x3c\x6b\x9f\x05" + "\xce\xfe") + Itob(v0)))
default:
v1 = v0
}
for v3 := 0; v3 < 2; v3++ {
continue
}
v4 := (((v1 >> 1) + (((v1 & 4294967295) * (v1 >> 32)) >> 1)) % ((v0 >> (4294967296 % 64)) | 1))
_ = v4
return ((v0 | v1) | ^v1), (v1 <= v4)
}

//tealgo:clear
func Clear() bool { return true }
