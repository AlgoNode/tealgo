"""What published contracts write, beside the forms of the other examples."""

import typing

from algopy import (
    Account,
    ARC4Contract,
    Array,
    Box,
    BoxMap,
    Bytes,
    FixedArray,
    GlobalMap,
    GlobalState,
    StateTotals,
    String,
    Struct,
    Txn,
    UInt64,
    arc4,
    log,
    op,
    subroutine,
    uenumerate,
)

Empty = arc4.StaticArray[arc4.Byte, typing.Literal[0]]
Bits = arc4.StaticArray[arc4.Bool, typing.Literal[0]]
Key = arc4.StaticArray[arc4.Byte, typing.Literal[4]]

LIMIT = 5
DOUBLE = LIMIT * 2
LIMIT = 7  # functions see this one, also those above it


class Moved(arc4.Struct):
    key: Key
    amount: arc4.UInt64
    note: arc4.DynamicBytes


class Outer(arc4.Struct):
    number: arc4.UInt64
    moved: Moved


class Marked(arc4.Struct):
    first: arc4.UInt64
    nothing: Empty
    text: arc4.DynamicBytes


class Row(Struct):
    number: UInt64
    items: Array[UInt64]


@subroutine
def total(moved: Moved, times: UInt64) -> UInt64:
    out = moved.amount.as_uint64()
    for b in moved.key:
        out += b.as_uint64() * times
    return out


@subroutine
def raise_by(moved: Moved, more: UInt64) -> UInt64:
    moved.amount = arc4.UInt64(moved.amount.as_uint64() + more)
    return moved.amount.as_uint64()


@subroutine
def first_two(row: Row) -> typing.Tuple[UInt64, UInt64]:
    return row.items[0], row.items[1]


class Openable(ARC4Contract):
    """The contracts below give open and value other parameters."""

    owner: GlobalState[Account]
    "This text belongs to owner, as tools understand it."
    opened: UInt64

    def __init__(self) -> None:
        self.owner = GlobalState(Account)
        self.opened = UInt64(0)

    @arc4.abimethod
    def open(self, times: UInt64) -> UInt64:
        self.owner.value = Txn.sender
        self.opened += times
        return self.opened

    @subroutine
    def value(self) -> UInt64:
        return self.opened


class Published(Openable, state_totals=StateTotals(global_uints=40)):
    level: UInt64

    """A text behind the first statement."""

    def __init__(self) -> None:
        super().__init__()
        self.level = UInt64(3)
        self.members = BoxMap(Account, Empty, key_prefix=b"m")
        self.nothing = GlobalState(Empty)
        self.marked = Box(Marked)
        self.plain = Box(FixedArray[UInt64, typing.Literal[2]])
        self.moves = BoxMap(UInt64, Moved, key_prefix=b"v")
        self.counts = GlobalMap(Moved, UInt64, key_prefix=b"c")

    @arc4.abimethod
    def open(self, times: UInt64, more: UInt64) -> UInt64:  # type: ignore[override]
        return Openable.open(self, times) + more + self.value(more)

    @subroutine
    def value(self, more: UInt64) -> UInt64:  # type: ignore
        return Openable.value(self) * more

    # Arrays of 0 elements: a box that is only there or not.
    @arc4.abimethod
    def join(self, who: Account) -> bool:
        known = who in self.members
        self.members[who] = Empty()
        return known

    @arc4.abimethod
    def leave(self, who: Account) -> bool:
        assert who in self.members, "not a member"
        del self.members[who]
        return who in self.members

    @arc4.abimethod
    def give(self, nothing: Empty) -> Empty:
        self.nothing.value = nothing.copy()
        assert self.nothing.value == nothing
        return self.nothing.value.copy()

    @arc4.abimethod
    def mark(self, first: arc4.UInt64, text: arc4.DynamicBytes, bits: Bits) -> tuple[Marked, UInt64]:
        self.marked.value = Marked(first, Empty(), text.copy())
        n = self.marked.value.nothing.length + bits.length
        for b in self.marked.value.nothing:
            n += b.as_uint64() + 1
        for i, bit in uenumerate(bits):
            n += i + UInt64(1 if bit else 2)
        return self.marked.value.copy(), n + self.marked.value.text.length

    @arc4.abimethod
    def nested(self, many: arc4.DynamicArray[Empty], both: arc4.Tuple[Empty, arc4.String, Empty]) -> tuple[UInt64, arc4.String]:
        return many.length, both[1]

    @arc4.abimethod
    def pick(self, nothing: Empty, at: UInt64) -> arc4.Byte:
        return nothing[at] if at > 3 else arc4.Byte(9)

    # Records that live only for a call need no copies of their parts.
    @arc4.abimethod
    def tell(self, key: Key, amount: arc4.UInt64, note: arc4.DynamicBytes, at: UInt64) -> UInt64:
        arc4.emit(Moved(key, amount, note))
        arc4.emit(Outer(amount, Moved(key, amount, note)))
        arc4.emit("Told", Moved(note=note, key=key, amount=amount), (key, amount))
        log(Moved(key, amount, note).bytes, sep="-")
        self.moves[at] = Moved(key.copy(), amount, note.copy())
        return total(Moved(key, amount, note), at) + total(moved=self.moves[at].copy(), times=at)

    @arc4.abimethod
    def compare(self, key: Key, amount: arc4.UInt64, note: arc4.DynamicBytes, other: Moved) -> tuple[bool, UInt64]:
        self.counts[Moved(key, amount, note)] = UInt64(1)
        assert Moved(key, amount, note) in self.counts, "stored"
        assert Moved(other.key, other.amount, other.note) == other, "different"
        same = op.sha256(Moved(key, amount, note).bytes) == op.sha256(other.bytes)
        return same, self.counts.get(other, default=UInt64(0))

    @arc4.abimethod
    def change(self, key: Key, amount: arc4.UInt64, more: UInt64) -> tuple[UInt64, arc4.UInt64]:
        moved = Moved(key.copy(), amount, arc4.DynamicBytes())
        arc4.emit(Moved(key, amount, moved.note))
        n = raise_by(moved, more)
        arc4.emit(Outer(amount, moved))
        return n, moved.amount

    @arc4.abimethod
    def rows(self, items: Array[UInt64]) -> typing.Tuple[UInt64, UInt64, UInt64]:
        [first, second] = first_two(Row(UInt64(1), items))
        [third, (fourth, fifth)] = (first, (second, items.length))
        for [i, x] in uenumerate(items):
            third += i * x
        return third, fourth, fifth

    @arc4.abimethod
    def limits(self) -> tuple[UInt64, UInt64, String]:
        "The last value of a name counts, but others keep what they took before."
        return UInt64(LIMIT), UInt64(DOUBLE) + self.level, String("ok")

    @arc4.abimethod
    def names(self, mark: Empty, bits: Bits) -> tuple[Bytes, UInt64]:
        return arc4.arc4_signature("names(byte[0],bool[0])(byte[],uint64)"), mark.length + bits.length
