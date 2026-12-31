import typing

import shared
import shared.deep.sums
import shared.deep.sums as sums
import shared.limits as limits
from algopy import ARC4Contract, UInt64, arc4, log, subroutine
from shared import *
from shared import limits as bounds
from shared.deep import turns

if typing.TYPE_CHECKING:
    from shared.limits import Entry as Row

HERE = shared.LIMIT + turns.EVERY


@subroutine
def double(a: UInt64) -> UInt64:
    log("here")
    return a * 4


class Point(typing.NamedTuple):
    y: UInt64
    p: Pair


class Modules(ARC4Contract):
    """Takes names from other files."""

    @arc4.abimethod
    def constants(self) -> tuple[UInt64, UInt64, UInt64]:
        log(NAME, shared.NAME, sep="/")
        return UInt64(HERE), UInt64(LIMIT + bounds.HIDDEN), UInt64(limits.HIDDEN)

    @arc4.abimethod
    def functions(self, a: UInt64) -> UInt64:
        a = a % 1000
        return double(a) + twice(a) + sums.double(a) + shared.deep.sums.double(a) + capped(a)

    @arc4.abimethod
    def circle(self, a: UInt64) -> UInt64:
        return turns.up(a)

    @arc4.abimethod
    def pairs(self, a: UInt64, b: UInt64) -> UInt64:
        return total(Pair(a % 100, second=b % 100)) + total(shared.Pair(second=a % 7, first=UInt64(1)))

    @arc4.abimethod
    def records(self, e: Entry, p: Point) -> Entry:
        from shared.limits import Entry as Again

        e.amount = arc4.UInt64(e.amount.as_uint64() // 2 + p.y // 2 + p.p.first // 8)
        return Again(e.owner, e.amount)

    @arc4.abimethod
    def types(self, e: Entry, x: limits.Point) -> "Row":
        return Entry(e.owner, arc4.UInt64(x.x))
