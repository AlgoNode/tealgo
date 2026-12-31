from algopy import ARC4Contract, Application, Asset, BigUInt, Bytes, OnCompleteAction, UInt64, arc4, op, subroutine


@subroutine
def pick(first: bool, a: UInt64, b: UInt64) -> UInt64:
    return a if first else b


class Numbers(ARC4Contract):
    """
    Arithmetic of all
      kinds of numbers.
    """

    @arc4.abimethod
    def words(self, a: UInt64, b: UInt64) -> UInt64:
        if a < b:
            return b - a + (a & b) + (a | b) % 7
        elif a == b:
            return (a ^ 5) * 2
        c = a // b
        c **= 2
        c <<= 1
        c >>= 2
        return ~c

    @arc4.abimethod
    def mixed(self, a: UInt64, flag: bool) -> UInt64:
        x = a + True
        x += flag
        x = flag + x
        return x * (flag | a) + 3 % UInt64(2) + 2**x // 9

    @arc4.abimethod
    def large(self, a: BigUInt, b: BigUInt, c: UInt64) -> BigUInt:
        total = a + b
        if total > c:
            total -= c
        if total:
            total = total % (b + 1) * 3
        return (total | c) ^ (b & 255)

    @arc4.abimethod
    def divide(self, a: BigUInt, b: BigUInt) -> BigUInt:
        assert b != 0, "no divisor"
        return a // b + op.bsqrt(a) * op.bsqrt(144) + op.bsqrt(10 if a > b else 2**70)

    @arc4.abimethod
    def beyond(self, a: BigUInt, b: BigUInt, compare: bool) -> bool:
        """A result can have more than 64 bytes, an operand cannot."""
        if compare:
            return a * 2**300 > b
        return (b * 2**300 % 1000).bytes.length > 1

    @arc4.abimethod
    def order(self, a: BigUInt, b: UInt64, flag: bool) -> Bytes:
        r = Bytes()
        for x in (a < b, a <= b, b < a, b >= a, a == b, b != a, a == 5, 5 == a, 7 > b, flag < True, flag == 1):
            r += b"y" if x else b"n"
        return r

    @arc4.abimethod
    def chain(self, a: UInt64, b: UInt64, c: UInt64) -> bool:
        return 1 < a <= pick(a > 5, b, c) != c < 2**63

    @arc4.abimethod
    def truth(self, a: UInt64, b: BigUInt, c: bool) -> UInt64:
        n = UInt64(0)
        if a and b:
            n += 1
        if not b or c:
            n += 2
        if bool(a) == c:
            n += 4
        n += 8 if not (a or c) else 16
        n += 32 * op.bitlen(a and 4) + 1000 * op.bitlen(op.itob(a)[:a % 9] or b"hello")
        return n

    @arc4.abimethod
    def values(self, a: UInt64, b: UInt64) -> UInt64:
        x = a and b
        y = a or b
        assert x or y or not a
        return UInt64(0 or (3 if a else 5)) + x // 2 + y // 2

    @arc4.abimethod
    def walrus(self, a: UInt64) -> UInt64:
        if (half := a // 2) > 10:
            return half
        while (half := half + 3) < 20:
            pass
        return half

    @arc4.abimethod
    def literals(self, c: bool, x: UInt64) -> bool:
        return x == -(-1 if c else 0) or ((1 if c else 2) - 1) + x > 5

    @arc4.abimethod
    def references(self, asset: Asset, app: Application) -> UInt64:
        if asset and app != 7:
            return asset.id + app.id
        if asset == Asset() or app:
            return UInt64(1)
        return app.id - asset.id

    @arc4.abimethod
    def actions(self, action: UInt64) -> OnCompleteAction:
        if action > OnCompleteAction.CloseOut + 1:
            return OnCompleteAction.DeleteApplication
        return op.Txn.on_completion

    @arc4.abimethod
    def wide(self, a: UInt64, b: UInt64) -> UInt64:
        high, low = op.mulw(a, b)
        carry, total = op.addw(low, a)
        assert carry <= 1
        return high ^ total
