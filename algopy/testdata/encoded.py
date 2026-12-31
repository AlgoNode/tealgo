import typing

from algopy import Account, ARC4Contract, BigUInt, Bytes, FixedBytes, OnCompleteAction, String, Txn, UInt64, arc4, log, subroutine

Rate: typing.TypeAlias = arc4.UFixedNxM[typing.Literal[32], typing.Literal[4]]


class Point(arc4.Struct):
    x: arc4.UInt64
    small: arc4.UInt8
    on: arc4.Bool
    off: arc4.Bool
    name: arc4.String


CHOSEN = "ch" + "osen"


class Empty(arc4.Struct):
    """has no fields"""


class Around(arc4.Struct):
    """has docstrings of fields"""

    nothing: Empty
    """an empty tuple"""
    end: arc4.UInt8
    "a number"


class Fixed(arc4.Struct, frozen=True):
    who: arc4.Address
    much: arc4.UInt128


@subroutine
def shift(p: Point, by: UInt64) -> UInt64:
    p.x = arc4.UInt64(p.x.native + by)
    p.off = arc4.Bool(p.on.native)
    replaced(p, by)
    return p.x.native


@subroutine
def replaced(p: Point, by: UInt64) -> None:
    p.x = arc4.UInt64(p.x.native * 2)
    if by == 3:
        p = Point(arc4.UInt64(1), arc4.UInt8(2), arc4.Bool(), arc4.Bool(True), arc4.String("new"))
        p.x = arc4.UInt64(77)
    p.small = arc4.UInt8(4)


