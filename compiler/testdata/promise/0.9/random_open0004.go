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
for v1 := 0; v1 < (0 & (7 / (2 | 1))) % 4; v1++ {
Log(Itob((v1 | v1)))
}
default:
for v2 := 0; v2 < (((1 >> 1) + (64 >> 1)) / (4294967296 | 1)) % 4; v2++ {
Assert(((v2 | v2) <= Len("\x72\x05")))
Log(Itob(v2))
Assert((((v2 ^ v2) <= v2) || true))
}
}
Assert((v0 || true))
v3 := (((255 % (2 | 1)) <= ((64 | 9223372036854775808) - (255 >> 1))) && v0)
_ = v3
return "\x4a"
}

func f2(v0 bool, v1 bool) (bytes, bool) {
if v1 {
v2 := 3
for v2 > 0 && v1 {
v2 = v2 - 1
Log((Itob(v2) + f1(v0)))
Log(f1((v1 != v1)))
}
return (("\x64" + "\x70\xa0\xd5\x7a") + ("\xf5\xaa" + "\xf2")), ((v2 | v2) < v2)
}
Log("\x5a\xb8")
return (f1(v1) + Itob(5709470488675762598)), (((63 & 4294967295) * (0 >> 32)) < (0 ^ 255))
}

//tealgo:method
func Run(v0 uint64, v1 uint64, v2 bool) (uint64, bool) {
Log(f1(("\xde\x46" != "\x62")))
Log(Itob(v1))
switch v1 {
case 0:
Log((Itob(v1) + Itob(v0)))
case 1:
if (v2 != (v0 >= v0)) {
v3 := ((Len("\x4d\x65\x8c") & (v0 >> (v1 % 64))) << (((v0 | v0) >> ((v1 >> (v1 % 64)) % 64)) % 64))
_ = v3
v4 := (v2 == ((v3 ^ v0) > (v3 ^ v1)))
_ = v4
v5 := (7 <= ^(v0 - v0))
_ = v5
}
v6, _ := f2(v2, (v2 || v2))
_ = v6
case 18446744073709551615:
Log(f1(v2))
if true {
v7, _ := Pop(append(append([]bool{!v2}, v2), []bool{("\x1c\x1f\xec\xa0" != "\xc8\x81"), ("\x1c\x1f\xec\xa0" != "\xc8\x81")}...))
for v8, v9 := range v7 {
_ = v8
_ = v9
Log(Itob((v1 >> (v8 % 64))))
}
}
default:
Assert((!v2 && !v2))
if (("\x81\x91" != "\x78") || (v0 <= v0)) {
Log("\xc2\x36\x19\x8c")
Log(Itob(v0))
return v1, v2
}
}
if (("\xb1\xce\x49" == "\x14\xa4\x3d") && false) {
v10 := (((v1 | v0) & (v1 | v0)) != 1)
_ = v10
if ((v1 % (v0 | 1)) >= v0) {
Log((Itob(v1) + Itob(v0)))
} else {
v11 := v1
_ = v11
v0 = v0
}
}
v12 := false
_ = v12
return (Len("\x15\x4f\x28") >> (v1 % 64)), v12
}

//tealgo:clear
func Clear() bool { return true }
