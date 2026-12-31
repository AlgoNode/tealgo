import typing

from algopy import (
    Account,
    ARC4Contract,
    BigUInt,
    Bytes,
    GlobalMap,
    GlobalState,
    LocalMap,
    LocalState,
    StateTotals,
    String,
    Txn,
    UInt64,
    arc4,
    subroutine,
)


class Pair(typing.NamedTuple):
    first: UInt64
    second: String


@subroutine
def raised(of: GlobalState[UInt64], by: UInt64) -> UInt64:
    of.value += by
    return of.value


class State(ARC4Contract, state_totals=StateTotals(global_uints=10, global_bytes=12, local_uints=6, local_bytes=6)):
    """Every form of the global and the local state."""

    def __init__(self) -> None:
        self.number = GlobalState(UInt64(7), description="starts with a value")
        self.text = GlobalState(String, key=b"\xfftext")
        self.pair = GlobalState(Pair)
        self.plain = (UInt64(1), Bytes(b"two"), True)
        self.big = BigUInt(5)
        self.mine = LocalState(UInt64, key="m", description="of one account")
        self.note = LocalState(Pair)
        self.scores = GlobalMap(UInt64, UInt64)
        self.names = GlobalMap(String, Pair, key_prefix="n")
        self.votes = LocalMap(Pair, bool, key_prefix=b"")
        self.bigs = LocalMap(BigUInt, BigUInt)

    @arc4.abimethod
    def numbers(self, a: UInt64) -> tuple[UInt64, bool, UInt64]:
        value, exists = self.number.maybe()
        if a > 1000:
            del self.number.value
        elif not self.number:
            self.number.value = a
        else:
            self.number.value //= 2
        return value, exists, self.number.get(UInt64(3))

    @arc4.abimethod
    def add(self, a: UInt64) -> UInt64:
        return raised(self.number, a) + raised(GlobalState(UInt64, key="number"), UInt64(1))

    @arc4.abimethod
    def texts(self, a: String) -> String:
        before = self.text.get(String("none"))
        if a == "x":
            del self.text.value
            return before + self.text.value
        self.text.value = a
        return before + self.text.value

    @arc4.abimethod
    def pairs(self, a: UInt64, b: String) -> Pair:
        old = self.pair.get(Pair(a, b))
        if a == 5:
            del self.pair.value
        else:
            self.pair.value = Pair(second=b, first=a)
        now, exists = self.pair.maybe()
        assert not exists or now.first == a, "stored"
        return old

    @arc4.abimethod
    def gone(self, a: UInt64) -> UInt64:
        if a == 5:
            del self.pair.value
        now, exists = self.pair.maybe()
        return now.first + a

    @arc4.abimethod
    def tuple_state(self, a: UInt64) -> tuple[UInt64, Bytes, bool]:
        self.plain = (self.plain[0] + a, self.plain[1], not self.plain[2])
        self.big = self.big * a + 1
        return self.plain

    @arc4.abimethod
    def large(self) -> BigUInt:
        return self.big

    @arc4.baremethod(allow_actions=["OptIn"])
    def join(self) -> None:
        self.mine[Txn.sender] = UInt64(1)

    @arc4.abimethod(allow_actions=["OptIn", "NoOp"])
    def local(self, a: UInt64, b: String) -> UInt64:
        if a == 1:
            del self.mine[Txn.sender]
        before, exists = self.mine.maybe(Txn.sender)
        if exists:
            self.mine[0] += a
        elif Txn.sender in self.note:
            assert self.note[Txn.sender].second != "x", "an x"
        self.note[Txn.sender] = Pair(a, b)
        return before + self.mine.get(0, default=UInt64(9))

    @arc4.abimethod
    def other(self, who: Account) -> UInt64:
        return self.mine[who]

    @arc4.abimethod
    def scored(self, a: UInt64, b: UInt64) -> UInt64:
        key = a % 3
        if key in self.scores:
            self.scores[key] += b
        else:
            self.scores[key] = b
        if b == 7:
            del self.scores[key]
        assert self.scores.key_prefix == b"scores"
        return self.scores[UInt64(1)] + self.scores.get(UInt64(2), default=a)

    @arc4.abimethod
    def named(self, a: String, b: UInt64) -> tuple[Pair, bool]:
        assert a.bytes.length < 9, "too long"
        found = self.names.maybe(a)
        if found[1]:
            self.names.state(a).value = Pair(found[0].first + 1, found[0].second + a)
        elif b != 8:
            self.names[a] = Pair(b, a)
        return self.names[a], found[1]

    @arc4.abimethod
    def voted(self, a: UInt64, b: String) -> bool:
        assert b.bytes.length < 9, "too long"
        key = Pair(a % 2, b)
        was = (Txn.sender, key) in self.votes
        self.votes[Txn.sender, key] = a > 1 or not self.votes.get(Txn.sender, key, default=False)
        self.bigs[0, BigUInt(a % 2)] = self.bigs.get(Txn.sender, BigUInt(a % 2), default=BigUInt(1)) * 1000
        state = self.votes.state(key)
        if a == 8:
            del state[Txn.sender]
            assert Txn.sender not in state
            assert self.bigs[0, BigUInt(1)] > 5, "small"
        return was and state[0]
