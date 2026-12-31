import typing

from algopy import ARC4Contract, Bytes, ImmutableArray, ReferenceArray, UInt64, arc4, log, subroutine, uenumerate, urange


class Held(typing.NamedTuple):
    a: ReferenceArray[UInt64]
    n: UInt64


@subroutine
def new(n: UInt64) -> ReferenceArray[UInt64]:
    out = ReferenceArray[UInt64]()
    for i in urange(n % 5 + 1):
        out.append(n + i)
    return out


@subroutine
def both(a: ReferenceArray[UInt64], b: ReferenceArray[UInt64], n: UInt64) -> UInt64:
    """changes one, reads the other"""
    a.append(n)
    b[0] += 1
    return a[0] * 1000 + b.length * 10 + b[-1]


@subroutine
def same(a: ReferenceArray[UInt64], n: UInt64) -> ReferenceArray[UInt64]:
    if n % 2:
        a.append(n)
    return a


@subroutine
def longest(a: ReferenceArray[UInt64], b: ReferenceArray[UInt64]) -> ReferenceArray[UInt64]:
    if a.length > b.length:
        return a
    return b


@subroutine
def turned(a: ReferenceArray[UInt64], b: ReferenceArray[UInt64]) -> tuple[ReferenceArray[UInt64], ReferenceArray[UInt64], UInt64]:
    return b, a, a.length


@subroutine
def put(t: tuple[ReferenceArray[UInt64], UInt64]) -> None:
    t[0].append(t[1])


@subroutine
def renamed(a: ReferenceArray[UInt64], n: UInt64) -> UInt64:
    a.append(n)
    if n % 3 == 0:
        a = new(n)
        a.append(n)
        return a.length
    a.append(n)
    return a.length * 100


@subroutine
def deep(a: ReferenceArray[UInt64], b: ReferenceArray[UInt64], n: UInt64) -> ReferenceArray[UInt64]:
    """calls itself with the names turned"""
    c = new(n)
    a.append(n)
    if n == 0:
        return b
    d = deep(b, a, n - 1)
    c.append(d.length)
    b.append(c[-1])
    return d


