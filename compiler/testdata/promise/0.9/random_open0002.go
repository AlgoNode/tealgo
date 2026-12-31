//tealgo:app extra=3
package random

//tealgo:bare create NoOp
//tealgo:bare call NoOp
func Idle() {}

func f0(v0 uint64, v1 uint64) (bytes) {
if true {
v2 := !((v0 | v1) != v0)
_ = v2
} else {
Log((Itob(v1) + ("\x89" + "\xa6\xe1\xed\xb3")))
Log((("" + "\x69") + ("\x29\x31" + "\xb8\xa3\x43\x04")))
}
v3 := Itob((((v1 & v0) & 4294967295) * (63 >> 32)))
_ = v3
for v4 := 0; v4 < v0 % 4; v4++ {
Log(v3)
}
v5 := 3
for v5 > 0 && !!false {
v5 = v5 - 1
if (!true && (false && false)) {
Log(v3)
v6 := (v5 >> ((v5 & v5) % 64))
_ = v6
return v3
}
Log("\x03\xed\xe0")
Log(Itob((v1 / (v1 | 1))))
}
return Itob((v1 ^ v1))
}

func f1(v0 bytes) (bytes) {
v1 := (!false != (false || false))
_ = v1
Log("\xb4\x78")
v2 := v0
_ = v2
for v3 := 0; v3 < ((2 & 64) ^ (2 << (2 % 64))) % 4; v3++ {
if !v1 {
v4 := 18446744073709551615
_ = v4
Log(f0(v4, (v3 & v4)))
Log("\x14\x88")
} else {
Assert(!(v0 == v0))
Assert((v1 || true))
Log(f0(Len(v0), ((v3 >> 1) + (v3 >> 1))))
}
Log(f0(63, (v3 | v3)))
if v1 {
v0 = (((v0 + v0) + (v0 + v0)) + Itob(Len(v2)))
Log((Itob(v3) + (v2 + v2)))
Assert(!false)
return (Itob(v3) + Itob(v3))
}
}
return v2
}

func f2(v0 bytes) (uint64) {
switch Len((v0 + v0)) {
case 0:
v1 := (v0 + (f1(v0) + (v0 + v0)))
_ = v1
Log(v1)
return 64
case 1:
v0 = v0
if (false || (0 != 0)) {
Log(Itob(7))
Log(f1((v0 + v0)))
Log(f1((v0 + v0)))
return ((64 >> (1 % 64)) | (4294967296 % 64))
} else {
v2 := !((7152863793678031925 != 2) && (2 >= 18446744073709551615))
_ = v2
Assert(((!v2 && true) || true))
}
default:
Log((v0 + (v0 + v0)))
}
Log(v0)
return ^uint64((64 ^ 0))
}

//tealgo:method
func Run(v0 uint64, v1 uint64, v2 bool) (uint64, bool) {
if v2 {
switch f2(Itob(v1)) {
case 0:
Assert(((v2 == ("\x4a\x93\x83" != "\x01\x55\xb3\x35")) || true))
Log("")
default:
Log(Itob(v1))
v2 = (((v0 ^ v0) ^ ^v1) <= v1)
}
Log(Itob(v1))
} else {
v2 = ((v0 | ((v0 >> 1) + (v1 >> 1))) >= ((v0 / (v0 | 1)) ^ f2("")))
v3 := (((v0 & 4294967295) * (v0 >> 32)) | ((v0 | v0) ^ Len("\x91\x39")))
_ = v3
return (v3 | ((v0 >> 1) + (v1 >> 1))), false
}
Log(Itob(2))
Assert(!v2)
for v4 := range v1 % 4 {
_ = v4
if false {
v2 = !(false && (v2 || v2))
Log((Itob(v4) + Itob(v0)))
Log((("\x45\x5d\xa4\x6f" + "\x09\xb0\x2e\xca") + Itob(v0)))
}
}
Log(Itob(f2("")))
return ((v0 ^ v1) | 0), (v2 && v2)
}

//tealgo:clear
func Clear() bool { return true }
