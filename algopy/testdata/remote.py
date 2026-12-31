import typing

from algopy import (
    Account,
    Application,
    ARC4Contract,
    Asset,
    Bytes,
    FixedBytes,
    Global,
    OnCompleteAction,
    String,
    Txn,
    UInt64,
    arc4,
    gtxn,
    itxn,
    log,
    op,
    subroutine,
)


class Point(arc4.Struct):
    x: arc4.UInt64
    y: arc4.UInt64


class PartnerClient(arc4.ARC4Client, typing.Protocol):
    """Methods of a contract that is only known by its interface."""

    @arc4.abimethod
    def echo(self, a: arc4.UInt64) -> arc4.UInt64: ...

    @arc4.abimethod(name="shift", readonly=True)
    def moved(self, by: arc4.UInt8, p: Point) -> Point:
        """
        Moves a point
        """

    @arc4.abimethod(allow_actions=["OptIn"])
    def join(self, note: arc4.String) -> None: ...

    @arc4.abimethod(resource_encoding="index")
    def refs(self, a: Account, b: Asset, c: Application, d: Account) -> arc4.DynamicBytes: ...


@subroutine(inline=False)
def seen(a: UInt64) -> UInt64:
    log(a)
    return a


class Partner(ARC4Contract):
    @arc4.abimethod
    def half(self, a: UInt64) -> UInt64:
        return a // 2

    @arc4.abimethod
    def paid(self, a: UInt64, p: gtxn.PaymentTransaction, t: gtxn.Transaction) -> tuple[UInt64, UInt64]:
        return p.amount, t.fee

    @arc4.abimethod(allow_actions=["NoOp", "OptIn"])
    def text(self, b: Account, a: String) -> String:
        return a


