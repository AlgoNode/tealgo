import algopy
from algopy import ARC4Contract, GlobalState, String, UInt64, arc4, subroutine

MOST = 10 * 100
STEP = 1


@subroutine
def smaller(a: UInt64, b: UInt64) -> UInt64:
    return a if a < b else b


class Counter(ARC4Contract, name="CounterApp"):
    def __init__(self) -> None:
        self.count = UInt64(0)
        self.limit = GlobalState(UInt64(MOST), key="max", description="count stops here")
        self.last = GlobalState(String, key=b"\xffl")
        self.open = True

    @arc4.abimethod(create="require", allow_actions=["NoOp", "OptIn"])
    def create(self, start: UInt64) -> None:
        self.count = start

    @arc4.abimethod
    def add(self, by: UInt64, who: String) -> UInt64:
        assert self.open, "closed"
        assert who and by >= STEP, "who and how much"
        self.count += by
        self.count = smaller(self.count, b=self.limit.value)
        self.last.value = who
        return self.count

    @arc4.abimethod(readonly=True, name="get")
    def read(self) -> UInt64:
        return self.count

    @arc4.abimethod
    def last_or(self, other: String) -> String:
        return self.last.get(other)

    @arc4.abimethod
    def reset(self, down_to: UInt64, forget: bool) -> bool:
        turns = UInt64(0)
        while self.count > down_to:
            self.count -= self.count // 3 + 1
            turns += 1
            if turns == 20:
                break
        else:
            turns = UInt64(0)
        if forget and self.last:
            del self.last.value
        elif not forget:
            self.open = not self.open
        return turns == 0 and 0 < down_to < MOST

    @arc4.abimethod
    def wire(self, a: arc4.UInt64, s: arc4.String) -> arc4.String:
        assert a == arc4.UInt64(7) or a.native % 2 == 0, "odd"
        return arc4.String(s.native + "!" + algopy.String("?"))

    @arc4.baremethod(allow_actions=["DeleteApplication"])
    def delete(self) -> None:
        assert self.count == 0, "still counting"
