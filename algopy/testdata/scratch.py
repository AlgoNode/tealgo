from algopy import ARC4Contract, Bytes, Txn, UInt64, arc4, log, op, subroutine, urange


@subroutine
def busy(n: UInt64) -> UInt64:
    a, b, c = n + 1, n + 2, n + 3
    for i in urange(n % 9):
        a, b, c = b, c, a + i
    return a * b % 1000 + c


class Scratch(ARC4Contract, scratch_slots=(0, 1, urange(2, 6), urange(10, 30, 5), 255)):
    @arc4.abimethod
    def keep(self, n: UInt64, text: Bytes) -> UInt64:
        op.Scratch.store(0, n)
        op.Scratch.store(1, text)
        op.Scratch.store(255, n)
        op.Scratch.store(20, b"twenty")
        got = busy(n % 1000)  # its variables must not touch the slots
        log(op.Scratch.load_bytes(1))
        log(op.Scratch.load_bytes(20))
        assert op.Scratch.load_uint64(0) == op.Scratch.load_uint64(255)
        return got + op.Scratch.load_uint64(5)

    @arc4.abimethod
    def any(self, slot: UInt64, n: UInt64) -> UInt64:
        at = slot % 4 + 2
        op.Scratch.store(at, n)
        op.Scratch.store(op.select_uint64(10, 25, slot > 3), Txn.sender)
        total = UInt64(0)
        for i in urange(2, 6):
            total ^= op.Scratch.load_uint64(i)
        return total + busy(slot % 10)

    @arc4.abimethod
    def mixed(self, slot: UInt64) -> Bytes:
        op.Scratch.store(3, b"text")
        op.Scratch.store(4, 4)
        return op.Scratch.load_bytes(slot % 4 + 2)

    @arc4.abimethod
    def swap(self, a: UInt64, b: UInt64) -> tuple[UInt64, UInt64]:
        op.Scratch.store(2, a)
        op.Scratch.store(3, b)
        kept = op.Scratch.load_uint64(2)
        op.Scratch.store(2, op.Scratch.load_uint64(3))
        op.Scratch.store(3, kept)
        return op.Scratch.load_uint64(2), op.Scratch.load_uint64(3)

    @arc4.abimethod
    def end(self, n: UInt64) -> UInt64:
        if n == 1:
            op.exit(1)
        if n == 2:
            op.exit(0)
        if n == 3:
            op.err("three")
        if n > 1000:
            op.err()
        return n
