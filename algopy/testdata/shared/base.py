"""Base classes for the example family.py."""

from abc import ABC, abstractmethod

from algopy import ARC4Contract, Bytes, GlobalState, StateTotals, String, UInt64, arc4, log, subroutine


class Root(ARC4Contract, ABC, state_totals=StateTotals(global_uints=9)):
    """The first class."""

    note: Bytes

    def __init__(self) -> None:
        log("Root")
        super().__init__()
        self.count = UInt64(1)
        self.set_up()

    @subroutine
    def set_up(self) -> None:
        log("Root.set_up")

    @subroutine
    def step(self, by: UInt64) -> UInt64:
        log("Root.step")
        self.count += by
        return self.count

    @abstractmethod
    @subroutine
    def kind(self) -> String: ...

    @arc4.abimethod
    def move(self, by: UInt64) -> UInt64:
        """Moves on.

        Args:
            by: how far
        """
        return self.step(by)

    @arc4.abimethod(readonly=True)
    def name(self) -> String:
        return self.kind() + "!"

    @arc4.baremethod(allow_actions=["OptIn"])
    def join(self) -> None:
        log("Root.join")


class Left(Root):
    def __init__(self) -> None:
        log("Left")
        super().__init__()
        self.left = GlobalState(UInt64(5), key="L", description="left")

    @subroutine
    def step(self, by: UInt64) -> UInt64:
        log("Left.step")
        return super().step(by * 2) + self.left.value

    @arc4.abimethod
    def only_left(self) -> UInt64:
        self.left.value += 1
        return self.left.value


class Right(Root):
    def __init__(self) -> None:
        log("Right")
        super().__init__()
        self.right = String("r")

    @subroutine
    def step(self, by: UInt64) -> UInt64:
        log("Right.step")
        self.right += "+"
        return super().step(by + 1)

    @subroutine
    def kind(self) -> String:
        return self.right
