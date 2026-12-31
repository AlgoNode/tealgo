"""What remains of the changes that calls make while a statement runs."""

import typing

from algopy import Array, ARC4Contract, Box, FixedArray, GlobalState, Struct, UInt64, arc4, subroutine, urange


class Row(Struct):
    size: UInt64
    tags: Array[UInt64]


class Shelf(Struct):
    key: UInt64
    row: Row
    rows: Array[Row]


class Point(Struct):
    x: UInt64
    y: UInt64


class Pair(typing.NamedTuple):
    key: UInt64
    row: Row


Points: typing.TypeAlias = FixedArray[Point, typing.Literal[3]]


@subroutine
def shelf(n: UInt64) -> Shelf:
    row = Row(n, Array[UInt64]((UInt64(10), UInt64(20))))
    return Shelf(n, row.copy(), Array[Row]((row.copy(), row.copy())))


@subroutine
def points(n: UInt64) -> Points:
    return Points((Point(n, n), Point(n, n), Point(n, n)))


@subroutine
def push(a: Array[UInt64], n: UInt64) -> UInt64:
    a.append(n)
    return n


@subroutine
def grown(s: Shelf, n: UInt64) -> UInt64:
    s.key += 100
    s.row.size += 100
    s.row.tags.append(n)
    s.rows[0].size += 100
    s.rows[0].tags.append(n)
    return n


@subroutine
def paired(p: Pair, n: UInt64) -> UInt64:
    p.row.size += 100
    p.row.tags.append(n)
    return n


@subroutine
def moved(p: Points, n: UInt64) -> UInt64:
    for i in urange(3):
        p[i].x += 100
        p[i].y += 10
    return n


