import typing

from algopy import (
    ARC4Contract,
    Account,
    Application,
    Array,
    Asset,
    BigUInt,
    Bytes,
    Global,
    OnCompleteAction,
    String,
    TransactionType,
    Txn,
    UInt64,
    arc4,
    gtxn,
    itxn,
    log,
    op,
    subroutine,
    urange,
)


@subroutine(inline=False)
def seen(a: UInt64) -> UInt64:
    log(a)
    return a


@subroutine(inline=False)
def who(a: UInt64) -> Account:
    log("who", a)
    return Txn.sender if a % 2 else Global.current_application_address


@subroutine
def paid(p: gtxn.PaymentTransaction, t: gtxn.TransactionBase) -> UInt64:
    return p.amount + t.fee


class Payments(ARC4Contract):
    """Reads the group and sends inner transactions."""

    def __init__(self) -> None:
        self.sent = UInt64(0)

    @arc4.abimethod
    def order(self, a: UInt64) -> None:
        a = a % 1000
        itxn.Payment(
            amount=seen(a),
            note=op.itob(seen(a + 1)),
            fee=seen(a % 2) * 1000,
            receiver=who(a),
        ).submit()
        x = itxn.Payment(receiver=who(a + 1), note="first", amount=seen(a + 2))
        x.set(note=op.itob(seen(a + 3)), fee=seen(UInt64(7)) * 0 + 1000, amount=seen(a + 4))
        x.submit()

    @arc4.abimethod
    def changed(self, a: UInt64) -> UInt64:
        x = itxn.Payment(receiver=Txn.sender, amount=a % 100)
        if a % 3 == 0:
            x.set(note="three", amount=33)
        elif a % 3 == 1:
            x = itxn.Payment(receiver=Global.current_application_address)
        y = x.copy()
        y.set(note=b"copy")
        first = x.submit()
        second = y.submit()
        log(first.note, second.note, first.amount, second.receiver, sep="|")
        return first.amount + second.amount

    @arc4.abimethod
    def loops(self, n: UInt64) -> UInt64:
        n = n % 4
        total = UInt64(0)
        note = Bytes(b"early")
        for i in urange(n):
            x = itxn.Payment(receiver=Txn.sender, note=note)
            if i == 1:
                x.set(close_remainder_to=Global.zero_address, note="late")
            elif i == 2:
                x.set(amount=total + i)
            sent = x.submit()
            total += sent.amount + 1
            note += sent.note
            log(sent.note, sent.type_bytes, sent.group_index)
        self.sent += total
        return total

    @arc4.abimethod
    def groups(self, a: UInt64) -> tuple[UInt64, UInt64]:
        a = a % 50
        first = itxn.Payment(receiver=Txn.sender, amount=a, note="1")
        x, y = itxn.submit_txns(first, itxn.AssetConfig(total=a + 1, unit_name="U", asset_name=String("name"), decimals=2, manager=Txn.sender))
        all = itxn.submit_txns(
            itxn.AssetTransfer(xfer_asset=y.created_asset, asset_receiver=Global.current_application_address, asset_amount=0),
            itxn.AssetConfig(total=5, default_frozen=a > 5, url=b"url", metadata_hash=op.bzero(32)),
            first,
        )
        log(x.amount, y.unit_name, y.asset_name, y.created_asset.id > 0, all[2].note, all[1].default_frozen, all[1].url)
        assert all[1].created_asset.id == y.created_asset.id + 2, "next asset"
        return x.amount, all[1].total

    @arc4.abimethod
    def assets(self, a: UInt64) -> UInt64:
        made = itxn.AssetConfig(total=1000, freeze=Global.current_application_address, clawback=Global.current_application_address, reserve=Txn.sender,
            manager=Global.current_application_address).submit().created_asset
        moved = itxn.AssetTransfer(xfer_asset=made, asset_receiver=Global.current_application_address, asset_amount=a % 2000,
            asset_sender=Global.current_application_address).submit()
        frozen = itxn.AssetFreeze(freeze_asset=made, freeze_account=Global.current_application_address, frozen=a % 2 == 0).submit()
        itxn.AssetConfig(config_asset=made).submit()
        return moved.asset_amount + frozen.frozen

    @arc4.abimethod
    def generic(self, a: UInt64) -> UInt64:
        kind = TransactionType.Payment if a % 2 else TransactionType.AssetTransfer
        r = itxn.InnerTransaction(
            note="any",
            type=kind,
            fee=0,
        ).submit()
        return r.type

    @arc4.abimethod
    def before(self, p: gtxn.PaymentTransaction, a: UInt64, t: gtxn.Transaction) -> UInt64:
        assert p.receiver == Global.current_application_address or p.amount < 5, "receiver"
        log(p.group_index < t.group_index, t.type, t.note, p.sender, p.txn_id == op.bzero(32), sep="/")
        return paid(p, t) + a % 100

    @arc4.abimethod
    def before_all(self, a: gtxn.AssetConfigTransaction, b: gtxn.ApplicationCallTransaction) -> UInt64:
        log(a.unit_name, a.created_asset.id, a.total, a.manager)
        return b.num_app_args + b.app_id.id + b.created_app.id + b.num_logs

    @arc4.abimethod
    def places(self, i: UInt64) -> UInt64:
        other = gtxn.Transaction(i % 4)
        if other.type == TransactionType.ApplicationCall:
            call = gtxn.ApplicationCallTransaction(i % 4)
            log(call.on_completion, call.num_app_args, call.app_args(0) if call.num_app_args else Bytes(b"none"))
        elif other.type == TransactionType.Payment:
            return gtxn.PaymentTransaction(other.group_index).amount
        return other.fee
