import typing

from algopy import ARC4Contract, Array, GlobalState, String, UInt64, arc4, log, subroutine
from shared import base
from shared.base import Left, Right


class Counted(ARC4Contract):
    """Is mixed into others."""

    def __init__(self) -> None:
        log("Counted")
        super().__init__()
        self.calls = UInt64(0)

    @subroutine
    def note_call(self) -> None:
        self.calls += 1

    @subroutine
    def fill(self, a: Array[UInt64], n: UInt64) -> None:
        log(n)

    @arc4.abimethod
    def filled(self, n: UInt64) -> Array[UInt64]:
        a = Array[UInt64]()
        self.fill(a, n)
        return a


class Family(Left, Right, Counted):
    """Inherits from three."""

    def __init__(self) -> None:
        log("Family")
        super().__init__()
        self.last = GlobalState(UInt64)

    @subroutine
    def set_up(self) -> None:
        super().set_up()
        log("Family.set_up")

    @typing.override
    @subroutine
    def fill(self, a: Array[UInt64], number: UInt64) -> None:
        super().fill(a, number)
        a.append(number)
        a.append(self.calls)

    @arc4.abimethod
    def both(self, by: UInt64) -> tuple[UInt64, UInt64]:
        by = by % 100
        self.note_call()
        first = Right.step(self, by)
        self.last.value = first
        return first, self.step(by)

    @arc4.abimethod(allow_actions=["NoOp", "CloseOut"])
    def ends(self) -> String:
        base.Root.set_up(self)
        return super().name()


class Alone(Right):
    @arc4.abimethod
    def move(self, by: UInt64) -> UInt64:
        self.note = self.right.bytes + b"n"
        return super().move(by % 50) + self.note.length
