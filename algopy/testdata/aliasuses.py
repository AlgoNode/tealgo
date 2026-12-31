import typing

from algopy import Account, Application, ARC4Contract, Array, BigUInt, Global, ImmutableArray, ReferenceArray, Txn, UInt64, arc4, logicsig, op, subroutine, uenumerate, urange


class Held(typing.NamedTuple):
    a: ReferenceArray[UInt64]
    n: UInt64


class Point(typing.NamedTuple):
    x: UInt64
    y: bool


@subroutine
def named(n: UInt64) -> ReferenceArray[UInt64]:
    a = ReferenceArray[UInt64]((UInt64(1), UInt64(2), UInt64(3)))
    b = a
    b.append(n)
    return a


@subroutine
def grown(t: tuple[ReferenceArray[UInt64], ReferenceArray[UInt64]]) -> None:
    t[0].append(t[1].length)


@subroutine
def through(t: tuple[ReferenceArray[UInt64], ReferenceArray[UInt64]]) -> tuple[ReferenceArray[UInt64], ReferenceArray[UInt64]]:
    return t


@subroutine
def early(a: ReferenceArray[UInt64], b: ReferenceArray[UInt64], n: UInt64) -> UInt64:
    if n % 2 == 0:
        return UInt64(0)
    a.pop()
    return b.length


class AliasUses(ARC4Contract, scratch_slots=(2, urange(40, 60), 200)):
    @arc4.abimethod
    def copies(self, n: UInt64) -> tuple[UInt64, UInt64, UInt64, UInt64, UInt64]:
        a = named(n)
        b = a
        c = Array(b)
        c.append(n)
        d = ReferenceArray(b)
        d.append(n)
        d.append(n)
        e = ImmutableArray(b)
        f = Array[UInt64]()
        f.extend(b)
        f.extend(a)
        a.extend(b)
        a.extend(Array[UInt64]((n, n)))
        b.extend(ImmutableArray[UInt64]((n,)))
        g = ImmutableArray[UInt64]((n,)) + b
        return c.length, d.length, e.length + g.length, f.length, a.length

    @arc4.abimethod
    def items(self, n: UInt64) -> tuple[UInt64, UInt64, bool]:
        a = named(n % 1000)
        b = a
        b[0] += n % 77
        b[n % 5] //= b[1]
        b[-1] += a[0]
        return a[0], a[-1] * 10 + b[-2], bool(b) and not not a

    @arc4.abimethod
    def walks(self, n: UInt64) -> tuple[UInt64, UInt64, UInt64, UInt64]:
        a = named(n % 1000)
        b = a
        s = UInt64(0)
        for v in reversed(b):
            s = s * 3 + v
        for i, v in reversed(uenumerate(b)):
            s = s * 3 + v * i
        for v in b:
            if a.length < 12:
                a.append(v + n % 10)
        long = b.length
        for v in b:
            s += v
            last = b.pop()
            a.append(last + v % 5)
        c = named(n % 1000)
        while a.length < 9:
            a, c = c, a
            a.append(s)
            c.append(long)
        return s, long, b.length, a.length

    @arc4.abimethod
    def held(self, n: UInt64) -> tuple[UInt64, UInt64, ImmutableArray[UInt64]]:
        a = named(n)
        t = Held(a, n)
        u = t._replace(a=named(n))
        u.a.append(n)
        t.a.append(u.a.length)
        w = ((a, n), (u.a, a))
        w[1][1][0] = n
        w[0][0].pop()
        w[1][0][1] = UInt64(5)
        grown((a, a))
        x, y = through((a, u.a))
        x.append(n)
        y.append(x.length)
        return a.length, u.a.length, y.freeze()

    @arc4.abimethod
    def kinds(self, n: UInt64) -> tuple[UInt64, BigUInt, Account, bool]:
        a = ReferenceArray[tuple[UInt64, bool]]()
        b = a
        b.append((n, True))
        a[0] = (n // 2, False)
        first = b[0]
        x, y = b.pop()
        p = ReferenceArray[Point]()
        q = p
        q.append(Point(n, n > 7))
        p[0] = p[0]._replace(x=n // 3)
        big = ReferenceArray[BigUInt]()
        huge = big
        huge.append(BigUInt(n))
        big[0] += 5
        who = ReferenceArray[Account]()
        them = who
        them.append(Txn.sender)
        apps = ReferenceArray[Application]()
        many = apps
        many.append(Global.current_application_id)
        assert apps[0].id == Global.current_application_id.id
        return first[0] // 2 + x // 2 + q[0].x // 2 + a.length, huge[0], who[0], q[0].y

    @arc4.abimethod
    def returns(self, n: UInt64) -> tuple[UInt64, UInt64]:
        a = named(n)
        b = a
        return early(a, b, n), b.length

    @arc4.abimethod
    def slots(self, n: UInt64) -> tuple[UInt64, UInt64, UInt64, UInt64]:
        a = named(n)
        b = a
        op.Scratch.store(2, n)
        op.Scratch.store(200, n)
        for i in urange(40, 60):
            op.Scratch.store(i, i)
        for i in urange(30):
            c = named(i)
            c.append(op.Scratch.load_uint64(i % 20 + 40))
            b.append(c.length + c[-1])
        return a.length, a[-1], op.Scratch.load_uint64(200), op.Scratch.load_uint64(2)

    def clear_state_program(self) -> bool:
        a = named(Txn.num_app_args)
        b = a
        return early(b, a, UInt64(1)) == 3


class AliasBase(ARC4Contract):
    @subroutine
    def kept(self, a: ReferenceArray[UInt64], n: UInt64) -> ReferenceArray[UInt64]:
        a.append(n)
        return a

    @arc4.abimethod
    def base(self, n: UInt64) -> tuple[UInt64, UInt64]:
        a = named(n)
        self.kept(a, n).append(n)
        b = self.kept(a, n).copy()
        b.append(n)
        return a.length, b.length


class AliasSuper(AliasBase):
    @subroutine
    def kept(self, a: ReferenceArray[UInt64], n: UInt64) -> ReferenceArray[UInt64]:
        b = super().kept(a, n)
        if n % 2 == 0:
            return b.copy()
        return AliasBase.kept(self, b, n)


class AliasMaker(ARC4Contract):
    """Makes a contract that has such arrays too."""

    @arc4.abimethod
    def make(self, n: UInt64) -> tuple[UInt64, UInt64, UInt64]:
        a = named(n)
        app = arc4.arc4_create(AliasBase).created_app
        b = a
        t, _txn = arc4.abi_call(AliasBase.base, n, app_id=app)
        b.append(t[0])
        return a.length, a[-1], t[1]


@logicsig
def alias_signature() -> bool:
    a = named(Txn.fee // 1000)
    b = a
    grown((b, a))
    return a[-1] == 4 and early(a, b, Txn.fee // 1000) == 4
