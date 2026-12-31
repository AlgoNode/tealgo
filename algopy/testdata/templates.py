from algopy import Account, ARC4Contract, BigUInt, Bytes, FixedBytes, String, Struct, TemplateVar, UInt64, arc4, log, logicsig, op, subroutine
from typing import Literal


class Pair(Struct):
    first: UInt64
    second: arc4.UInt8


@subroutine
def limit() -> UInt64:
    return TemplateVar[UInt64]("LIMIT")


class Templates(ARC4Contract):
    def __init__(self) -> None:
        self.owner = TemplateVar[Account]("OWNER")
        self.count = TemplateVar[UInt64]("COUNT")

    @arc4.abimethod
    def numbers(self, n: UInt64) -> UInt64:
        assert n < limit(), "over the limit"
        if TemplateVar[bool]("OPEN"):
            self.count += n % 5
        log(TemplateVar[BigUInt]("BIG"))
        return self.count + limit()

    @arc4.abimethod
    def texts(self, n: UInt64) -> String:
        text = TemplateVar[Bytes]("TEXT")
        log(text[n % (text.length + 1)])
        log(self.owner)
        log(TemplateVar[FixedBytes[Literal[4]]]("FOUR"))
        return TemplateVar[String]("NAME")

    @arc4.abimethod
    def encoded(self, n: arc4.UInt16) -> tuple[UInt64, Bytes]:
        log(op.itob(UInt64(TemplateVar[arc4.UInt16]("SHORT") == n)))
        log(TemplateVar[arc4.String]("DYNAMIC").native)
        return TemplateVar[tuple[UInt64, Bytes]]("TUPLE")


@logicsig
def guarded(secret: Bytes, n: UInt64) -> bool:
    pair = TemplateVar[Pair]("PAIR")
    assert pair.first + pair.second.as_uint64() > n, "too much"
    return op.sha256(secret) == TemplateVar[Bytes]("HASH")
