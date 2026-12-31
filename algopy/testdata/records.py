import typing

from algopy import Account, Array, ARC4Contract, BigUInt, Bytes, FixedBytes, String, Struct, Txn, UInt64, arc4, size_of, subroutine, zero_bytes

Tag: typing.TypeAlias = FixedBytes[typing.Literal[4]]


class Inner(Struct):
    count: UInt64
    label: String


class Order(Struct, kw_only=True):
    owner: Account
    price: BigUInt
    paid: bool
    done: bool
    tag: Tag
    inner: Inner
    pair: tuple[UInt64, String]


class Key(Struct, frozen=True):
    a: UInt64
    b: bool


class Both(typing.NamedTuple):
    key: Key
    inner: Inner
    number: arc4.UInt16


@subroutine
def touch(o: Order, i: Inner, by: UInt64) -> bool:
    o.inner.count += by
    o.pair = (o.pair[0] + 1, i.label)
    i.label += "!"
    return i.count > by


@subroutine
def deeper(b: Both, by: UInt64) -> None:
    b.inner.count += by
    renamed(b.inner.copy())
    if by:
        touched(b)


@subroutine
def touched(b: Both) -> None:
    b.inner.label = String("touched")


@subroutine
def renamed(i: Inner) -> None:
    i.label = String("lost")


class Records(ARC4Contract):
    def __init__(self) -> None:
        self.inner = Inner(UInt64(1), String("one"))
        self.key = Key(UInt64(1), b=True)

    @arc4.abimethod
    def make(self, a: UInt64, b: BigUInt, c: Account, text: String) -> Order:
        """Makes an order.

        Args:
            a: a number
            b: the price
               in full
        Returns:
            the order
        """
        order = Order(owner=c, price=b, paid=a > 5, done=text == "x", tag=Tag(b"abcd"), inner=Inner(a, text), pair=(a, text))
        inner = order.inner.copy()
        assert touch(order, inner, a // 2) or a < 3, "touch"
        order.inner.label = inner.label + "+"
        order.done = not order.paid
        return order

    @arc4.abimethod
    def pass_on(self, order: Order, by: UInt64) -> tuple[bool, UInt64, String, Bytes, Order]:
        order.price += by
        order.paid = order.done
        if order.pair[0] > by:
            order.owner = Txn.sender
            order.tag = zero_bytes(Tag)
        tag = order.tag
        return order.paid, order.inner.count, order.pair[1], tag.bytes + tag[1:3], order.copy()

    @arc4.abimethod
    def keys(self, a: Key, b: Key) -> Key:
        assert a != b or a.b, "keys"
        self.key = a if a.a > b.a else self.key
        assert size_of(Key) == 9 and size_of(tuple[bool, bool, UInt64]) == 9
        c = self.key
        return Key(c.a, not c.b)

    @arc4.abimethod
    def state(self, by: UInt64, label: String) -> Inner:
        self.inner.count += by
        self.inner.label += label
        if self.inner.label.bytes.length > 50:
            self.inner = Inner(count=UInt64(0), label=label)
        return self.inner

    @arc4.abimethod
    def nested(self, a: Both, by: UInt64) -> Both:
        deeper(a, by)
        b = a._replace(number=arc4.UInt16(by), inner=a.inner.copy())
        b.inner.count -= 1
        assert a.inner.count != b.inner.count
        return b

    @arc4.abimethod
    def many(self, a1: UInt64, a2: bool, a3: bool, a4: UInt64, a5: UInt64, a6: UInt64, a7: UInt64, a8: UInt64, a9: UInt64,
             a10: UInt64, a11: UInt64, a12: UInt64, a13: String, a14: UInt64, a15: Key, a16: String, a17: Array[UInt64], a18: bool) -> UInt64:
        assert a18 or a16 != "x", "eighteen"
        return a15.a + a17.length + a14 + a13.bytes.length

    @arc4.abimethod(readonly=True)
    def number(self) -> UInt64:
        return self.inner.count

    @arc4.abimethod(default_args={"a": "number", "b": True, "c": number, "d": "key", "e": String("text"), "f": arc4.UInt16(7)})
    def usual(self, a: UInt64, b: bool, c: UInt64, d: Key, e: String, f: arc4.UInt16, g: UInt64) -> UInt64:
        return a + c + d.a + f.as_uint64() if b else e.bytes.length + g

    @arc4.abimethod(resource_encoding="index")
    def places(self, who: Account, pair: tuple[Account, UInt64]) -> bool:
        return who == pair[0]
