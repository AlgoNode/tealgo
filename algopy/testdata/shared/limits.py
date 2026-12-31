import typing

from algopy import Struct, UInt64, arc4, subroutine

__all__ = ["LIMIT", "Pair"]
__all__ += ["Entry", "capped"]

LIMIT = 40 + 2
HIDDEN = 7


class Pair(typing.NamedTuple):
    first: UInt64
    second: UInt64


class Entry(arc4.Struct):
    owner: arc4.Address
    amount: arc4.UInt64


class Point(Struct):
    x: UInt64


@subroutine
def capped(a: UInt64) -> UInt64:
    return a if a < LIMIT else UInt64(LIMIT)
