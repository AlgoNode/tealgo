import typing

from algopy import ARC4Contract, BigUInt, Bytes, String, UInt64, arc4, log, op, subroutine


class Point(typing.NamedTuple):
    """Two numbers."""

    x: UInt64
    y: UInt64


class Line(typing.NamedTuple):
    start: Point
    end: Point
    name: String


@subroutine
def swap(a: UInt64, b: Bytes) -> tuple[Bytes, UInt64]:
    log("swap", a)
    return b, a


@subroutine
def move(line: Line, by: UInt64) -> Line:
    start = Point(line.start.x + by, y=line.start.y)
    return line._replace(start=start, name=line.name + "'")


@subroutine
def total(parts: tuple[UInt64, tuple[UInt64, UInt64]]) -> UInt64:
    a, (b, c) = parts
    return a % 1000 + b % 1000 + c % 1000


class Tuples(ARC4Contract):
    @arc4.abimethod
    def unpack(self, a: UInt64, b: Bytes) -> Bytes:
        c, d = swap(a, b)
        pair = d, c
        (e, f), g = pair, True
        e, d = d // 2, e
        x = y = e
        x += 1
        assert y == e and g
        return f + op.itob(e) + op.itob(d) + swap(x, c)[0] + op.itob(pair[-2])

    @arc4.abimethod
    def nested(self, a: UInt64, b: UInt64) -> UInt64:
        t = (a, (b, a))
        whole = (UInt64(1), t, b)[1:] + (a,)
        return total(t) + total((whole[0][1][0], whole[0][1])) + total((whole[1], (whole[2], whole[-1])))

    @arc4.abimethod
    def compare(self, a: UInt64, b: UInt64, c: Bytes) -> UInt64:
        n = UInt64(0)
        if (a, c) == (b, c):
            n += 1
        if (a, (b, c)) != (UInt64(1), (b, Bytes(b"none"))):
            n += 2
        if a in (b, UInt64(3), UInt64(1000)):
            n += 4
        if c not in (Bytes(b"x"), Bytes()):
            n += 8
        if (a, b) in ((b, a), (UInt64(1), UInt64(2))):
            n += 16
        if (a, a) == (a, a, a):  # type: ignore[comparison-overlap]
            n += 32
        return n

    @arc4.abimethod
    def choose(self, a: UInt64, b: UInt64) -> UInt64:
        p = (a, b) if a < b else (b, a)
        q = Point(a, b) if a else Point(x=b, y=UInt64(4))
        if (a, b) and p:
            p = (b, a)
        r = p[1:]
        return p[0] // 2 + q.y // 2 + r[0] // 3

    @arc4.abimethod
    def names(self, a: UInt64, b: UInt64, text: String) -> String:
        line = Line(name=text, start=Point(a, b), end=Point(b, a))
        other = move(line, UInt64(3))
        assert other.start.x == line.start.x + 3 and other.end == line.end, "moved"
        (x, _y), (z, w), name = other
        if Point(x, z) == Point(w, w):
            return name + "="
        return other.name + line.name + other[2]

    @arc4.abimethod
    def large(self, a: BigUInt, b: UInt64) -> bool:
        return (a, b) == (BigUInt(5), b) or a in (BigUInt(b), a + 1, BigUInt(7))
