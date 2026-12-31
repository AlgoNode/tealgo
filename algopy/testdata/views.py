from algopy import ARC4Contract, Bytes, CompiledContract, UInt64, arc4, compile_contract, itxn, log, subroutine


class Point(arc4.Struct):
    x: arc4.UInt64
    tags: arc4.DynamicBytes


class Line(arc4.Struct):
    a: Point
    b: Point
    name: arc4.String


@subroutine
def same(p: Point) -> Point:
    return p


@subroutine
def height(p: Point) -> UInt64:
    return p.x.as_uint64() + p.tags.length


class Empty(ARC4Contract):
    """Approves its creation."""


class Told(ARC4Contract):
    @arc4.abimethod(create="require")
    def make(self, n: UInt64) -> UInt64:
        return n + 1

    @arc4.abimethod(allow_actions=["UpdateApplication"])
    def renew(self, n: UInt64) -> UInt64:
        return n + 2


class Views(ARC4Contract):
    """Parts of values as arguments, and members that a later method declares."""

    @arc4.abimethod
    def total(self) -> tuple[UInt64, Bytes, bool]:
        assert self.ready, "set it first"
        return self.count + self.step, self.text, self.ready

    @arc4.abimethod(allow_actions=["NoOp", "OptIn"])
    def set(self, n: UInt64, text: Bytes) -> None:
        self.store(n, text)
        self.ready: bool = True

    @subroutine
    def store(self, n: UInt64, text: Bytes) -> None:
        if n > 5:
            self.count = n - 5
        else:
            self.count = self.half(n)
        self.step, self.text = UInt64(3), text[:9]

    @subroutine
    def half(self, n: UInt64) -> UInt64:
        return n // 2

    @arc4.abimethod
    def parts(self, line: Line, n: UInt64) -> UInt64:
        assert line.a == same(line.a) and same(line.b).x == line.b.x, "never"
        assert height(line.a) != n, "as high as n"
        assert n % 7 or height(line.b) + 1 > height(line.a), "a is above b"
        return height(line.b.copy())

    @arc4.abimethod
    def rows(self, all: arc4.DynamicArray[Line], i: UInt64) -> UInt64:
        assert height(all[i % 2].b) < 2**63, "too high"
        return all.length

    @arc4.abimethod
    def native(self, t: arc4.Tuple[arc4.UInt64, arc4.DynamicBytes, arc4.String]) -> tuple[Bytes, Bytes, UInt64]:
        n, data, text = t.native
        data.append(arc4.Byte(n.as_uint64() % 256))
        more = t.native[1]
        more.extend(data)
        return data.native, more.native, t.native[1].length + text.native.bytes.length

    @arc4.abimethod
    def custom(self, n: UInt64) -> UInt64:
        k = compile_contract(Empty)._replace(global_uints=n % 9, local_bytes=UInt64(2))
        extra, ints = k[2], k.global_uints
        log(extra, ints, k.global_bytes, k.local_uints, k.local_bytes)
        k = CompiledContract(k.approval_program, k.clear_state_program, UInt64(1), ints, UInt64(1), local_uints=n % 2, local_bytes=extra)
        app = arc4.arc4_create(Empty, compiled=k).created_app
        assert app.global_num_uint == n % 9
        made = arc4.arc4_create(Told, n)
        log(made.last_log, arc4.arc4_update(Told, 5, app_id=made.created_app).last_log)
        t = itxn.Payment(receiver=app.address, amount=n % 5).submit()
        return app.extra_program_pages + app.local_num_uint + t.amount
