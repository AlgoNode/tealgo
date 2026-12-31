from algopy import BigUInt, Bytes, Contract, Global, String, Txn, UInt64, log, op, subroutine, uenumerate, urange


@subroutine
def digits(n: UInt64) -> Bytes:
    """Writes a number in decimal."""
    if n < 10:
        return Bytes(b"0123456789")[n]
    return digits(n // 10) + digits(n % 10)


class Plain(Contract, name="Raw"):
    """Reads its arguments itself."""

    def __init__(self) -> None:
        self.count = UInt64(0)
        self.last = Bytes(b"")

    def approval_program(self) -> UInt64:
        if Txn.on_completion:
            return UInt64(Txn.num_app_args > 1)
        self.count += 1
        longest = Bytes()
        for i in urange(Txn.num_app_args):
            arg = Txn.application_args(i)
            if arg.length > longest.length:
                longest = arg
            match arg:
                case b"none" | b"abc":
                    log("known", i)
                case b"\x80":
                    op.exit(i)
        for i, c in uenumerate(longest[:5]):
            log(digits(i * 1000 + op.btoi(c)))
        assert longest != self.last, "again"
        self.last = longest[:64]
        big = BigUInt.from_bytes(longest)
        if longest.length > 64:
            return op.btoi((big * 2).bytes)
        log(big // 7 + 1, self.is_mine())
        return self.count + String.from_bytes(longest).bytes.length

    @subroutine
    def is_mine(self) -> bool:
        return Txn.sender == Global.creator_address

    def clear_state_program(self) -> bool:
        return Txn.num_app_args != 1
