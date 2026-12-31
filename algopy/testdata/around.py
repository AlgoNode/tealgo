from algopy import Bytes, Global, Txn, UInt64, arc4, gtxn, logicsig, op


@logicsig
def around(
    most: UInt64, call: gtxn.ApplicationCallTransaction, exact: arc4.Bool, paid: gtxn.PaymentTransaction, any: gtxn.Transaction
) -> bool:
    if exact.native:
        assert paid.amount == most, "another amount"
    assert Txn.close_remainder_to == Global.zero_address and Txn.rekey_to == Global.zero_address
    return paid.amount <= most and call.app_args(0) == Bytes.from_hex("01020304") and any.fee < 3000


@logicsig(validate_encoding="unsafe_disabled")
def after(call: gtxn.ApplicationCallTransaction, unused: gtxn.PaymentTransaction, n: UInt64) -> UInt64:
    assert Txn.group_index == 2
    return call.fee + op.btoi(op.arg(0)) - n - 1000 + Txn.fee // 2000