class Orders(ARC4Contract):
    def __init__(self) -> None:
        self.box = Box(Shelf, key="box")
        self.points = Box(Points, key="points")
        self.state = GlobalState(Points)

    @subroutine
    def grow(self, n: UInt64) -> UInt64:
        return grown_box(self.box, n)

    @subroutine
    def move(self, n: UInt64) -> UInt64:
        self.points.value[1].x += 100
        self.points.value[2].y += 10
        self.state.value[1].x += 100
        self.state.value[2].y += 10
        return n

    @arc4.abimethod
    def arrays(self, i: UInt64, n: UInt64) -> Array[UInt64]:
        i %= 2
        a = Array[UInt64]((UInt64(10), UInt64(20)))
        a[i] += push(a, UInt64(1))
        a[push(a, i)] += 1
        a[push(a, i)] += push(a, UInt64(2))
        a[push(a, i)] = push(a, UInt64(3))
        a[push(a, i)] += a[push(a, UInt64(1))]
        a += (push(a, UInt64(4)),)
        a.extend((push(a, UInt64(5)),))
        a.append(push(a, n))
        return a

    @arc4.abimethod
    def variable(self, i: UInt64, n: UInt64) -> Shelf:
        i %= 2
        s = shelf(n % 1000)
        s.key += grown(s, UInt64(1))
        s.row.size += grown(s, UInt64(2))
        s.row.tags[i] += grown(s, UInt64(3))
        return s

    @arc4.abimethod
    def variable_tags(self, i: UInt64, n: UInt64) -> Shelf:
        i %= 2
        s = shelf(n % 1000)
        s.row.tags[grown(s, i)] = grown(s, UInt64(4))
        s.row.tags.append(grown(s, UInt64(5)))
        s.row.tags += (grown(s, UInt64(6)),)
        return s

    @arc4.abimethod
    def rows(self, i: UInt64, n: UInt64) -> Shelf:
        i %= 2
        s = shelf(n % 1000)
        s.rows[grown(s, i)].size += grown(s, UInt64(7))
        s.rows[grown(s, i)].tags[grown(s, i)] += grown(s, UInt64(8))
        return s

    @arc4.abimethod
    def rows_append(self, i: UInt64, n: UInt64) -> Shelf:
        i %= 2
        s = shelf(n % 1000)
        s.rows[grown(s, i)].tags.append(grown(s, UInt64(9)))
        return s

    @arc4.abimethod
    def rows_set(self, i: UInt64, n: UInt64) -> Shelf:
        i %= 2
        s = shelf(n % 1000)
        s.rows[grown(s, i)] = Row(grown(s, UInt64(1)), Array[UInt64]((n,)))
        s.rows[grown(s, i)].tags.pop()
        return s

    @arc4.abimethod
    def rows_copy(self, i: UInt64, n: UInt64) -> Shelf:
        i %= 2
        s = shelf(n % 1000)
        s.rows[grown(s, UInt64(0))].tags[UInt64(1)] = s.rows[grown(s, i)].size
        s.row = Row(grown(s, UInt64(2)), Array[UInt64]())
        return s

    @arc4.abimethod
    def pairs(self, i: UInt64, n: UInt64) -> Pair:
        i %= 2
        p = Pair(n, Row(n % 1000, Array[UInt64]((n, n))))
        p.row.size += paired(p, UInt64(1))
        p.row.tags[i] += paired(p, UInt64(2)) % 2
        p.row.tags[paired(p, i)] = paired(p, UInt64(3))
        p.row.tags.append(paired(p, UInt64(4)))
        return p

    @arc4.abimethod
    def box_parts(self, i: UInt64, n: UInt64) -> Shelf:
        i %= 2
        self.box.value = shelf(n % 1000)
        self.box.value.key += self.grow(UInt64(1))
        self.box.value.row.size += self.grow(UInt64(2))
        self.box.value.row.tags[i] += self.grow(UInt64(3))
        return self.box.value.copy()

    @arc4.abimethod
    def box_rows(self, i: UInt64, n: UInt64) -> Shelf:
        i %= 2
        self.box.value = shelf(n % 1000)
        self.box.value.rows[self.grow(i)].size += self.grow(UInt64(4))
        self.box.value.rows[self.grow(i)].tags[self.grow(i)] += self.grow(UInt64(5))
        return self.box.value.copy()

    @arc4.abimethod
    def box_set(self, i: UInt64, n: UInt64) -> Shelf:
        i %= 2
        self.box.value = shelf(n % 1000)
        self.box.value.rows[self.grow(i)].tags[self.grow(i)] = self.grow(UInt64(6))
        return self.box.value.copy()

    @arc4.abimethod
    def box_arrays(self, i: UInt64, n: UInt64) -> Shelf:
        i %= 2
        self.box.value = shelf(n % 1000)
        self.box.value.row.tags.append(self.grow(UInt64(1)))
        self.box.value.row.tags += (self.grow(UInt64(2)),)
        self.box.value.rows.append(Row(self.grow(UInt64(5)), Array[UInt64]()))
        return self.box.value.copy()

    @arc4.abimethod
    def box_deep(self, i: UInt64, n: UInt64) -> Shelf:
        i %= 2
        self.box.value = shelf(n % 1000)
        self.box.value.rows[self.grow(i)].tags.append(self.grow(UInt64(3)))
        self.box.value.rows[self.grow(i)].tags.pop()
        return self.box.value.copy()

    @arc4.abimethod
    def box_more(self, i: UInt64, n: UInt64) -> Shelf:
        i %= 2
        self.box.value = shelf(n % 1000)
        self.box.value.rows[self.grow(i)].tags += (self.grow(UInt64(4)),)
        self.box.value.rows[self.grow(i)] = Row(self.grow(UInt64(6)), Array[UInt64]((n,)))
        return self.box.value.copy()

    @arc4.abimethod
    def fixed(self, i: UInt64, n: UInt64) -> tuple[Points, Points, Points]:
        i %= 3
        n %= 1000
        p = points(n)
        self.points.value = points(n)
        self.state.value = points(n)
        p[moved(p, i)].x += moved(p, UInt64(1))
        p[moved(p, i)].y = moved(p, UInt64(2))
        p[moved(p, i)] = Point(moved(p, UInt64(3)), n)
        self.points.value[self.move(i)].x += self.move(UInt64(1))
        self.points.value[self.move(i)].y = self.move(UInt64(2))
        self.points.value[self.move(i)] = Point(self.move(UInt64(3)), n)
        self.state.value = points(n)
        self.state.value[self.move(i)].x += self.move(UInt64(1))
        self.state.value[self.move(i)].y = self.move(UInt64(2))
        self.state.value[self.move(i)] = Point(self.move(UInt64(3)), n)
        return p.copy(), self.points.value.copy(), self.state.value.copy()


@subroutine
def grown_box(box: Box[Shelf], n: UInt64) -> UInt64:
    box.value.key += 100
    box.value.row.size += 100
    box.value.row.tags.append(n)
    box.value.rows[0].size += 100
    box.value.rows[0].tags.append(n)
    return n
