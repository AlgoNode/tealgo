import typing
from typing import Final, TypeAlias

from algopy import ARC4Contract, BigUInt, Bytes, String, UInt64, arc4, subroutine

ONE = 1
TWO: Final = ONE + ONE
BIG = 2**70 // 3 - (-7 // 2) + (-7 % 3) ^ 0xFF
MASK: int = ~(1 << 5) & 0xFFFF | 1
FLAG = not (TWO > 1 and ONE + 1 == 3)
NAME: typing.LiteralString = "Zoë"
LINE = f"{NAME!r} has {TWO:03} or {ONE:>4}{MASK:#x} and {TWO:.2%} {'x':*^5} {BIG:,} {FLAG}"
OTHER = "%s and " % TWO + "{}{!r:>5}{:+d}".format(1, "u", 7) + ", ".join(["a", NAME, "b" * 3])
RAW = b"Zo\xc3\xab" + b"\x00\xff" + "x".encode("utf-8")
REPR = f"{RAW!r}{NAME!a}"
CHOICE = "yes" if FLAG and TWO == 2 else "no"
EMPTY = "" or 0
FIRST = SECOND = "both"
Number: TypeAlias = UInt64
Pair = tuple[UInt64, String]

if typing.TYPE_CHECKING:
    WHEN = "never"
elif 1 > 2:
    WHEN = "wrong"
else:
    WHEN = "run"


@subroutine
def pair(n: Number) -> Pair:
    return n + LATER, String(FIRST + SECOND)


class Constants(ARC4Contract):
    @arc4.abimethod
    def all(self, a: UInt64) -> String:
        n, text = pair(a)
        assert n != BIG % 1000, LINE
        return String(LINE) + OTHER + CHOICE + text + WHEN + REPR

    @arc4.abimethod
    def raw(self, a: UInt64) -> Bytes:
        return Bytes(RAW) + RAW[1:3] + RAW[::-2]

    @arc4.abimethod
    def numbers(self, a: BigUInt) -> BigUInt:
        return a % BIG + MASK * TWO + (BIG - 1 if a < MASK else BIG)


LATER = 41
