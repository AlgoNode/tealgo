from algopy import ARC4Contract, Bytes, String, UInt64, arc4, log, subroutine, uenumerate, urange


@subroutine
def bump(n: UInt64) -> UInt64:
    log("bump", n)
    return n + 1


class Loops(ARC4Contract):
    def __init__(self) -> None:
        self.at = UInt64()

    @arc4.abimethod
    def ranges(self, a: UInt64, b: UInt64, c: UInt64) -> UInt64:
        total = UInt64(0)
        assert b < 50 or b > 2**64 - 3, "too many"
        for i in urange(b):
            if i > 50:
                break
            total += i
        for i in urange(a, b, c % 4):
            if i == 9:
                continue
            total = total * 3 + i
            total %= 1_000_003
            if total == 5:
                break
        else:
            total += 1000
        return total

    @arc4.abimethod
    def back(self, a: UInt64, b: UInt64, c: UInt64) -> UInt64:
        total = UInt64(1)
        for i in reversed(urange(a, b, c)):
            total = (total * 7 + i % 1000) % 1_000_003
            if total == 77:
                break
            if (b - a) // c > 40:
                return i
        for i, x in reversed(uenumerate(urange(a % 8, 20, 3))):
            total = (total * 7 + i * x) % 1_000_003
        for i, x in uenumerate(reversed(urange(a % 25, 20))):
            total = (total * 7 + i * x) % 1_000_003
        return total

    @arc4.abimethod
    def once(self, a: UInt64) -> UInt64:
        """Bounds are read once, and the loop counts by itself."""
        a %= 10
        n = UInt64(0)
        for i in urange(bump(a), bump(a + 5), bump(UInt64(0))):
            a = a + 1
            i += 100
            n += i
        return n + a

    @arc4.abimethod
    def bytes(self, b: Bytes) -> Bytes:
        out = Bytes()
        b = b[:20]
        for c in b:
            b += c
            if c == b"o":
                continue
            out = c + out
        for i, c in uenumerate(b[:9]):
            if i == 4:
                break
            out += c
        else:
            out += b"end"
        for c in reversed(b"abc" + b[:3]):
            out += c
        for i, c in reversed(uenumerate(b[:5])):
            if i != 2:
                out += c
        return out

    @arc4.abimethod
    def parts(self, a: UInt64, b: UInt64) -> UInt64:
        total = UInt64(0)
        for x in (a, b, a // 2 + 1):
            a = UInt64(3)
            total = total // 2 + x // 2
        for i, x in uenumerate((a, b)):
            total ^= x + i if x < 2**60 else i
        for x in reversed((a, b % 7, UInt64(5))):
            if x == 6:
                break
            total = total // 3 + x
        for s, n in ((String("a"), a), (String("bc"), b)):
            log(s, n)
        self.at = total
        total += self.at
        return total

    @arc4.abimethod
    def nested(self, a: UInt64, b: UInt64) -> UInt64:
        n = UInt64(0)
        for i in urange(a % 7):
            for j in urange(i, b % 9):
                if j == 3:
                    continue
                if j == 5:
                    break
                n += i * j
            else:
                n += 1
                continue
            while True:
                n += 10
                if n % 3 == 0:
                    break
        else:
            n += 100
        return n
