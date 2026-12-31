from algopy import ARC4Contract, Bytes, ReferenceArray, UInt64, arc4, subroutine, urange


@subroutine
def put(a: ReferenceArray[UInt64], n: UInt64) -> None:
    a[n] = UInt64(1)


@subroutine
def local(n: UInt64) -> None:
    a = ReferenceArray[UInt64]((n,))
    a[n % 3] = UInt64(1)


@subroutine
def shorter(a: ReferenceArray[UInt64]) -> None:
    a.pop()


@subroutine
def renamed(a: ReferenceArray[UInt64], n: UInt64) -> UInt64:
    """the caller sees the first change only"""
    a.append(n)
    if n % 2:
        a = ReferenceArray[UInt64]()
        a.append(n)
        return a.length
    return a.length * 10


@subroutine
def same(a: ReferenceArray[UInt64]) -> ReferenceArray[UInt64]:
    return a


class UnreadBase(ARC4Contract):
    @subroutine
    def two(self, a: ReferenceArray[UInt64], b: ReferenceArray[UInt64]) -> UInt64:
        a.append(UInt64(1))
        return b.length

    @arc4.abimethod
    def overridden(self, n: UInt64) -> UInt64:
        a = ReferenceArray[UInt64]((n,))
        return self.two(a, a) * 10 + a.length


class UnreadChild(UnreadBase):
    """has a method that no call names, only the one of the base"""

    @subroutine
    def two(self, a: ReferenceArray[UInt64], b: ReferenceArray[UInt64]) -> UInt64:
        b.append(UInt64(1))
        b.append(UInt64(1))
        return a.length


class Unread(ARC4Contract):
    """Changes of an array that nobody reads later, which can fail, and second names that are easy to miss."""

    @arc4.abimethod
    def write(self, n: UInt64) -> None:
        a = ReferenceArray[UInt64]((n, n))
        a[n % 5] = UInt64(1)

    @arc4.abimethod
    def add(self, n: UInt64) -> None:
        a = ReferenceArray[UInt64]((n, n))
        a[n % 5] += 1

    @arc4.abimethod
    def pops(self, n: UInt64) -> UInt64:
        a = ReferenceArray[UInt64]()
        if n % 2:
            a.append(n)
        a.pop()
        return n

    @arc4.abimethod
    def popped(self, n: UInt64) -> UInt64:
        a = ReferenceArray[UInt64]()
        if n % 2:
            a.append(n)
        x = a.pop()
        return n

    @arc4.abimethod
    def longer(self, n: UInt64) -> None:
        text = ReferenceArray[arc4.Byte]()
        for i in urange(8 + n % 2):
            text.extend(ReferenceArray[arc4.Byte](arc4.DynamicBytes(Bytes(b"0123456789abcdef" * 32))))

    @arc4.abimethod
    def last(self, n: UInt64) -> UInt64:
        a = ReferenceArray[UInt64]((n, n))
        b = a[n % 2]
        a[n % 5] = UInt64(3)
        return b

    @arc4.abimethod
    def copied(self, n: UInt64) -> UInt64:
        a = ReferenceArray[UInt64]((n, n))
        b = a.copy()
        b[n % 5] = UInt64(1)
        return a[0]

    @arc4.abimethod
    def called(self, n: UInt64) -> UInt64:
        a = ReferenceArray[UInt64]((n, n))
        put(a, n % 5)
        local(n)
        b = a.copy()
        shorter(b)
        return n

    @arc4.abimethod
    def bits(self, n: UInt64) -> UInt64:
        a = ReferenceArray[bool]((True, n > 7))
        a[n % 5] = False
        return n

    @arc4.abimethod
    def renewed(self, n: UInt64) -> UInt64:
        """the loop goes on with the first array"""
        a = ReferenceArray[UInt64]((UInt64(1), UInt64(2), UInt64(3)))
        total = UInt64(0)
        for v in a:
            total = total * 10 + v
            a = ReferenceArray[UInt64]((n % 7, n % 5, n % 3))
        return total * 10 + a[0]

    @arc4.abimethod
    def chained(self, n: UInt64) -> UInt64:
        """one array with two names, and no other reason for a place in scratch"""
        a = b = ReferenceArray[UInt64]()
        b.append(n)
        return a.length

    @arc4.abimethod
    def chosen(self, n: UInt64, on: bool) -> UInt64:
        a = ReferenceArray[UInt64]((n, n))
        b = a if on else ReferenceArray[UInt64]()
        b.append(n)
        return a.length

    @arc4.abimethod
    def either(self, n: UInt64, on: bool) -> UInt64:
        a = ReferenceArray[UInt64]()
        c = ReferenceArray[UInt64]()
        if on:
            a.append(n)
        b = a or c
        b.append(n)
        return a.length * 10 + c.length

    @arc4.abimethod
    def renames(self, n: UInt64) -> tuple[UInt64, UInt64]:
        a = ReferenceArray[UInt64]((n,))
        return renamed(a, n), a.length

    @arc4.abimethod
    def returned(self, n: UInt64) -> UInt64:
        a = ReferenceArray[UInt64]((n,))
        b = same(a)
        b.append(n)
        return a.length
