import typing

from algopy import ARC4Contract, BigUInt, Bytes, String, Struct, Txn, UInt64, arc4, log, subroutine


class Inner(arc4.Struct):
    x: arc4.UInt64


class Swapped(arc4.Struct):
    """Two values
    that changed places"""

    a: arc4.UInt64
    """what was second"""
    b: Inner
    c: arc4.DynamicBytes


class Native(Struct):
    count: UInt64
    name: String


class Pair(typing.NamedTuple):
    a: UInt64
    b: Bytes


SIGNATURE = "Many(uint8,uint512,byte[],byte[3],address,bool,ufixed64x2)"


@subroutine(inline=False)
def told(n: UInt64) -> UInt64:
    arc4.emit("Told", n)
    return n


class Base(ARC4Contract):
    @subroutine
    def hook(self, n: UInt64) -> None:
        arc4.emit("BaseHook", n)

    @arc4.abimethod
    def hooked(self, n: UInt64) -> None:
        self.hook(n)


class Events(Base):
    """Logs events in all the ways that a source can write them."""

    @arc4.abimethod
    def structs(self, n: UInt64, s: String) -> None:
        i = Inner(arc4.UInt64(n))
        n = told(n)
        arc4.emit(Swapped(arc4.UInt64(n), i.copy(), arc4.DynamicBytes(s.bytes)))
        arc4.emit(Native(n, s))
        arc4.emit(i)

    @arc4.abimethod
    def names(self, n: UInt64, s: String, b: bool) -> None:
        arc4.emit("Un", n, s, b and n != 3, Txn.sender, BigUInt(n), Pair(n, s.bytes))
        arc4.emit("Un", 5, "text", b"\x01\x02", True, (n, b))
        log(told(n + 9))
        arc4.emit("Order", told(n), told(n + 1))
        if False:
            arc4.emit("Never", n)

    @arc4.abimethod
    def signed(self, n: UInt64, b: Bytes, c: arc4.UInt16) -> None:
        arc4.emit(SIGNATURE, n, n, b, b[:3], Txn.sender, n == 2, n)
        arc4.emit("Arrays(uint64[],uint64[2],(uint8,string)[],byte[4])", (n, n), (n, 7), ((n, "a"), (3, "b")), b"four")
        arc4.emit("Wide(uint256,uint16,uint64,uint512)", n, c, True, 2**100)
        arc4.emit("Un(uint64)", n)

    @arc4.abimethod
    def big(self, n: BigUInt) -> None:
        arc4.emit("Big(uint128,uint32)", n % 2**129, n % 2**33)

    @subroutine
    def hook(self, n: UInt64) -> None:
        super().hook(n)
        log("hook")
        arc4.emit("Hook", n)

    @arc4.baremethod(allow_actions=["OptIn"])
    def bare(self) -> None:
        arc4.emit("Bare", 1)
