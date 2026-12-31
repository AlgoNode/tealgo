import typing

from algopy import Array, ARC4Contract, Box, BoxMap, FixedBytes, String, Struct, UInt64, arc4, log, subroutine, uenumerate


class Row(Struct):
    size: UInt64
    tags: Array[UInt64]
    name: String


class Inner(arc4.Struct):
    small: arc4.DynamicArray[arc4.UInt16]
    note: arc4.DynamicBytes
    end: arc4.UInt8


class Shelf(Struct):
    first: UInt64
    numbers: Array[UInt64]
    label: String
    inner: Inner
    rows: Array[Row]
    last: UInt64


class Fixed(Struct, frozen=True):
    a: UInt64
    b: bool


class Named(Struct, frozen=True):
    a: UInt64
    name: String


class Notes(typing.NamedTuple):
    number: UInt64
    marks: Array[UInt64]


class Holder(Struct):
    first: UInt64
    notes: Notes
    last: String


class Trio(typing.NamedTuple):
    x: UInt64
    y: UInt64
    z: UInt64


@subroutine
def longer(a: Array[UInt64]) -> UInt64:
    a.append(UInt64(7))
    return a.length


@subroutine
def shown(x: UInt64) -> UInt64:
    log(x)
    return x


@subroutine
def three(x: UInt64, y: UInt64, z: UInt64) -> UInt64:
    return x * 100 + y * 10 + z


