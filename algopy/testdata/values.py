import algopy as al
from algopy import ARC4Contract, Bytes, GlobalState, String, UInt64, arc4, subroutine

BIG = 2**64 - 1
WORD = "ab" + "c"


@subroutine
def double(a: UInt64) -> UInt64:
    return a * 2


class Values(ARC4Contract):
    def __init__(self) -> None:
        self.n = UInt64(5)
        self.text = String(WORD)
        self.raw = Bytes(b"\x00\xff")
        self.flag = False
        self.wide = arc4.UInt64(BIG)
        self.short = arc4.String("")
        self.unset = GlobalState(bool)
        self.other = GlobalState(arc4.UInt64, key="o")

    def bump(self, by: UInt64) -> UInt64:
        self.n += by
        return self.n

    def never(self) -> bool:
        self.n = UInt64(0)
        return True

    @arc4.abimethod
    def numbers(self, a: UInt64, b: UInt64) -> UInt64:
        c = ((a & 1023) << 3) + (a >> b) + (~a % 7) + ((a ^ b) & 255)
        c = c + 1 | b % 16
        c -= 1
        c *= 2
        c //= 3
        return c + 2 ** (b & 7) + (100 - (b & 31)) + UInt64() + 7 % (b & 3 | 1)

    @arc4.abimethod
    def failing(self, a: UInt64, b: UInt64, which: UInt64) -> UInt64:
        if which == 0:
            return a + b
        elif which == 1:
            return a - b
        elif which == 2:
            return a * b
        elif which == 3:
            return a // b
        elif which == 4:
            return a % b
        elif which == 5:
            return a**b
        elif which == 6:
            return a << b
        elif which == 7:
            return a >> b
        assert False, "never"

    @arc4.abimethod
    def unused(self, a: UInt64, b: UInt64, s: arc4.String) -> UInt64:
        c = a // b
        c = a - b
        double(a)
        s.native
        c = UInt64(1)
        self.n
        for_later = a * a
        if c == a:
            for_later = double(b)
        return c

    @arc4.abimethod
    def order(self, a: UInt64) -> UInt64:
        x = self.n + self.bump(a) * 3 + self.n
        self.n += self.bump(UInt64(1))
        self.n = self.text_length() + self.bump(a)
        return x + self.keep(b=self.bump(a), a=self.bump(UInt64(2)))

    def text_length(self) -> UInt64:
        self.text += "."
        return self.text.bytes.length

    def keep(self, a: UInt64, b: UInt64) -> UInt64:
        """Tell the arguments apart."""
        return a + b * 1000

    @arc4.abimethod
    def logic(self, a: UInt64, b: UInt64, s: String) -> bool:
        x = a and b
        y = a or b or UInt64(9)
        z = s or String("none")
        if not (a and s) or b > 5 and self.never():
            x += 1
        q = a == 1 or self.never()
        w = bool(b) and not q
        assert a < b <= 1000 or x or s, "one of them"
        r = z == "none" if w else (s != z) != (a > b)
        return (1 < y < 10) == r

    @arc4.abimethod
    def loops(self, a: UInt64) -> UInt64:
        total = UInt64(0)
        i = a % 50
        while True:
            i += 1
            if i % 3 == 0:
                continue
            if i > 40:
                break
            j = UInt64(0)
            while j < i:
                j += 7
                total += j
            else:
                total += 1
        while i and total > 100:
            i -= 1
            total = total // 2 + 3
        return total

    @arc4.abimethod
    def encoded(self, a: arc4.UInt64, s: arc4.String, t: arc4.String) -> arc4.UInt64:
        extra = again = s
        assert extra == again and extra != t, "same"
        return a

    @arc4.abimethod
    def store(self, a: arc4.UInt64, s: arc4.String, b: Bytes, f: bool) -> Bytes:
        old = self.wide
        self.wide = a
        if s:
            self.short = s
        if a:
            self.other.value = a
        self.raw = b + b"\x01" + self.raw
        self.flag = self.flag == f
        self.unset.value = f
        assert self.wide != old or self.short == s, "changed"
        return b"<" + self.raw + s.native.bytes

    @arc4.abimethod
    def states(self, f: bool) -> bool:
        g = self.unset.get(f)
        if self.other:
            self.n = self.other.value.as_uint64()
            del self.other.value
            assert self.n != 3, "three"
        if f:
            del self.unset.value
        return g

    @arc4.abimethod
    def fresh(self) -> UInt64:
        """Read a key that may be gone."""
        return self.other.value.as_uint64()

    @al.arc4.baremethod(create="allow", allow_actions=["NoOp", "OptIn"])
    def any_time(self) -> None:
        self.n += 1

    def clear_state_program(self) -> bool:
        return self.n > 5