class Aliases(ARC4Contract):
    @arc4.abimethod
    def names(self, n: UInt64) -> tuple[UInt64, UInt64, ImmutableArray[UInt64]]:
        a = ReferenceArray[UInt64]()
        b = a
        b.append(n)
        a.append(n + 1)
        c = b
        c[0] = c[1] + a[0]
        last = a.pop()
        d = c.copy()
        d.append(last)
        return b.length * 10 + d.length, a[-1], d.freeze()

    @arc4.abimethod
    def called(self, n: UInt64) -> tuple[UInt64, ImmutableArray[UInt64]]:
        a = new(n)
        x = both(a, a, n)
        b = a
        x += both(b, a, n) + both(a, new(n), n)
        return x, b.freeze()

    @arc4.abimethod
    def given(self, n: UInt64) -> tuple[ImmutableArray[UInt64], UInt64]:
        a = new(n)
        b = same(a, n)
        b.append(n)
        same(b, n).append(UInt64(3))
        same(a, n)[0] = UInt64(77)
        longest(a, new(n + 1)).append(UInt64(5))
        longest(a, new(n + 1)).extend(longest(b, a))
        return a.freeze(), b.length

    @arc4.abimethod
    def chosen(self, n: UInt64, on: bool) -> tuple[ImmutableArray[UInt64], ImmutableArray[UInt64], UInt64]:
        a = new(n)
        b = new(n + 3)
        c = a if on else b
        c.append(n)
        (b if on else a).append(n + 1)
        d = a if n > 5 else new(n)
        d[0] = UInt64(9)
        e = a or b
        e.append(UInt64(8))
        empty = ReferenceArray[UInt64]()
        f = empty or b
        f.append(UInt64(6))
        g = a and empty
        g.append(UInt64(2))
        return a.freeze(), b.freeze(), empty.length

    @arc4.abimethod
    def turns(self, n: UInt64) -> tuple[ImmutableArray[UInt64], ImmutableArray[UInt64]]:
        a = new(n)
        b = new(n + 1)
        for i in urange(n % 8):
            a.append(i)
            a, b = b, a
            if i == 3:
                b = a
            if i == 5:
                b = new(i)
        a, b, k = turned(a, b)
        b.append(k)
        return a.freeze(), b.freeze()

    @arc4.abimethod
    def tuples(self, n: UInt64) -> tuple[ImmutableArray[UInt64], UInt64]:
        a = new(n)
        t = (a, n)
        t[0].append(n)
        put(t)
        put((a, n + 1))
        u = t
        x, k = u
        x.append(k)
        w = ((a, n), a)
        w[0][0].append(w[1].length)
        h = Held(a, n)
        h.a.append(h.n)
        i = h
        i.a[0] = h.a[-1]
        for y in (a, new(n)):
            y.append(UInt64(4))
        return x.freeze(), i.a.length

    @arc4.abimethod
    def loops(self, n: UInt64) -> UInt64:
        total = UInt64(0)
        a = new(n)
        b = a
        for v in a:
            total += v % 1000
            b[-1] = total
            if total % 7 == 3:
                a = new(v)
        for i, v in uenumerate(reversed(b)):
            total += i * (v % 1000)
            b[0] = i
            log(a.length, b.length)
        c = new(n)
        for v in c:  # goes on with the first array
            total += v % 10
            c = new(v)
            c.append(v)
        return total + c.length

    @arc4.abimethod
    def chained(self, n: UInt64) -> UInt64:
        a = b = new(n)
        a.append(n)
        if (c := b):
            c.append(n)
        d = e = f = ReferenceArray[UInt64]()
        d.append(a.length)
        e.append(b.length)
        t = u = (ReferenceArray[UInt64](), n)
        t[0].append(n)
        u[0].append(u[0].length)
        (g, k), h = (p, q), r = ((new(n), n), b)
        g.append(k)
        p.append(q)
        h.append(n)
        return f.length * 100 + b.length + t[0].length * 1000 + p.length * 10000 + g[-1] % 10 + r.length * 100000

    @arc4.abimethod
    def replaced(self, n: UInt64) -> tuple[UInt64, ImmutableArray[UInt64]]:
        a = new(n)
        return renamed(a, n), a.freeze()

    @arc4.abimethod
    def recursive(self, n: UInt64) -> tuple[ImmutableArray[UInt64], ImmutableArray[UInt64], ImmutableArray[UInt64]]:
        a = new(n)
        b = new(n + 1)
        c = deep(a, b, n % 9)
        c.append(n)
        d = deep(a, a, n % 4)
        d.append(n)
        return a.freeze(), b.freeze(), d.freeze()

    @arc4.abimethod
    def order(self, n: UInt64) -> ImmutableArray[UInt64]:
        a = new(n)
        b = a
        b.append(both(a, b, n))
        b.extend((both(a, b, n), n))
        a[both(b, a, n) % a.length] = both(a, a, n)
        b[both(b, a, n) % a.length] += both(a, a, n)
        a.extend(b)
        same(a, n)[same(b, n).length - 1] = same(a, n)[0] + same(a, n).length
        return b.freeze()

    @arc4.abimethod
    def allocated(self, n: UInt64) -> UInt64:
        first = new(n)
        kept = first
        for i in urange(n % 100):
            other = new(i)
            if i % 9 == 0:
                kept = other
            kept.append(i)
        return first.length * 100 + kept.length

    @arc4.abimethod
    def others(self, text: Bytes, on: bool) -> tuple[ImmutableArray[bool], arc4.DynamicArray[arc4.UInt64]]:
        a = ReferenceArray[bool]()
        b = a
        for part in text:
            b.append(part == b"m" or part == b"\x00")
        b.append(on)
        c = ReferenceArray[arc4.UInt64]()
        d = c if on else ReferenceArray[arc4.UInt64]()
        d.append(arc4.UInt64(a.length))
        out = arc4.DynamicArray(arc4.UInt64(1))
        out.extend(c)
        return a.freeze(), out.copy()
