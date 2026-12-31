from algopy import ARC4Contract, Array, Box, GlobalState, ReferenceArray, Struct, UInt64, arc4, subroutine


class S(Struct):
    x: UInt64


@subroutine
def f(a: Array[UInt64], n: UInt64) -> UInt64:
    a.append(n)
    return a.length


@subroutine
def mk(n: UInt64) -> Array[UInt64]:
    a = Array[UInt64]()
    a.append(n)
    return a


@subroutine
def hh(a: Array[UInt64]) -> Array[UInt64]:
    return (b := a.copy())


@subroutine
def h(a: Array[UInt64]) -> UInt64:
    b = hh(a)
    b.append(UInt64(1))
    return b.length


@subroutine
def two(a: Array[UInt64], b: Array[UInt64]) -> UInt64:
    a.append(UInt64(1))
    b.append(a[0])
    return b.length * 10 + a.length


class Named(ARC4Contract):
    """Values that get a name inside of an expression."""

    def __init__(self) -> None:
        self.b = Box(Array[UInt64])
        self.g = GlobalState(S)

    @arc4.abimethod
    def m_fresh(self, n: UInt64, w: Array[UInt64]) -> tuple[UInt64, UInt64]:
        a = (b := Array[UInt64]())
        b.append(n)
        return a.length, b.length

    @arc4.abimethod
    def m_copy(self, n: UInt64, w: Array[UInt64]) -> tuple[UInt64, UInt64]:
        a = (b := w.copy())
        b.append(n)
        a.append(n)
        return a.length, b.length

    @arc4.abimethod
    def m_call(self, n: UInt64, w: Array[UInt64]) -> tuple[UInt64, UInt64]:
        a = (b := mk(n))
        b.append(n)
        return a.length, b.length

    @arc4.abimethod
    def m_inner(self, n: UInt64, w: Array[UInt64]) -> tuple[UInt64, UInt64]:
        a = (b := (c := Array[UInt64]()))
        c.append(n)
        return a.length, b.length + c.length * 10

    @arc4.abimethod
    def m_pass(self, n: UInt64, w: Array[UInt64]) -> tuple[UInt64, UInt64]:
        x = f(b := Array[UInt64](), n)
        return x, b.length

    @arc4.abimethod
    def m_passcopy(self, n: UInt64, w: Array[UInt64]) -> tuple[UInt64, UInt64]:
        x = f((b := w.copy()), n)
        return x, b.length

    @arc4.abimethod
    def m_len(self, n: UInt64, w: Array[UInt64]) -> tuple[UInt64, UInt64]:
        x = (b := w.copy()).length
        b.append(n)
        return x, b.length

    @arc4.abimethod
    def m_index(self, n: UInt64, w: Array[UInt64]) -> tuple[UInt64, UInt64]:
        x = (b := w.copy())[0]
        b.append(n)
        return x, b.length

    @arc4.abimethod
    def m_tuple(self, n: UInt64, w: Array[UInt64]) -> tuple[UInt64, UInt64]:
        t = ((b := w.copy()), n)
        b.append(n)
        return t[0].length, b.length

    @arc4.abimethod
    def m_struct(self, n: UInt64, w: Array[UInt64]) -> tuple[UInt64, UInt64]:
        a = (b := S(n))
        b.x = UInt64(5)
        return a.x, b.x

    @arc4.abimethod
    def m_arc4(self, n: UInt64, w: Array[UInt64]) -> tuple[UInt64, UInt64]:
        a = (b := arc4.DynamicArray[arc4.UInt64]())
        b.append(arc4.UInt64(n))
        return a.length, b.length

    @arc4.abimethod
    def m_box(self, n: UInt64, w: Array[UInt64]) -> tuple[UInt64, UInt64]:
        self.b.value = (b := w.copy())
        b.append(n)
        return self.b.value.length, b.length

    @arc4.abimethod
    def m_state(self, n: UInt64, w: Array[UInt64]) -> tuple[UInt64, UInt64]:
        self.g.value = (b := S(n))
        b.x += 1
        return self.g.value.x, b.x

    @arc4.abimethod
    def m_choice(self, n: UInt64, w: Array[UInt64]) -> tuple[UInt64, UInt64]:
        a = (b := w.copy()) if n else Array[UInt64]()
        a.append(n)
        return a.length, n

    @arc4.abimethod
    def m_cond(self, n: UInt64, w: Array[UInt64]) -> tuple[UInt64, UInt64]:
        if b := w.copy():
            b.append(n)
        return w.length, b.length

    @arc4.abimethod
    def m_extend(self, n: UInt64, w: Array[UInt64]) -> tuple[UInt64, UInt64]:
        a = Array[UInt64]()
        a.extend(b := w.copy())
        b.append(n)
        return a.length, b.length

    @arc4.abimethod
    def m_loop(self, n: UInt64, w: Array[UInt64]) -> tuple[UInt64, UInt64]:
        t = UInt64(0)
        for v in (b := w.copy()):
            b.append(v)
            t += v
        return t, b.length

    @arc4.abimethod
    def m_copyof(self, n: UInt64, w: Array[UInt64]) -> tuple[UInt64, UInt64]:
        a = (b := w.copy()).copy()
        b.append(n)
        return a.length, b.length

    @arc4.abimethod
    def m_ret(self, n: UInt64, w: Array[UInt64]) -> tuple[UInt64, UInt64]:
        return h(w), n

    @arc4.abimethod
    def m_chain(self, n: UInt64, w: Array[UInt64]) -> tuple[UInt64, UInt64]:
        a = d = (b := Array[UInt64]())
        b.append(n)
        d.append(n)
        d.append(n)
        return a.length, b.length * 10 + d.length

    @arc4.abimethod
    def m_again(self, n: UInt64, w: Array[UInt64]) -> tuple[UInt64, UInt64]:
        b = Array[UInt64]()
        a = (b := w.copy())
        a.append(n)
        return a.length, b.length

    @arc4.abimethod
    def m_aug(self, n: UInt64, w: Array[UInt64]) -> tuple[UInt64, UInt64]:
        a = Array[UInt64]()
        a += (b := w.copy())
        b.append(n)
        return a.length, b.length

    @arc4.abimethod
    def m_both(self, n: UInt64, w: Array[UInt64]) -> tuple[UInt64, UInt64, UInt64]:
        x = two(b := w.copy(), c := mk(n))
        return x, b.length, c.length

    @arc4.abimethod
    def m_twice(self, n: UInt64, w: Array[UInt64]) -> tuple[UInt64, UInt64]:
        b = w.copy()
        x = two(b, (b := mk(n)))
        return x, b.length

    @arc4.abimethod
    def m_later(self, n: UInt64, w: Array[UInt64]) -> tuple[UInt64, UInt64]:
        b = w.copy()
        x = two((b := mk(n)), b.copy())
        return x, b.length

    @arc4.abimethod
    def m_reference(self, n: UInt64) -> tuple[UInt64, UInt64]:
        a = (b := ReferenceArray[UInt64]())
        b.append(n)
        (c := a).append(n)
        return a.length, c.length
