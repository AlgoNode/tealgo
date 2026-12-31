from algopy import ARC4Contract, Global, OpUpFeeSource, UInt64, arc4, ensure_budget, op, subroutine, urange


@subroutine
def goal(n: UInt64) -> UInt64:
    # In the middle between what two numbers of calls give, so that a small
    # difference of the cost before it does not count.
    return n % 14 * 672 + 500


class Budget(ARC4Contract):
    @arc4.abimethod
    def credit(self, want: UInt64) -> bool:
        ensure_budget(goal(want))
        return Global.opcode_budget() + 100 > goal(want)

    @arc4.abimethod
    def account(self, want: UInt64) -> bool:
        ensure_budget(goal(want), OpUpFeeSource.AppAccount)
        return Global.opcode_budget() + 100 > goal(want)

    @arc4.abimethod
    def any(self, want: UInt64) -> bool:
        ensure_budget(goal(want), fee_source=OpUpFeeSource.Any)
        return Global.opcode_budget() + 100 > goal(want)

    @arc4.abimethod
    def chosen(self, want: UInt64, choice: bool) -> bool:
        ensure_budget(goal(want), OpUpFeeSource.GroupCredit if choice else OpUpFeeSource.AppAccount)
        return Global.opcode_budget() + 100 > goal(want)

    @arc4.abimethod
    def work(self, rounds: UInt64) -> UInt64:
        ensure_budget(6000)
        hash = op.itob(rounds)
        for _i in urange(rounds % 90):
            hash = op.sha256(hash)
        return op.extract_uint64(hash, 0)