class Remote(ARC4Contract):
    """Calls methods of an application that logs its last argument as the result."""

    @arc4.abimethod
    def halves(self, app: Application, a: UInt64) -> UInt64:
        r, t = arc4.abi_call(Partner.half, a, app_id=app)
        log(t.app_id, t.num_app_args, t.sender)
        return r + arc4.abi_call(Partner.half, 77, app_id=app)[0]

    @arc4.abimethod
    def order(self, app: Application, a: UInt64) -> arc4.UInt64:
        r, t = arc4.abi_call[arc4.UInt64](
            "take(uint64,uint64)uint64",
            seen(a),
            seen(a + 1),
            app_id=seen(app.id),
            note=op.itob(seen(a + 3)),
            fee=seen(a % 2),
        )
        log(t.fee, t.note, t.num_logs)
        return r

    @arc4.abimethod
    def client(self, app: Application, a: UInt64, p: Point) -> Point:
        r, _t = arc4.abi_call(PartnerClient.echo, a, app_id=app)
        assert r == a, "the echo is the argument"
        if a % 4 == 3:
            arc4.abi_call(PartnerClient.join, "note", app_id=app)
        b = arc4.abi_call[Bytes]("moved(uint8,byte[])byte[]", 5, b"bytes", app_id=app, fee=0)
        log(b[0], b[1].last_log)
        q = arc4.abi_call[Point]("same", p.copy(), app_id=app)[0]
        q.x = arc4.UInt64(a)
        return q

    @arc4.abimethod
    def shifted(self, app: Application, p: Point, a: UInt64) -> Point:
        return arc4.abi_call(PartnerClient.moved, a, p, app_id=app)[0]

    @arc4.abimethod
    def wrong(self, app: Application, a: UInt64) -> UInt64:
        two = Bytes(b"\x00\x01") if a % 2 else Bytes(b"\x00\x00")
        if a % 4 == 2:
            two = Bytes(b"\x00\x01x")
        r, t = arc4.abi_call[arc4.DynamicBytes]("other(uint64,byte[2])byte[]", a, two, app_id=app)
        if a % 8 == 4:
            arc4.abi_call[arc4.UInt32]("plain(uint64)uint32", a, app_id=app, note="bare")
        return t.fee + r.length

    @arc4.abimethod
    def refs(self, app: Application, asset: Asset, a: Account) -> None:
        t = arc4.abi_call("refs(account,asset,application,account,address)void", a, asset, app, Txn.sender, a, app_id=app)
        log(t.num_accounts, t.num_assets, t.num_apps, t.app_args(1), t.app_args(4), t.accounts(1))
        t = arc4.abi_call("infer", a, app, app, a, asset, Global.creator_address, app_id=app)
        log(t.accounts(3), t.apps(2), t.assets(0))

    @arc4.abimethod
    def grouped(self, app: Application, a: UInt64) -> UInt64:
        pay = itxn.Payment(receiver=Global.current_application_address, amount=a % 100)
        t = arc4.abi_call(
            "paid(pay,uint64,txn)void",
            pay,
            seen(a),
            itxn.AssetConfig(total=seen(a + 1), unit_name="U"),
            app_id=app,
            sender=Global.current_application_address,
        )
        log(t.group_index, t.num_logs, t.app_args(1))
        return t.num_app_args

    @arc4.abimethod
    def many(self, app: Application, a: UInt64, s: String) -> None:
        t = arc4.abi_call(
            "many", a, s, True, a, 5, a, a, a, a, a, a, a, a, a, a, s, app_id=app
        )
        log(t.num_app_args, t.app_args(15))
        t = arc4.abi_call("fifteen", a, s, True, a, 5, a, a, a, a, a, a, a, a, a, s, app_id=app)
        log(t.num_app_args, t.app_args(15))

    @arc4.abimethod
    def kept(self, app: Application, a: UInt64) -> UInt64:
        x = itxn.abi_call[UInt64]("one(uint64,(uint64,bool))uint64", a, (a, True), app_id=app, note="kept")
        y = x.copy()
        first = x.submit()
        y2 = itxn.abi_call[UInt64]("two", a, app_id=app).submit()
        itxn.submit_txns(y, itxn.Payment(receiver=Txn.sender))
        if a % 2:
            log(first.num_logs)
            return y2.result
        return y2.result + first.num_app_args

    @arc4.abimethod
    def held(self, app: Application, asset: Asset, a: UInt64) -> UInt64:
        """Keeps calls with places of resources and with an action, and reads an array in a loop."""
        x = itxn.abi_call(PartnerClient.refs, Txn.sender, asset, app, Global.current_application_address, app_id=app, note="held")
        t = x.submit()
        while a % 4 > 0:
            log(t.logs(a % 4), t.accounts(a % 3), t.num_accounts)
            a -= 1
        y = itxn.abi_call(PartnerClient.join, "x", app_id=app)
        if a % 8 == 4:
            y.submit()
        z = itxn.ApplicationCall(app_id=app, app_args=()).copy()
        return z.submit().num_app_args + t.num_app_args

    @arc4.abimethod
    def dynamic(self, app: Application, a: UInt64) -> None:
        how = OnCompleteAction.OptIn if a % 2 else OnCompleteAction.NoOp
        t = arc4.abi_call("m(uint64,application)void", a, app, app_id=app, on_completion=how)
        log(t.on_completion)
        r, t = arc4.abi_call(Partner.text, Txn.sender, "a text", app_id=app, on_completion=OnCompleteAction.NoOp)
        log(r)

    @arc4.abimethod
    def constants(self, app: Application, a: UInt64, b: FixedBytes[typing.Literal[4]]) -> None:
        t = arc4.abi_call(
            "chosen(uint8,uint128,uint64,string,byte[],byte[2],bool)void",
            1 if a > 3 else 2,
            7 if a > 4 else 300,
            5 if a > 5 else 6,
            "x" if a > 6 else "longer",
            b"y" if a > 7 else b"",
            b"no" if a % 2 else b"ne",
            True if a % 3 else False,
            app_id=app,
        )
        log(t.app_args(1), t.app_args(2), t.app_args(4), t.app_args(7))
        arc4.abi_call("given(string,bool,byte[2],uint512,ufixed64x2,byte[],byte[4])void", "x", True, b"ab", 5, 7, b, b, app_id=app)
        t = arc4.abi_call("infer", 1 if a > 3 else 2, True if a % 2 else False, b"x" if a > 9 else b"", b, app_id=app)
        log(t.app_args(0), t.app_args(4))
