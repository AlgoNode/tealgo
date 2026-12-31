import typing

from algopy import ARC4Contract, BigUInt, Bytes, String, UInt64, arc4, log, logged_assert, logged_err, op, subroutine


@subroutine
def fib(n: UInt64) -> UInt64:
    if n < 2:
        return n
    return fib(n - 1) + fib(n - 2)


@subroutine
def even(n: UInt64, trace: Bytes) -> tuple[bool, Bytes]:
    if n == 0:
        return True, trace
    twice = n * 2
    a, b = odd(n - 1, trace + b"e")
    return a, b + op.itob(twice)


@subroutine
def odd(n: UInt64, trace: Bytes) -> tuple[bool, Bytes]:
    more = trace + b"o"
    if n == 0:
        return False, more
    a, b = even(n - 1, trace)
    return a, b + more


@subroutine
def depth(n: UInt64, limit: UInt64) -> UInt64:
    """Loops around its own call."""
    count = UInt64(1)
    left = n
    while left:
        left -= 1
        if n >= limit:
            break
        count += depth(left, limit)
    return count


@subroutine(inline=True)
def order(first: UInt64, second: UInt64, third: String) -> String:
    log(first, second)
    return third if first else String("none")


@subroutine(inline=False)
def shown(n: UInt64) -> UInt64:
    log("shown", n)
    return n


@subroutine
def stop(code: UInt64) -> typing.Never:
    log("stop")
    if code == 1:
        op.err()
    if code == 2:
        op.err("two")
    op.exit(code)


@subroutine
def search(n: UInt64) -> UInt64:
    """Has no effect, but its loop can fail."""
    while n != 3:
        n -= 1
    return n


@subroutine
def nothing(n: UInt64) -> None:
    """Has no result."""
    if n > 5:
        return
    log("small")


class Functions(ARC4Contract):
    def __init__(self) -> None:
        self.calls = UInt64(0)

    def count(self, by: UInt64) -> UInt64:
        self.calls += by
        return self.calls

    @subroutine
    def twice(self, n: UInt64) -> UInt64:
        return self.count(n) + self.count(by=n)

    @arc4.abimethod
    def recursion(self, a: UInt64) -> UInt64:
        before = a * 3
        return fib(a % 9) + before

    @arc4.abimethod
    def circle(self, a: UInt64) -> Bytes:
        ok, trace = even(a % 6, Bytes(b"x"))
        assert ok, "odd"
        return trace

    @arc4.abimethod
    def loops(self, a: UInt64, b: UInt64) -> UInt64:
        assert a % 3 != 2 and b % 4 != 3, "both"
        return depth(a % 5, b % 6)

    @arc4.abimethod
    def arguments(self, a: UInt64, b: UInt64) -> String:
        nothing(a)
        search(b % 8)
        return order(third=String("third"), second=shown(b), first=shown(a))

    @arc4.abimethod
    def state(self, a: UInt64) -> UInt64:
        return self.twice(a % 1000)

    @arc4.abimethod
    def ends(self, a: UInt64) -> UInt64:
        if a > 7:
            return a
        nothing(a)
        stop(a)
        return a

    @arc4.abimethod
    def errors(self, a: UInt64) -> None:
        logged_assert(a != 1, "01")
        logged_assert(a != 2, "two", "is 2", prefix="AER")
        if a == 3:
            logged_err("three", error_message="is 3")
        logged_assert(a != 4, "four", desc="four is not a good number")
        assert a != 5, "is 5"
        assert a != 6

    @arc4.abimethod
    def unset(self, a: UInt64) -> UInt64:
        if a > 5:
            x = a
            big = BigUInt(a)
        elif a == 3:
            big = BigUInt(4)
        if a != 4:
            assert big > 3, "small"
        return x + 1