class Shelves(ARC4Contract):
    def __init__(self) -> None:
        self.shelf = Box(Shelf)
        self.notes = Box(Notes)
        self.holder = Box(Holder)
        self.map = BoxMap(UInt64, Shelf, key_prefix="m")
        self.pages = Box(Array[FixedBytes[typing.Literal[600]]])
        self.fixed = Box(Array[Fixed])
        self.names = Box(Array[String])
        self.named = Box(Array[Named])
        self.state = Array[UInt64]()
        self.turn = UInt64(0)

    @subroutine
    def empty(self, a: UInt64) -> Shelf:
        return Shelf(
            last=a + 2,
            numbers=Array[UInt64]((a, a)),
            label=String("label"),
            inner=Inner(arc4.DynamicArray[arc4.UInt16](), arc4.DynamicBytes(b"n"), arc4.UInt8(9)),
            rows=Array[Row]((Row(a, Array[UInt64](), String("r")), Row(a, Array[UInt64](), String("s")))),
            first=a,
        )

    @subroutine
    def next(self) -> UInt64:
        """changes the box and the state, and returns 0, 1, 0, 1"""
        self.turn += 1
        log(b"next", self.turn)
        self.shelf.value.first += 1
        self.state.append(self.turn)
        return self.turn % 2

    @arc4.abimethod
    def numbers(self, a: UInt64, more: Array[UInt64]) -> tuple[UInt64, UInt64, Shelf]:
        if not self.shelf or self.shelf.value.numbers.length > 40:
            self.shelf.value = self.empty(a)
        self.shelf.value.numbers.append(a)
        self.shelf.value.numbers.extend(more)
        self.shelf.value.numbers += (a, UInt64(3))
        self.shelf.value.numbers += more
        last = self.shelf.value.numbers.pop()
        self.shelf.value.inner.small.append(arc4.UInt16(a % 60000))
        self.shelf.value.inner.note.extend((arc4.Byte(1), arc4.Byte(2)))
        if a % 3 == 0:
            last += self.shelf.value.inner.small.pop().as_uint64()
            self.shelf.value.inner.note.pop()
        self.shelf.value.rows[0].tags.append(a)
        if a % 4 == 0:
            self.shelf.value.rows.append(Row(a, more.copy(), String("new")))
        return last, self.shelf.value.last, self.shelf.value.copy()

    @arc4.abimethod
    def in_map(self, key: UInt64, a: UInt64) -> tuple[UInt64, String]:
        key %= 3
        if key not in self.map:
            self.map[key] = self.empty(a)
        self.map[key].numbers.append(a)
        if a > 5:
            self.map[key].numbers.pop()
            self.map[key].numbers.pop()
        self.map[key].rows[-1].name += "x"
        self.map[key].rows[0].tags.extend(self.map[key].numbers)
        return self.map[key].numbers.length + self.map[key].rows[0].tags.length, self.map[key].rows[0].name

    @arc4.abimethod
    def large(self, a: UInt64) -> tuple[UInt64, UInt64]:
        if not self.pages:
            self.pages.value = Array[FixedBytes[typing.Literal[600]]]()
        self.pages.value.append(FixedBytes[typing.Literal[600]]())
        self.pages.value.append(FixedBytes[typing.Literal[600]]())
        if self.pages.length > 4800:
            last = self.pages.value.pop()
            assert last.length == 600
        return self.pages.value.length, self.pages.length

    @arc4.abimethod
    def order(self, a: UInt64) -> tuple[Shelf, Array[UInt64]]:
        self.shelf.value = self.empty(a)
        self.state = Array[UInt64]((a, a, a, a))
        self.turn = UInt64(0)
        self.shelf.value.numbers[self.next()] = self.next()
        self.shelf.value.numbers[self.next()] += self.next()
        self.shelf.value.numbers.append(self.next())
        self.shelf.value.numbers += (self.next(), self.next())
        self.turn = UInt64(1)
        self.state = Array[UInt64]((a, a))  # a state has at most 128 bytes
        self.shelf.value.rows[self.next()].name = String("lost")
        self.turn = UInt64(1)
        self.shelf.value.rows[self.next()].tags.append(self.next())
        self.state[self.next()] = self.next()
        self.state[self.next()] += self.next()
        self.state.append(self.next())
        self.state += (self.next(), self.next())
        return self.shelf.value.copy(), self.state.copy()

    @arc4.abimethod
    def own(self, a: Array[UInt64], b: UInt64) -> tuple[Array[UInt64], UInt64]:
        b += three(z=shown(b + 1), x=shown(b + 2), y=shown(b + 3))
        trio = Trio(z=shown(b + 1), x=shown(b + 2), y=shown(b + 3))
        trio = trio._replace(z=shown(b + 4), x=shown(b + 5))
        row = Row(name=String("a"), size=shown(b + 6), tags=Array[UInt64]((shown(b + 7),)))
        a[longer(a) - 2] = trio.x * trio.y + trio.z
        a.append(longer(a))
        a += (longer(a), longer(a))
        return a.copy(), row.size + row.tags[0]

    @arc4.abimethod
    def loops(self, a: UInt64) -> UInt64:
        total = UInt64(0)
        self.fixed.value = Array[Fixed]((Fixed(a, True), Fixed(a + 1, a > 4), Fixed(a, False)))
        self.names.value = Array[String]((String("a"), String("bc"), String()))
        self.named.value = Array[Named]((Named(a, String("a")), Named(a, String("bc"))))
        self.shelf.value = self.empty(a)
        for one in self.fixed.value:
            log(one)
            total += one.a  # before the write, see "PuyaPy reads late" in docs/ALGOPY.md
            self.fixed.value[2] = Fixed(total, True)
        for i, name in uenumerate(self.names.value):
            log(name, i)
            self.names.value[1] = String("changed")
        for pair in self.named.value:
            log(pair.a, pair.name)
            total += 1
        for number in reversed(self.shelf.value.numbers):
            total += number
            self.shelf.value.numbers[0] = UInt64(5)
            self.shelf.value.label += "?"
        for number in self.shelf.value.numbers:
            log(number)
            if a == 6:
                self.shelf.value.numbers.pop()
        return total

    @arc4.abimethod
    def notes_only(self, a: UInt64) -> tuple[UInt64, UInt64]:
        """A NamedTuple is read as a whole, and so is what is inside of it."""
        if a % 4 == 0:
            self.notes.value = Notes(a, Array[UInt64]((a, a + 1)))
        self.notes.value.marks.append(a)
        self.notes.value.marks.extend((a, a))
        for mark in self.notes.value.marks:
            log(mark)
            self.notes.value.marks.append(mark)
        return self.notes.value.marks[a % 9], self.notes.value.marks.pop()

    @arc4.abimethod
    def held(self, a: UInt64) -> tuple[UInt64, UInt64, UInt64]:
        if a % 4 == 0:
            self.holder.value = Holder(a, Notes(a, Array[UInt64]((a, a + 1))), String("end"))
        self.holder.value.notes.marks.append(a)
        self.holder.value.notes.marks[a % 5] = a + 2
        self.holder.value.notes.marks[a % 3] += 5
        for mark in self.holder.value.notes.marks:
            log(mark)
            self.holder.value.notes.marks[self.holder.value.notes.marks.length - 1] = UInt64(77)
        return self.holder.value.notes.marks.pop(), self.holder.value.notes.number, self.holder.value.notes.marks.length
