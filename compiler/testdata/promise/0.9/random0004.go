//tealgo:app extra=3
package random

//tealgo:bare create NoOp
//tealgo:bare call NoOp
func Idle() {}

func f0(v0 bool) (bytes, uint64) {
Log((("" + "") + Itob(64)))
v1 := "\x55"
_ = v1
switch (7 | ((1 & 4294967295) * (2 >> 32))) {
case 0:
switch ((255 | 255) >> ((7 >> (2 % 64)) % 64)) {
case 0:
Log(((v1 + v1) + v1))
Log((Itob(2) + "\xf8"))
case 1:
v1 = Itob((((64 / (64 | 1)) >> 1) + (((0 & 4294967295) * (64 >> 32)) >> 1)))
default:
Log((Itob(1) + (v1 + v1)))
return (Itob(1) + Itob(64)), ((63 & 4294967296) | (1 * 15229563318902759781))
}
case 1:
v2 := v0
_ = v2
Log(Itob(18446744073709551615))
default:
if (63 >= 0) {
Log(((v1 + v1) + v1))
Log(v1)
Log(Itob(1))
} else {
Log(Itob((18446744073709551615 / (4294967296 | 1))))
Log((Itob(4294967296) + (v1 + v1)))
}
}
return ((v1 + v1) + (v1 + v1)), ^uint64((255 | 17217811266649482969))
}

func f1(v0 bool) (bytes) {
switch 255 {
case 0:
for v1 := 0; v1 < 2; v1++ {
v2, v3 := f0(v0)
_ = v2
_ = v3
Log(("\x72\x05\x4a" + (v2 + v2)))
}
default:
Log("\x64\x70\x84\xd3")
for v4 := 0; v4 < 2; v4++ {
Log(Itob((v4 >> (v4 % 64))))
Log(Itob(Len("\x14\x9c\x26\x2c")))
Log(("" + Itob(v4)))
}
}
Log(Itob(0))
Assert(((Len("\xd0\x80\x2b\x1d") <= ^uint64(63)) || true))
return Itob(((63 | 9223372036854775808) - (12562713337639760463 >> 1)))
}

func f2(v0 uint64, v1 bool, v2 bytes) (bytes, bytes) {
v0 = ^((v0 & 4294967295) * ((v0 / (v0 | 1)) >> 32))
Log(Itob(255))
return Itob(18446744073709551615), Itob(v0)
}

//tealgo:method
func Run(v0 uint64, v1 uint64, v2 bool) (uint64, bool) {
for v3 := range 3 {
_ = v3
v4 := ((("\xf7\x42" + "") + ("" + "\xc4\xb9\xd7\xcf")) == ("\x2e\x43\x33" + Itob(v3)))
_ = v4
switch (v1 % ((v0 & v3) | 1)) {
case 0:
Log((("\x85\x79\x7e" + "\xa9\x55\x38\x94") + Itob(v1)))
case 1:
Log((("\x0d\x1c" + "\x8a\x58") + f1(v2)))
case 18446744073709551615:
Log((Itob(v3) + Itob(v1)))
default:
Assert(v2)
Log((f1(v2) + "\x5e\xa2\x22\xba"))
}
}
v5 := Itob((v1 / ((v0 | v0) | 1)))
_ = v5
if !v2 {
v6 := (((v1 ^ v1) / ((v0 << (v1 % 64)) | 1)) < v1)
_ = v6
Log(Itob((v0 >> (v0 % 64))))
v7, _ := f2(v0, (v5 == v5), (v5 + v5))
_ = v7
}
if (v0 != v0) {
v8 := (((((v0 >> 1) + (v0 >> 1)) >> 1) + ((v1 & v0) >> 1)) >= (v1 << (((v0 | 9223372036854775808) - (v1 >> 1)) % 64)))
_ = v8
switch v1 {
case 0:
Log("\x3e\x3a")
case 1:
Log("")
default:
Log((v5 + Itob(v0)))
Log(((v5 + v5) + v5))
return ((v0 >> 1) + (v0 >> 1)), true
}
v9 := (64 >> ((v1 - (v0 | v1)) % 64))
_ = v9
}
return 2, (Itob(v1) != v5)
}

//tealgo:clear
func Clear() bool { return true }
