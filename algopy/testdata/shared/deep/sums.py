from algopy import UInt64, log, subroutine

from ..limits import HIDDEN, Pair
from . import turns


@subroutine
def double(a: UInt64) -> UInt64:
    log("double")
    return a * 2


@subroutine
def total(p: Pair) -> UInt64:
    return p.first + p.second + HIDDEN + turns.EVERY
