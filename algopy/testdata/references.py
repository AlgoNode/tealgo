import typing

from algopy import Account, Array, ARC4Contract, BigUInt, Bytes, FixedArray, ImmutableArray, ImmutableFixedArray, ReferenceArray, Struct, UInt64, arc4, log, subroutine, uenumerate, urange


class Pair(Struct, frozen=True):
    a: UInt64
    on: bool


class Entry(typing.NamedTuple):
    who: Account
    much: BigUInt
    on: bool


@subroutine
def filled(count: UInt64) -> ReferenceArray[UInt64]:
    out = ReferenceArray[UInt64]()
    for i in urange(count):
        out.append(i * 3)
    return out


@subroutine
def longer(a: ReferenceArray[UInt64]) -> UInt64:
    a.append(UInt64(7))
    return a.length


@subroutine
def sort(a: ReferenceArray[UInt64], left: UInt64, right: UInt64) -> None:
    """sorts a part of the array, and calls itself for the smaller parts"""
    low = left
    high = right
    middle = a[(left + right) // 2]
    while low <= high:
        while a[low] < middle:
            low += 1
        while a[high] > middle:
            high -= 1
        if low <= high:
            a[low], a[high] = a[high], a[low]
            low += 1
            if high == 0:
                break
            high -= 1
    if left < high:
        sort(a, left, high)
    if low < right:
        sort(a, low, right)


class References(ARC4Contract):
    @arc4.abimethod
    def basics(self, a: UInt64, i: UInt64) -> tuple[ImmutableArray[UInt64], UInt64]:
        x = ReferenceArray((a, a + 1))
        assert x, "empty"
        x[i % 4] = UInt64(9)
        x.extend(filled(i % 10))
        y = x.copy()
        y.append(a)
        last = x.pop()
        x[-1] += last
        return x.freeze(), y[i] + y.length

    @arc4.abimethod
    def full(self, more: UInt64) -> UInt64:
        x = filled(UInt64(62))
        for _i in urange(3):
            x.extend(x.freeze())
        x.extend(filled(more % 20))
        return x[-1] + x.length

    @arc4.abimethod
    def emptied(self, a: UInt64) -> UInt64:
        x = filled(a % 6)
        for _i in urange(3):
            x.pop()
        return x.length

    @arc4.abimethod
    def order(self, a: UInt64) -> Array[UInt64]:
        x = ReferenceArray((a, a))
        x.append(longer(x))
        x.extend((longer(x), a))
        x[longer(x) - 1] = longer(x)
        x[longer(x) - 1] += longer(x)
        return Array[UInt64](x)

    @arc4.abimethod
    def loops(self, a: UInt64) -> UInt64:
        total = UInt64(0)
        x = filled(a % 8)
        for v in x:
            log(v)
            x.append(v)
            x[a % 3] = a
        for i, v in uenumerate(reversed(x)):
            total += i * (v % 1000)
            x[0] = i
        for v in reversed(x):
            if a == 5:
                x.pop()
                x.pop()
            total += v % 1000
        return total

    @arc4.abimethod
    def bools(self, a: Bytes, more: tuple[bool, bool]) -> tuple[ImmutableArray[bool], Array[bool], UInt64]:
        x = ReferenceArray[bool]()
        for part in a:
            x.append(part == b"m" or part == b"\x00")
        x.extend(more)
        z = ReferenceArray[arc4.Bool]()
        z.append(arc4.Bool(more[1]))
        out = Array[bool]((True,))
        out.extend(x)
        packed = arc4.DynamicArray[arc4.Bool]()
        packed.extend(z)
        assert packed[0] == more[1], "bit"
        return x.freeze(), out.copy(), x.length

    @arc4.abimethod
    def records(self, who: Account, much: BigUInt, some: Array[Pair], fixed: FixedArray[UInt64, typing.Literal[3]]) -> tuple[ImmutableArray[Entry], UInt64, bool]:
        x = ReferenceArray[Entry]()
        x.append(Entry(who, much, True))
        x.append(x[0]._replace(on=False))
        y = ReferenceArray(some)
        y.extend(some)
        z = ReferenceArray(fixed)
        total = UInt64(0)
        for v in z:
            total += v % 1000
        for pair in y:
            total += pair.a % 1000 if pair.on else UInt64(1)
        return x.freeze(), total, y[1].on

    @arc4.abimethod
    def sorted(self, a: Array[UInt64]) -> ImmutableArray[UInt64]:
        x = ReferenceArray(a)
        if x.length:
            sort(x, UInt64(0), x.length - 1)
        return x.freeze()

    @arc4.abimethod
    def lengths(self, a: UInt64, b: arc4.Tuple[arc4.UInt64, arc4.UInt64]) -> tuple[FixedArray[UInt64, typing.Literal[2]], ImmutableArray[arc4.UInt64]]:
        x: FixedArray[UInt64, typing.Literal[2]] = FixedArray((a, a + 1))
        y: ImmutableFixedArray[UInt64, typing.Literal[2]] = ImmutableFixedArray(x)
        assert y == x.freeze() and y != ImmutableFixedArray[UInt64, typing.Literal[2]].full(a), "copy"
        z = ReferenceArray[arc4.UInt64]()
        z.extend(b)
        return x.copy(), ImmutableArray(b) + z
