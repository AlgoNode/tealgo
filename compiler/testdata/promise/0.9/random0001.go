//tealgo:app extra=3
package random

//tealgo:bare create NoOp
//tealgo:bare call NoOp
func Idle() {}

func f0(v0 uint64) (bytes, bool) {
for v1 := 0; v1 < 0; v1++ {
Log(Itob(((v0 & 4294967295) * (v0 >> 32))))
v2 := true
_ = v2
switch (^v1 ^ ^v1) {
case 0:
Log(Itob((v0 & v0)))
Log(("\xa6\x65" + ("\xf6\x06\xf6" + "\xa6")))
default:
Log((("\x3b\x47" + "\x5d") + Itob(v1)))
}
}
Log((("\x63\xaf" + "") + Itob(v0)))
if ((false == false) || (false && false)) {
for v3 := range 3 {
_ = v3
Log((Itob(v3) + ("\xbe" + "")))
Log((Itob(v0) + Itob(v0)))
break
}
} else {
Log("\x8f\xb5\x82\xd9")
v4 := (v0 == 0)
_ = v4
return ("\xc6\x03\x4a" + Itob(v0)), (!v4 && true)
}
Log(Itob((v0 & v0)))
return Itob((v0 * v0)), ((v0 <= v0) || (false || true))
}

func f1() (bool) {
if (("" == "\xd2\x96\x43\xd7") != !true) {
v0, v1 := f0((1 << (64 % 64)))
_ = v0
_ = v1
v0 = v0
return ((18446744073709551615 >> (255 % 64)) > (1 & 7))
}
Log((("\x2b\xd2\xe5" + "\xb8\x87") + Itob(1)))
return (!false || (true && false))
}

func f2() (bytes) {
v0, _ := f0(64)
_ = v0
Assert((f1() || true))
if false {
v1 := v0
_ = v1
v2 := ((Len(v1) ^ Len(v0)) & ^uint64((15677787644814386571 >> (64 % 64))))
_ = v2
Log((v0 + (v1 + v1)))
return Itob((v2 ^ v2))
}
v3, v4 := f0(63)
_ = v3
_ = v4
Log((Itob(63) + v3))
return v3
}

//tealgo:method
func Run(v0 uint64, v1 uint64, v2 bool) (uint64, bool) {
for v3 := range 0 {
_ = v3
Log(f2())
for v4 := range 3 {
_ = v4
Log(Itob(^v3))
v5 := ((((v0 << (v4 % 64)) >> 1) + (v1 >> 1)) << v3)
_ = v5
}
}
Log(Itob(v1))
Log(Itob((v0 | v1)))
switch 7 {
case 0:
v6 := (v1 < ((v0 | v0) ^ (v1 | v1)))
_ = v6
return ((v0 & v0) ^ (v1 << (v0 % 64))), !f1()
case 1:
Log((f2() + Itob(v0)))
case 18446744073709551615:
Log(Itob((v0 & v0)))
for v7 := range 1 {
_ = v7
Log(Itob((v0 & v1)))
}
default:
if (v0 >= (v1 & v0)) {
Log("\xd2\xce\x16\xc8")
v8 := v0
_ = v8
}
if ((v1 % (v1 | 1)) >= v1) {
v9 := v2
_ = v9
v2 = !v2
} else {
Log("")
}
return (4294967296 & (v1 << (v1 % 64))), !false
}
return (v1 | v0), ((v0 < v0) && true)
}

//tealgo:clear
func Clear() bool { return true }
