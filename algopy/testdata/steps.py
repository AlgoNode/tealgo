from algopy import Array, ARC4Contract, Box, BoxMap, Bytes, GlobalState, ImmutableArray, ReferenceArray, String, Struct, UInt64, arc4, log, op, subroutine, urange


class Pack(Struct):
    a: Array[UInt64]
    n: UInt64


class Steps(ARC4Contract):
    """Statements whose parts change what the other parts read, and failures that go away."""

    def __init__(self) -> None:
        self.n = UInt64(0)
        self.g = GlobalState(Array[UInt64])
        self.k = GlobalState(UInt64)
        self.b = Box(Array[UInt64])
        self.m = BoxMap(UInt64, UInt64, key_prefix=b"m")
        self.w = BoxMap(UInt64, Bytes, key_prefix=b"w")
        self.x = Box(Array[Array[UInt64]])
        self.p = Box(Pack)
        self.s = GlobalState(Bytes)

    @subroutine
    def step(self, by: UInt64) -> UInt64:
        self.n += by
        return self.n

    @arc4.abimethod
    def variable(self, p: Array[UInt64]) -> Array[UInt64]:
        a = p.copy()
        a[0] += a.pop()
        a += (a.pop(), a.length)
        a[a.pop() % 2] = a.pop()
        a[a.length - 1] += (a := Array((UInt64(7), UInt64(8), a.length))).length
        a.append(a.pop() + a.length)
        a.extend((a.pop(), a.length))
        return a.copy()

    @arc4.abimethod
    def behind(self, a: Array[UInt64], i: UInt64) -> UInt64:
        a[i] += a.pop()
        return a[-1]

    @arc4.abimethod
    def put(self, a: Array[UInt64]) -> None:
        self.g.value = a.copy()
        self.b.value = a.copy()

    @arc4.abimethod
    def states(self) -> tuple[Array[UInt64], Array[UInt64]]:
        self.g.value[0] += self.g.value.pop()
        self.g.value += (self.g.value.pop(), self.g.value.length)
        self.b.value[0] += self.b.value.pop()
        self.b.value[self.b.value.pop() % 2] += 1
        self.b.value += (self.b.value.length, UInt64(5), UInt64(6))
        return self.g.value.copy(), self.b.value.copy()

    @arc4.abimethod
    def inside(self, a: Array[UInt64], n: UInt64) -> tuple[Pack, ImmutableArray[UInt64]]:
        p = Pack(a.copy(), n)
        p.a[1] += p.a.pop()
        p.n = p.a.pop()
        p.n += p.a.length
        r = ReferenceArray((n, n + 1, n + 2))
        r[1] += r.pop()
        r.extend((r.length, n))
        return p.copy(), r.freeze()

    @arc4.abimethod
    def order(self, a: Array[UInt64]) -> bool:
        x = self.step(UInt64(1))
        t = (self.step(UInt64(1)), self.step(UInt64(1)))
        a[0] = a[1] = self.step(UInt64(1))
        log(self.step(UInt64(1)), self.step(UInt64(1)), sep="-")
        s = String.from_bytes(op.itob(self.step(UInt64(1))))
        log(s.join((String("a"), String("b"), s)))
        log(a[0], sep=self.w[a[0]])
        log(a[0], sep=self.s.value)
        return t == (a[0], x)

    @subroutine
    def look(self, i: UInt64) -> UInt64:
        return self.m[i]

    @arc4.abimethod
    def called(self, i: UInt64) -> UInt64:
        self.look(i)
        return i

    @arc4.abimethod
    def unread(self, a: Array[UInt64], i: UInt64) -> UInt64:
        u = self.m[i]
        v = self.m[self.m[i]]
        w = a[i] == 1 and a[i + 1] == 2
        z = Bytes(b"x") in op.itob(a[i + 2])
        y = i if a[i] == 1 else UInt64(3)
        if a[i] == 1:
            pass
        match a[i]:
            case 1:
                pass
            case 2:
                pass
        return i

    @arc4.abimethod
    def parts(self, i: UInt64) -> UInt64:
        self.x.value = Array((Array((UInt64(1), UInt64(2))), Array((UInt64(3),))))
        if self.x.value[1][i] == 3:
            pass
        return i

    @arc4.abimethod
    def field(self, i: UInt64) -> UInt64:
        self.p.value = Pack(Array((UInt64(1), UInt64(2))), i)
        if self.p.value.a[i] == 2:
            pass
        return i

    @arc4.abimethod
    def one(self, n: UInt64) -> UInt64:
        self.k.value = n
        k = self.k.value
        match k:
            case 3:
                return n + 1
        match self.k.get(default=UInt64(3)):
            case 4:
                return n + 2
        return k

    @arc4.abimethod
    def keep(self, i: UInt64, v: UInt64) -> None:
        self.m[i] = v

    @arc4.abimethod
    def ends(self, b: Bytes, n: UInt64) -> tuple[Bytes, Bytes, Bytes, Bytes, Bytes]:
        return op.extract(b, 0, 0), op.extract(b, 1, 0), op.extract(b, 1, n % 2), op.extract(b, UInt64(1), UInt64(0)), op.extract(b"abc", 2, 0)

    @arc4.abimethod
    def placed(self, a: Array[UInt64], n: UInt64) -> UInt64:
        r = ReferenceArray((a[1], n))
        return n + ReferenceArray((a[0], n)).length

    @subroutine
    def count(self, a: Array[UInt64], n: UInt64) -> UInt64:
        return ReferenceArray((a[1], n)).length

    @arc4.abimethod
    def counted(self, a: Array[UInt64], n: UInt64) -> UInt64:
        self.count(a, n)
        return n

    @arc4.abimethod
    def turns(self, a: Array[UInt64], n: UInt64) -> UInt64:
        t = a[0]
        for x in a:
            if x == n:
                t = x + 1
        u = t
        k = a[1]
        for x in a:
            v = k
            for y in urange(x % 3):
                k = a[2]
        return n

    @arc4.abimethod
    def copies(self, a: Array[UInt64], n: UInt64) -> UInt64:
        q = a[0]
        t = q
        for x in a:
            if x == n:
                t = q
        u = t
        return n

    @arc4.abimethod
    def drops(self, a: Array[UInt64], n: UInt64) -> UInt64:
        q = a[0]
        t = q
        for x in a:
            t = q
        u = t
        if n == 1:
            v = a[1]
        else:
            v = a[2]
        w = v
        return n

    @arc4.abimethod
    def swaps(self, a: Array[UInt64], n: UInt64) -> UInt64:
        t = a[1]
        u = t
        for x in a:
            t, u = u, t
        return n

    @arc4.abimethod
    def same(self, b: Bytes, i: UInt64) -> UInt64:
        s = op.extract(b, i, 4)
        for x in b:
            s = String.from_bytes(s).bytes
        return i

    @arc4.abimethod
    def always(self, i: UInt64) -> UInt64:
        assert self.m[i] == 5 or True
        return i

    @arc4.abimethod
    def either(self, a: Array[UInt64], n: UInt64) -> UInt64:
        x = a[n] == 1
        assert True or x
        y = a[0] == 1
        z = True or y
        if True or y:
            return n
        return a[n]

    @arc4.abimethod
    def chosen(self, i: UInt64, n: UInt64, b: bool) -> UInt64:
        if not self.x:
            self.x.value = Array((Array((UInt64(4), UInt64(5))),))
        v = i if self.x.value[0][i] == 1 else n
        v = UInt64(2) if self.x.value[0][i] == 1 and b else UInt64()
        w = arc4.UInt64(2) if self.x.value[0][i] == 1 else arc4.UInt64(3)
        t = b and self.x.value[0][n] == 1 if n % 2 == 0 else b
        v = n % 2 or self.x.value[0][i]
        v = self.x.value[0][i] if b else n
        match n % 7:
            case 2:
                v = i if self.x.value[0][i] == 1 and b and b else n
            case 3:
                v = i if self.x.value[0][i] == 1 else n + 1
            case 4:
                w = arc4.UInt64(2) if self.x.value[0][i] == 1 else arc4.UInt64(n)
            case 5:
                t = self.x.value[0][i] == 1 or b
            case 6:
                t = b or self.x.value[0][i] == 1
        return i

    @arc4.abimethod
    def never(self, a: Array[UInt64], n: UInt64) -> UInt64:
        t = a[0]
        for x in urange(n % 3):
            if False:
                t = x
        u = t
        if n == 1:
            t = a[1]
            for x in urange(n):
                if x == 1 and False:
                    t = x
            u = t
        if n == 2:
            t = a[2]
            for x in urange(n):
                while False and x == 1:
                    t = x
            u = t
        if False:
            t = a[9]
        return n
