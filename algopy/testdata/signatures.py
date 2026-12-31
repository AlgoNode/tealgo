from algopy import Account, Array, Bytes, Global, OnCompleteAction, String, Struct, TemplateVar, TransactionType, Txn, UInt64, arc4, logicsig, op, subroutine


class Limit(Struct):
    first: UInt64
    last: UInt64


@subroutine
def within(limit: Limit, n: UInt64) -> bool:
    return limit.first <= n and n <= limit.last


@logicsig
def plain() -> bool:
    assert Txn.fee <= 2000, "fee too high"
    return Txn.type_enum == TransactionType.Payment and Txn.amount < 1000 and Txn.rekey_to == Global.zero_address


@logicsig(name="Typed")
def typed(amount: UInt64, on: bool, name: String, to: Account, limit: Limit, list: Array[UInt64]) -> UInt64:
    assert within(limit, Txn.amount), "outside of the limit"
    if name == "to":
        assert Txn.receiver == to, "another receiver"
    if on:
        return Txn.amount - amount
    return list[Txn.amount % 4]


@logicsig(avm_version=12, scratch_slots=(3, 200))
def raw(n: arc4.UInt16, flags: tuple[bool, UInt64], a: Bytes, b: Bytes, fifth: arc4.String, sixth: UInt64) -> bool:
    op.Scratch.store(3, sixth)
    op.Scratch.store(200, a + b)
    assert op.arg(5) == op.itob(sixth)
    if sixth < 5:
        assert op.Scratch.load_bytes(200) == fifth.native.bytes, "other parts"
    return (n.as_uint64() + op.Scratch.load_uint64(3) == flags[1]) == flags[0]


@logicsig(validate_encoding="unsafe_disabled")
def loose(n: UInt64, unused: UInt64, last: Bytes) -> UInt64:
    if Txn.on_completion != OnCompleteAction.NoOp:
        op.err("no call")
    return n + last.length
