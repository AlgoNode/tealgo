import typing

from algopy import Array, ARC4Contract, BigUInt, Box, BoxMap, BoxRef, Bytes, FixedArray, FixedBytes, String, Struct, Txn, UInt64, arc4, log, size_of, subroutine, uenumerate, zero_bytes


class Item(Struct):
    count: UInt64
    on: bool
    off: bool
    name: String
    marks: Array[UInt64]


class Large(Struct):
    first: UInt64
    many: FixedArray[UInt64, typing.Literal[600]]
    flags: FixedArray[bool, typing.Literal[20]]
    last: UInt64


@subroutine
def bump(box: Box[UInt64], by: UInt64) -> UInt64:
    box.value += by
    return box.value


class Boxes(ARC4Contract):
    def __init__(self) -> None:
        self.number = Box(UInt64)
        self.text = Box(String, key="t")
        self.item = Box(Item, key=b"\xffi")
        self.large = Box(Large)
        self.raw = BoxRef(key="raw")
        self.pages = BoxMap(UInt64, String, key_prefix="")
        self.items = BoxMap(String, Item)
        self.wide = Box(FixedBytes[typing.Literal[5000]])
        self.any = BoxMap(UInt64, Bytes, key_prefix="any")
        self.spare = Box(Array[UInt64])
        self.flags = BoxMap(arc4.UInt8, bool, key_prefix="f")
        self.gates = Box(FixedArray[bool, typing.Literal[33_000]])

    @arc4.abimethod
    def words(self, a: UInt64, b: bool) -> tuple[UInt64, bool, bool, UInt64]:
        value, exists = self.number.maybe()
        if a % 5 == 0:
            del self.number.value
        elif not self.number:
            self.number.value = a
        else:
            assert bump(self.number, UInt64(2)) > a, "bump"
        self.flags[arc4.UInt8(a % 7)] = b
        return value, exists, self.flags.get(arc4.UInt8(3), default=True), self.number.get(default=UInt64(9))

    @arc4.abimethod
    def texts(self, a: String, page: UInt64) -> tuple[String, UInt64]:
        if self.text:
            self.text.value += a
        else:
            self.text.value = a
        if self.text.length > 30:
            del self.text.value
        self.pages[page % 4] = a + "!"
        if page % 4 in self.pages and page > 100:
            del self.pages[page % 4]
        return self.text.get(default=String("none")), self.pages.length(UInt64(1)) if UInt64(1) in self.pages else UInt64(0)

    @arc4.abimethod
    def item_parts(self, a: UInt64, b: String) -> tuple[UInt64, bool, String, UInt64]:
        if not self.item:
            self.item.value = Item(a, a > 3, False, b, Array[UInt64]((a, UInt64(5))))
        self.item.value.count += a
        self.item.value.off = not self.item.value.on
        self.item.value.marks[a % 3] += 1
        if a % 4 == 0:
            self.item.value.name += b
            self.item.value.marks.append(a)
        if self.item.value.marks.length > 6:
            del self.item.value
            return UInt64(0), False, String(), UInt64(0)
        return self.item.value.count, self.item.value.off, self.item.value.name, self.item.value.marks[-1]

    @arc4.abimethod
    def item_map(self, key: String, a: UInt64) -> Item:
        if key not in self.items:
            self.items[key] = Item(count=a, on=True, off=False, name=key, marks=Array[UInt64]())
        self.items[key].marks.append(a)
        self.items[key].count = self.items[key].marks.length
        item = self.items[key].copy()
        item.name += "?"
        if a > 50:
            del self.items[key]
        return item

    @arc4.abimethod
    def large_parts(self, i: UInt64, v: UInt64) -> tuple[UInt64, bool, UInt64]:
        assert size_of(Large) == 4819
        if not self.large:
            assert self.large.create()
        self.large.value.many[i] = v
        self.large.value.flags[i % 25] = v > 7
        self.large.value.last += i
        if v == 3:
            assert self.large.length == 4819
        return self.large.value.many[i] + self.large.value.many[599], self.large.value.flags[4], self.large.value.last

    @arc4.abimethod
    def bytes_of(self, at: UInt64, data: Bytes) -> tuple[Bytes, UInt64]:
        if self.raw.create(size=UInt64(40)):
            self.raw.replace(3, b"abc")
        self.raw.replace(at, data)
        self.raw.splice(1, 2, data)
        self.raw.resize(50)
        part = self.raw.extract(at, 5)
        whole, exists = self.raw.maybe()
        assert exists and whole == self.raw.get(default=Bytes()), "whole"
        if at > 20:
            self.raw.put(whole[:20])
        if at > 30:
            assert self.raw.delete()
        return part + whole[:8], self.raw.length if self.raw else UInt64(0)

    @arc4.abimethod
    def dynamic(self, name: Bytes, a: UInt64) -> UInt64:
        box = Box(UInt64, key=name + b"")
        ref = BoxRef(key=box.key)
        there = BoxMap(UInt64, BigUInt, key_prefix=name)
        old = box.get(default=UInt64(1))
        box.value = old + a
        there[a] = BigUInt(a) * a
        log(there[a], there.key_prefix, box.key)
        return ref.length + bump(box, UInt64(1))

    @arc4.abimethod
    def long_bytes(self, at: UInt64, key: UInt64, data: Bytes) -> tuple[Bytes, Bytes, UInt64]:
        key %= 2
        if at % 3 == 0:
            assert self.wide.create()
        if at % 5 == 1:
            self.any[key] = data
        found = Bytes()
        for part in self.any[key]:
            found = part + found
        for _i, part in uenumerate(reversed(self.any[key])):
            found += part
        return found + self.any[key][-1], self.any[key][1:at], self.any[key].length + self.wide.value.length

    @arc4.abimethod
    def wide_bytes(self, at: UInt64) -> tuple[Bytes, Bytes]:
        if not self.wide:
            self.wide.create()
        return self.wide.value[at], self.wide.value[-3]

    @arc4.abimethod
    def wide_part(self, start: UInt64, end: UInt64, data: Bytes) -> tuple[Bytes, Bytes, Bytes]:
        if start % 3 == 0:
            self.wide.create()
        self.wide.replace(4990, data[:10])
        return self.wide.value[start * 100 : end * 100], self.wide.value[4900 + start :], self.wide.value[-12:-3]

    @arc4.abimethod
    def spare_room(self, at: UInt64, a: UInt64) -> tuple[UInt64, UInt64]:
        """The box is longer than its array, so there is room behind the last element."""
        if at % 3 == 0:
            self.spare.create(size=UInt64(42))
        self.spare.value[at % 6] = a
        self.spare.value[UInt64(4)] += 1
        return self.spare.value[at % 7], self.spare.value.length

    @arc4.abimethod
    def gate_sum(self, at: UInt64) -> UInt64:
        """A loop over an array that does not fit on the stack asks for the box once."""
        if at % 3 == 0:
            self.gates.create()
        if at % 2 == 0:
            self.gates.value[at % 20] = True
        sum = UInt64(0)
        for i, open in uenumerate(self.gates.value):
            if i == 20:
                break
            if open:
                sum += i + 1
        return sum

    @arc4.abimethod
    def missing(self, i: UInt64) -> UInt64:
        match i:
            case 0:
                return self.number.value
            case 1:
                return self.pages[UInt64(77)].bytes.length
            case 2:
                return self.items[String("zz")].count
            case 3:
                return self.large.value.many[i]
            case 4:
                return self.item.value.marks[UInt64(99)]
            case _:
                return self.text.length
