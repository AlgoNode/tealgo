import typing

from algopy import ARC4Contract, BigUInt, Bytes, String, Struct, UInt64, arc4, op, subroutine


@subroutine
def some_method(n: UInt64) -> UInt64:
    return n * 2 + 1


@subroutine
def pair(n: UInt64) -> tuple[UInt64, String]:
    return n // 2, String("x") + "yz"


class Part(Struct):
    a: UInt64
    b: Bytes


class Taker(ARC4Contract):
    @arc4.abimethod(
        default_args={
            "a": Part(some_method(UInt64(4)), Bytes(b"ab") + b"c"),
            "b": pair(UInt64(8)),
            "c": (UInt64(1) + 2, True, arc4.Bool(True)),
            "d": arc4.DynamicArray(arc4.String("one"), arc4.String("two")),
            "e": BigUInt(7),
            "f": op.sha256(b"a"),
        }
    )
    def take(self, a: Part, b: tuple[UInt64, String], c: tuple[UInt64, bool, arc4.Bool], d: arc4.DynamicArray[arc4.String], e: BigUInt, f: Bytes) -> UInt64:
        assert c[1] or d.length > 1, "neither"
        return a.a // 2 + b[0] // 2 + a.b.length + b[1].bytes.length + f.length + e.bytes.length

    @arc4.abimethod
    def give(self, who: arc4.Address, two: arc4.StaticArray[arc4.UInt8, typing.Literal[2]], more: arc4.DynamicArray[arc4.UInt8], t: arc4.Tuple[arc4.String, arc4.Tuple[arc4.UInt8, arc4.DynamicBytes]]) -> Bytes:
        return op.concat(who.bytes, two.bytes) + more.bytes + t.bytes


@subroutine
def mathematics(n: BigUInt) -> BigUInt:
    assert n > 2 and n != 5
    return (n * 300 + 7 - n // 3) % 1000 | BigUInt(4096)


@subroutine
def mixed(a: Bytes, b: Bytes) -> Bytes:
    return ~a ^ b


class Computed(ARC4Contract):
    @arc4.abimethod(
        default_args={
            "a": op.sqrt(17),
            "b": op.exp(2, 5),
            "c": op.shl(1, 4),
            "d": op.bitlen(255),
            "e": op.btoi(b"ab"),
            "f": op.setbit_uint64(8, 1, True),
            "g": op.extract_uint16(b"abcd", 1),
            "h": op.btoi(op.extract(b"abcd", 3, 1)),
        }
    )
    def numbers(self, a: UInt64, b: UInt64, c: UInt64, d: UInt64, e: UInt64, f: UInt64, g: UInt64, h: UInt64) -> UInt64:
        return a // 9 + b // 9 + c // 9 + d // 9 + e // 9 + f // 9 + g // 9 + h // 9

    @arc4.abimethod(
        default_args={
            "a": op.substring(b"abcdef", 1, 3),
            "b": op.extract(b"abcdef", 1, 3),
            "c": op.replace(b"abcdef", 1, b"zz"),
            "d": op.concat(b"abc", b"A"),
            "e": op.setbit_bytes(b"abc", 9, False),
            "f": op.sha3_256(b"a"),
            "g": mixed(Bytes(b"ab"), Bytes(b"xyz")),
            "h": mathematics(BigUInt(77)),
            "i": op.concat(op.keccak256(op.keccak256(b"a")), op.keccak256(b"")),
        }
    )
    def texts(self, a: Bytes, b: Bytes, c: Bytes, d: Bytes, e: Bytes, f: Bytes, g: Bytes, h: BigUInt, i: Bytes) -> UInt64:
        return i.length + a.length + b.length + c.length + d.length + e.length + f.length + g.length + h.bytes.length


class Defaults(ARC4Contract):
    """Constants as arguments of a call, also in tuples and as a choice."""

    @arc4.abimethod
    def call(self, yes: bool, n: UInt64) -> Bytes:
        app = arc4.arc4_create(Taker).created_app
        got, t = arc4.abi_call[Bytes](
            "give(address,uint8[2],uint8[],(string,(uint8,byte[])))byte[]",
            b"0123456789abcdef0123456789abcdef", b"ab", b"cde", ("a" if yes else "bc", (2 if n > 7 else 3, b"" if yes else b"de")),
            app_id=app,
        )
        return got
