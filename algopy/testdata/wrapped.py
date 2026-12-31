from algopy import ARC4Contract, OnCompleteAction, Txn, UInt64, arc4, log


class Wrapped(ARC4Contract):
    """Runs its own steps before and after the router."""

    def __init__(self) -> None:
        log("init")
        self.calls = UInt64(0)

    def approval_program(self) -> bool:
        log("before")
        self.calls += 1
        if Txn.on_completion == OnCompleteAction.OptIn:
            return self.calls > 2
        done = super().approval_program()
        log("after", self.calls)
        return done and self.calls % 5 != 0

    def clear_state_program(self) -> bool:
        return self.calls > 3

    @arc4.abimethod
    def add(self, a: UInt64, b: UInt64) -> UInt64:
        self.calls += a % 3
        return a % 1000 + b % 1000

    @arc4.abimethod
    def nothing(self) -> None:
        pass


class More(Wrapped):
    def approval_program(self) -> bool:
        log("more")
        return super().approval_program()


class Closed(ARC4Contract):
    """Never calls the router."""

    def approval_program(self) -> bool:
        if Txn.num_app_args < 2:
            return Txn.application_id == 0
        return Txn.application_args(1).length % 4 == 0

    @arc4.abimethod
    def odd(self, a: UInt64) -> UInt64:
        return a
