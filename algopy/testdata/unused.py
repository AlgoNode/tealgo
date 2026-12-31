import typing

from algopy import Array, ARC4Contract, Box, Bytes, FixedArray, LocalState, String, Txn, UInt64, arc4, log, op


class Unused(ARC4Contract):
    """Results that nobody uses. An operation that fails goes away with them, but a check of the storage stays."""

    def __init__(self) -> None:
        self.b = Box(Bytes)
        self.l = LocalState(UInt64)

    @arc4.abimethod
    def m(self, a: Array[UInt64], f: Array[bool], g: Array[String], i: UInt64, b: Bytes, z: FixedArray[bool, typing.Literal[9]], s: String) -> None:
        log("start")
        a[i] = i
        log("1")
        f[i] = True
        log("2")
        g[i] = s
        log("3")
        z[i] = False
        log("4")
        t = a[i]
        t2 = f[i]
        t3 = g[i]
        log("5")
        op.getbyte(b, i)
        op.replace(b, i, b)
        op.setbyte(b, i, 1)
        log("6")
        q7 = arc4.UInt8(i)
        q8 = arc4.UInt128(5).as_uint64()
        log("10")

    @arc4.abimethod
    def stored(self, i: UInt64) -> None:
        q = self.b.value
        log("7")
        q2 = self.b.get(default=Bytes())
        q3 = self.b.length
        q4 = self.b.extract(i, i)
        log("8")
        q5 = self.l[i]
        q6 = self.l.get(i, UInt64(1))
        log("9")
        q9 = self.b.maybe()
        q10 = self.b.value.length
        log("11")

    @arc4.abimethod
    def fill(self, b: Bytes) -> None:
        self.b.value = b

    @arc4.baremethod(allow_actions=["OptIn"])
    def join(self) -> None:
        self.l[Txn.sender] = UInt64(1)
