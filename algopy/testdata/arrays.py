import typing

from algopy import Account, Array, ARC4Contract, BigUInt, Bytes, FixedArray, GlobalState, ImmutableArray, String, Struct, UInt64, arc4, log, subroutine, uenumerate, urange, zero_bytes


class Cell(Struct):
    on: bool
    value: UInt64


class Row(Struct):
    name: String
    cells: Array[Cell]


@subroutine
def push(a: Array[UInt64], n: UInt64) -> UInt64:
    a.append(n)
    return a.length


@subroutine
def doubled(a: Array[UInt64], by: UInt64) -> None:
    a += a
    if by:
        a += (by,)


@subroutine
def both(pair: tuple[Array[UInt64], Array[bool]], on: bool) -> None:
    pair[0].append(UInt64(8))
    pair[1].append(on)


@subroutine
def total(a: ImmutableArray[UInt64]) -> UInt64:
    sum = UInt64(0)
    for x in a:
        sum += x
    return sum


@subroutine
def filled(n: UInt64) -> Array[bool]:
    out = Array[bool]()
    for i in urange(n):
        out.append(i % 3 == 0)
    return out


class Arrays(ARC4Contract):
    def __init__(self) -> None:
        self.kept = Array((UInt64(4), UInt64(5)))
        self.grid = GlobalState(FixedArray[Cell, typing.Literal[3]])

    @arc4.abimethod
    def words(self, a: Array[UInt64], i: UInt64, n: UInt64) -> Array[UInt64]:
        if n == 0:
            return a + (a[i], n)
        a[i] += n
        a[a.length - 1] = push(a, n)
        b = a.copy()
        b.extend(a)
        b += (n, i)
        last = b.pop()
        assert last == i and b != a
        return b

    @arc4.abimethod
    def flags(self, a: Array[bool], b: FixedArray[bool, typing.Literal[10]], i: UInt64) -> tuple[Array[bool], bool, FixedArray[bool, typing.Literal[10]]]:
        b[i] = not b[i]
        a.append(b[9])
        a.extend(b)
        a.extend(filled(i))
        if i < 5:
            a.pop()
            a[i] = a[i + 1]
        return a.copy(), a[a.length - 1], b.copy()

    @arc4.abimethod
    def texts(self, a: Array[String], i: UInt64, s: String) -> tuple[String, Array[String]]:
        old = a[i]
        a[i] = s + old
        a.append(s)
        a.extend((old, String("end")))
        b = a.pop()
        a.extend(a)
        return b + a[0], a.copy()

    @arc4.abimethod
    def large(self, a: Array[BigUInt], b: FixedArray[Account, typing.Literal[3]], i: UInt64) -> tuple[BigUInt, Account]:
        a.append(a[i] + 1)
        a[0] = a[a.length - 1] * 2
        assert b.length == 3
        b[i % 3] = b[2]
        return a[i] + a[0], b[0]

    @arc4.abimethod
    def frozen(self, a: ImmutableArray[UInt64], i: UInt64) -> tuple[ImmutableArray[UInt64], UInt64]:
        b = a.append(i).replace(i, UInt64(77))
        if a:
            a = a.pop() + b
        return a + (i, i), total(b)

    @arc4.abimethod
    def nested(self, a: Array[Row], i: UInt64, j: UInt64) -> Array[Row]:
        if i > 9:
            i, j = i % a.length, j % a[i % a.length].cells.length
        a[i].cells[j].value += i
        a[i].cells[j].on = not a[i].cells[0].on
        a[i].name += "-"
        a[i].cells.append(Cell(on=True, value=j))
        a.append(a[0].copy())
        if j == 1:
            row = a.pop()
            row.name = String("popped")
            a[0] = row.copy()
        return a

    @arc4.abimethod
    def stored(self, i: UInt64, v: UInt64) -> UInt64:
        if not self.grid:
            self.grid.value = zero_bytes(FixedArray[Cell, typing.Literal[3]])
        self.grid.value[i].value = v
        self.grid.value[2].on = v > 5
        self.kept[i] = v
        self.kept.append(self.grid.value[1].value)
        if self.kept.length > 5:
            self.kept = Array((v, v))
        return self.kept.length + total(self.kept.freeze())

    @arc4.abimethod
    def loops(self, a: Array[UInt64], b: FixedArray[bool, typing.Literal[3]]) -> tuple[UInt64, String]:
        sum = UInt64(0)
        text = String()
        for i, x in uenumerate(a):
            if x == 7:
                continue
            sum += i * (x % 1000)
        for x in reversed(a):
            sum = sum * 3 + x % 5
            if x == 8:
                break
        for flag in b:
            text += "1" if flag else "0"
        return sum, text

    @arc4.abimethod
    def encoded(self, a: arc4.DynamicArray[arc4.UInt16], b: arc4.StaticArray[arc4.String, typing.Literal[3]], i: UInt64) -> arc4.DynamicArray[arc4.UInt16]:
        assert b[i] != b[2], "same"
        a[i] = arc4.UInt16(b[i].native.bytes.length)
        a.append(arc4.UInt16(i))
        b[0] = arc4.String("new")
        both = a + arc4.StaticArray(arc4.UInt16(1), arc4.UInt16(2))
        native = both.to_native(arc4.UInt16)
        return both if native.length > 5 else a

    @arc4.abimethod
    def order(self, a: Array[UInt64], i: UInt64) -> Array[UInt64]:
        a[push(a, i) - 2] = push(a, UInt64(3))
        if i > 20:
            i = UInt64(1)
        a[i] += push(a, UInt64(4))
        a.append(push(a, UInt64(5)))
        return a

    @arc4.abimethod
    def raw(self, a: FixedArray[UInt64, typing.Literal[3]], b: Bytes) -> tuple[Bytes, UInt64]:
        c = FixedArray[UInt64, typing.Literal[3]]((a[2], a[1], a[0]))
        d = FixedArray[UInt64, typing.Literal[3]].full(a[1])
        assert c != a or c == d, "equal"
        return arc4.encode(a) + arc4.encode(c.freeze()), d[0] + c[1]

    @arc4.abimethod
    def mixed(self, a: Array[UInt64], b: Array[bool], c: FixedArray[String, typing.Literal[2]], d: ImmutableArray[UInt64], e: arc4.DynamicArray[arc4.UInt64]) -> tuple[Array[UInt64], Array[bool], Array[String]]:
        doubled(a, d.length)
        both((a, b), a[-1] > 5)
        if d.length < 4:
            log(FixedArray[UInt64, typing.Literal[3]](d))
        texts = Array(c)
        texts.extend(c)
        both_kinds = ImmutableArray(a) + d + (UInt64(1),)
        log(both_kinds, a + d, e.to_native(UInt64), texts)
        for i, x in uenumerate(reversed(d)):
            log(i, x)
        for number in reversed(e):
            log(number)
        b += b
        return a.copy(), b.copy(), texts.copy()

    @arc4.abimethod
    def compared(self, a: Array[UInt64], b: Array[UInt64], c: Cell) -> bool:
        d = (a.copy(), b.copy())
        assert (a, b) != (b, a) or a == b, "same"
        d[0].append(UInt64(1))
        d[0][0] = d[1][-1]
        c.on = c == Cell(c.on, UInt64(4))
        return d[0] == a or c.on