class Encoded(ARC4Contract):
    """The types of arc4."""

    def __init__(self) -> None:
        self.point = Point(arc4.UInt64(1), arc4.UInt8(2), arc4.Bool(True), arc4.Bool(False), arc4.String("start"))
        self.bytes = arc4.DynamicBytes(b"abc")

    @arc4.abimethod
    def small(self, a: UInt64, b: arc4.UInt8, c: arc4.UInt16) -> tuple[arc4.UInt8, arc4.UInt32]:
        assert b < c or b == 5, "order"
        assert arc4.UInt64(a) >= b, "below"
        return arc4.UInt8(a), arc4.UInt32(c.native * 70000)

    @arc4.abimethod
    def large(self, a: BigUInt, b: arc4.UInt128, c: arc4.UInt512) -> arc4.UInt256:
        assert b != c, "equal"
        if b:
            return arc4.UInt256(b.native * 3 + a % 1000)
        return arc4.UInt256(a)

    @arc4.abimethod
    def down(self, b: arc4.UInt128, c: arc4.UInt8) -> UInt64:
        return b.as_uint64() + c.as_uint64() + (1 if c.as_biguint() > b else 0)

    @arc4.abimethod
    def flags(self, a: arc4.Bool, b: bool) -> arc4.Bool:
        assert a == b or a.native, "flags"
        return arc4.Bool(not a)

    @arc4.abimethod
    def dirty_flags(self, a: arc4.Bool, b: arc4.Bool, c: bool) -> tuple[bool, bool, bool, bool, bool]:
        """Only a comparison with a bool looks at the first bit alone."""
        log(a)
        return a == b, a != arc4.Bool(True), b in (a, arc4.Bool(False)), bool(a) and not b, (a, b) == (b, a) or a == c

    @arc4.abimethod
    def texts(self, a: arc4.String, b: String) -> arc4.String:
        assert a, "empty"
        if a == "none" or a == b:
            return a + "!" + b
        return arc4.String(b) + a.native

    @arc4.abimethod
    def rates(self, a: Rate) -> Rate:
        return a if a != Rate("1.25") else Rate()

    @arc4.abimethod
    def addresses(self, a: arc4.Address, b: Account, c: Bytes) -> arc4.Address:
        assert a or a == b, "zero"
        if c:
            return arc4.Address(c)
        return arc4.Address(Txn.sender) if a.native != b else arc4.Address()

    @arc4.abimethod
    def raw(self, a: arc4.DynamicBytes, b: Bytes) -> arc4.DynamicBytes:
        assert a != arc4.DynamicBytes(b), "same"
        if a.length:
            a[0] = arc4.Byte(65)
        a.append(arc4.Byte(1))
        last = a.pop()
        assert last.native == 1
        a.extend(self.bytes)
        self.bytes = arc4.DynamicBytes(a.native[:20])
        return a

    @arc4.abimethod
    def pairs(self, a: arc4.Tuple[arc4.UInt64, arc4.String, arc4.Bool]) -> tuple[arc4.UInt64, arc4.String, arc4.Bool]:
        assert a[2], "off"
        assert a[1].native != "x"
        return a.native

    @arc4.abimethod
    def points(self, a: Point, by: UInt64) -> tuple[Point, UInt64]:
        out = shift(a, by)
        a.name += "+"
        return a.copy(), out

    @arc4.abimethod
    def stored(self, by: UInt64, name: String) -> Point:
        self.point.x = arc4.UInt64(self.point.x.native ^ by)
        self.point.name = arc4.String(name)
        kept = self.point.copy()
        kept.on = arc4.Bool(kept.x.native > 5)
        if kept == self.point:
            shift(kept, by)
        return kept

    @arc4.abimethod
    def frozen(self, a: Fixed, b: Fixed) -> Fixed:
        c = a
        if a == b or a.much > b.much:
            return Fixed(who=arc4.Address(Txn.sender), much=c.much)
        return b

    @arc4.abimethod
    def codes(self, a: UInt64, b: String) -> Bytes:
        joined = arc4.encode((a, b, True))
        back = arc4.decode(tuple[UInt64, String, bool], joined)
        assert back[1] == b
        assert arc4.arc4_signature("codes(uint64,string)byte[]") == Txn.application_args(0)
        return joined + arc4.UInt64(a).bytes

    @arc4.abimethod
    def parse(self, a: Bytes) -> tuple[UInt64, String]:
        assert a.length % 2 == 0 or a == b"none"
        if a == b"none":
            a = Bytes.from_hex("0000000000000004000A00026F6B")
        elif a == b"":
            a = Bytes.from_hex("0000000000000004000A00026F6B00")  # a byte too much
        return arc4.decode(tuple[UInt64, String], a)

    @arc4.abimethod
    def odd(self, a: arc4.UInt128, b: Bytes, c: Bytes, d: BigUInt) -> tuple[UInt64, arc4.UInt64, String, arc4.UInt128]:
        """Reads bytes that a caller made.

        :param b: the log of another call
        :returns: some numbers
            and a text
        """
        if b.length != 3:  # the others often are too short for the numbers below
            b += b"longer.."
        if c.length % 2 == 1:
            c += b"longer.."
        narrow = arc4.BigUIntN[typing.Literal[32]](7)
        mixed = arc4.DynamicBytes(arc4.Byte(1), 2, arc4.UInt8(3))
        mixed.extend(arc4.DynamicBytes(b"ab"))
        assert mixed[-1] == 98 and narrow.as_uint64() == 7
        log(arc4.UInt64.from_bytes(c[:8]), arc4.UFixedNxM[typing.Literal[16], typing.Literal[2]]("1.5e1"))
        mark = Bytes.from_hex("151f7c75")
        text = arc4.String.from_log(mark + arc4.encode(b.length)[6:] + b) if d > 5 else arc4.String.from_log(b)
        return a.as_uint64(), arc4.UInt64.from_log(mark + b[:8]), text.native, arc4.UInt128(d + 1)

    @arc4.abimethod
    def viewed(self, a: Bytes, b: UInt64) -> tuple[Bytes, UInt64]:
        text = arc4.String.from_bytes(a)
        some = arc4.DynamicBytes.from_bytes(a)
        if b > 3:
            text.validate()
        elif b > 1:
            some.validate()
        return text.native.bytes + some.native, some.length

    @arc4.abimethod(validate_encoding="unsafe_disabled")
    def unchecked(self, a: UInt64, b: bool, c: arc4.UInt32, d: Point, e: String) -> bool:
        c.validate()
        return b and a > 3 or d.on.native or e == "x"

    @arc4.abimethod
    def fixed(self, a: FixedBytes[typing.Literal[4]], b: FixedBytes[typing.Literal[2]], c: Bytes) -> tuple[FixedBytes[typing.Literal[4]], Bytes]:
        d = a
        d |= ~a
        assert FixedBytes[typing.Literal[2]].from_hex("ff00") != b or b in c, "ff00"
        return d ^ a, (a & b) + (c | a[1:]) + (b"\x01" ^ b) + a[-1]

    @arc4.abimethod(name=CHOSEN)
    def with_a_test(self, a: UInt64, b: Bytes, c: Around) -> tuple[Rate, FixedBytes[typing.Literal[3]], Around]:
        d = FixedBytes[typing.Literal[3]](b"yes" if a > 6 else b"abc")
        d |= b
        d ^= FixedBytes(b"123")
        assert d != FixedBytes(Bytes(b"xyz")), "xyz"
        x, y, z = tuple(d)
        assert x != y or y != z, "same"
        assert c.nothing == Empty(), "empty"
        for part in d:
            log(part)
        return Rate("1.25" if a > 6 else "0.5"), d, Around(end=arc4.UInt8(a % 200), nothing=c.nothing.copy())

    @arc4.abimethod(allow_actions=["NoOp", OnCompleteAction.OptIn])
    def loose(self, a: UInt64, b: String, c: arc4.DynamicArray[UInt64]) -> tuple[String, arc4.Tuple[UInt64, String, bool], arc4.StaticArray[String, typing.Literal[2]]]:
        d = arc4.Tuple((a, b, c.length > 2))
        x, y, z = d.native
        assert z == (c.length > 2) and d[0] == x, "part"
        if c:
            x += c[-1] % 7
        return y + d[1], d, arc4.StaticArray(b, String("x"))

    @arc4.abimethod
    def wrong_size(self, v: Bytes, i: UInt64) -> tuple[Bytes, UInt64, bool]:
        x = FixedBytes[typing.Literal[4]].from_bytes(v)
        found = x[-1] + x[1:] + x[:-1] + x[1:i]
        for part in reversed(x):
            found += part
        return found, x.length, b"a" in x

    @arc4.abimethod
    def wrong_account(self, v: Bytes) -> None:
        Account.from_bytes(Txn.sender.bytes if v == b"abc" else v).validate()
