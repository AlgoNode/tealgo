from algopy import ARC4Contract, Global, Txn, UInt64, arc4, itxn, log, subroutine, urange


@subroutine(inline=False)
def seen(a: UInt64) -> UInt64:
    log(a)
    return a


class Staged(ARC4Contract):
    """Builds groups of a size that only the call knows."""

    @arc4.abimethod
    def many(self, n: UInt64) -> UInt64:
        n = n % 7
        assert n, "at least one"
        for i in urange(n):
            itxn.Payment(receiver=Txn.sender, amount=seen(i), note="many").stage(begin_group=seen(i + 1) == 1)
        itxn.submit_staged()
        return n

    @arc4.abimethod
    def spread(self, n: UInt64, short: bool) -> None:
        self.add(n % 9, start=True)
        if not short:
            itxn.AssetConfig(total=n, unit_name="S").stage()
            self.add(n % 5, start=False)
        self.send()

    @arc4.abimethod
    def wrong(self, a: bool, b: bool) -> None:
        self.add(UInt64(1), start=a)
        self.add(UInt64(2), start=b)
        self.send()

    @subroutine
    def add(self, n: UInt64, *, start: bool) -> None:
        pay = itxn.Payment(receiver=Global.current_application_address)
        if n > 3:
            pay.set(amount=n, note="set")
        pay.stage(begin_group=start)

    @subroutine
    def send(self) -> None:
        itxn.submit_staged()
