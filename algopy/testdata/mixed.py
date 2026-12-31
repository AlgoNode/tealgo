import typing

from algopy import (
    Account,
    Application,
    ARC4Contract,
    Asset,
    Bytes,
    Global,
    Txn,
    UInt64,
    arc4,
    itxn,
    log,
    subroutine,
    urange,
)
from shared.circle import Circle, turned

if typing.TYPE_CHECKING:
    from shared.circle import Turn

ZERO = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAY5HFKQ"


class Paid(typing.NamedTuple):
    what: UInt64
    payment: itxn.PaymentInnerTransaction


@subroutine(inline=False)
def seen(a: UInt64) -> UInt64:
    log(a)
    return a


class Target(ARC4Contract):
    @arc4.abimethod
    def one(self, a: UInt64) -> UInt64:
        return a

    @arc4.abimethod(name="renamed", resource_encoding="index")
    def two(self, a: Application, b: Account) -> tuple[UInt64, arc4.String]:
        return a.id, arc4.String("two")


class Mixed(ARC4Contract):
    """Inner transactions inside of tuples and as arguments of others."""

    @arc4.abimethod
    def late(self, app: Application, a: UInt64) -> UInt64:
        pay = itxn.Payment(receiver=Global.current_application_address, amount=seen(a % 7))
        call = itxn.abi_call[UInt64]("last(pay,uint64)uint64", pay, seen(a), app_id=app, fee=0)
        pay.set(amount=seen(a % 5), note="late")
        done = call.submit()
        log(done.group_index, done.num_app_args)
        if a > 6:
            pay.set(note="again")
            done = call.submit()
        return done.result

    @arc4.abimethod
    def direct(self, app: Application, a: UInt64) -> UInt64:
        pay = itxn.Payment(receiver=Txn.sender, note="first")
        done = itxn.abi_call[UInt64](
            "last(pay,acfg,uint64)uint64",
            pay,
            itxn.AssetConfig(total=seen(a % 9)),
            seen(a),
            app_id=app,
        ).submit()
        return done.result + done.group_index

    @arc4.abimethod
    def tuples(self, a: UInt64) -> None:
        both = (
            itxn.Payment(receiver=Txn.sender, amount=seen(a % 3), note="x"),
            itxn.AssetConfig(total=a, unit_name="U"),
        )
        x, y = itxn.submit_txns(both[0], both[1])
        log(x.amount, y.total, y.created_asset)
        both[0].set(amount=2, note="y")
        rest = itxn.submit_txns(both[1], both[0], itxn.Payment(receiver=Txn.sender), both[0])[1:-1]
        log(rest[0].amount, rest[0].note, rest[1].note, rest[1].group_index)
        all = (a, rest, seen(a))
        kept = all
        if a > 5:
            all = (seen(a + 1), itxn.submit_txns(both[0], both[0]), a)
        log(all[0], all[1][0].note, all[1][1].amount, all[2], kept[1][0].group_index)
        log(all[-2][-2].note, kept[-2][-1].amount)
        three = itxn.submit_txns(both[0], itxn.Payment(receiver=Txn.sender, note="m", amount=1), both[0])
        tail = three[1:]
        log(tail[0].note, tail[0].amount, tail[1].note)

    @arc4.abimethod
    def records(self, a: UInt64) -> UInt64:
        p = Paid(what=a, payment=itxn.Payment(receiver=Txn.sender, amount=a % 4).submit())
        q = Paid(seen(a), itxn.Payment(receiver=Txn.sender, note="q").submit()).payment
        r = p.payment
        w, (s, t) = a, itxn.submit_txns(
            itxn.Payment(receiver=Txn.sender, amount=1), itxn.Payment(receiver=Txn.sender, amount=2)
        )
        u = s
        s, t = t, u
        log(q.note, s.amount, t.amount, w)
        return p.what + r.amount

    @arc4.abimethod
    def signatures(self, a: Account, x: Bytes) -> tuple[bool, bool]:
        log(arc4.arc4_signature(Target.one), arc4.arc4_signature(Target.two), arc4.arc4_signature(Circle.next))
        log(arc4.arc4_signature(Mixed.signatures), arc4.arc4_signature(Resources.nested))
        if a == ZERO:
            log("zero")
        return a != ZERO, "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAY5HFKQ" == Account(ZERO)

    @arc4.abimethod
    def circle(self, app: Application, a: UInt64) -> UInt64:
        from shared.circle import Circle as Round

        r, _t = arc4.abi_call(Round.next, a, app_id=app)
        return turned(r)

    @arc4.abimethod
    def arrays(self, app: Application, a: UInt64) -> UInt64:
        given = (Bytes(b"renamed"), Bytes(b"more"), Bytes(b"last"))
        who = (Txn.sender, Global.current_application_address)
        t = itxn.ApplicationCall(app_id=app, app_args=given, accounts=who, apps=(app, Global.current_application_id)).submit()
        log(t.logs(a % 4), t.app_args(a % 3), t.accounts(a % 3), t.apps(2).id, t.num_logs)
        if a > 3:
            pay = itxn.Payment(receiver=Txn.sender, amount=a % 4).submit()
        while itxn.Payment(receiver=Txn.sender, amount=a % 3).submit().amount > 0:
            a -= 1
        return pay.amount


class Resources(ARC4Contract):
    @arc4.abimethod(resource_encoding="index")
    def nested(self, a: Asset, pair: tuple[UInt64, Asset]) -> UInt64:
        return pair[0] % 100 + a.id

    @arc4.abimethod(resource_encoding="index")
    def used(self, a: Application, b: Account) -> UInt64:
        """Looks up the account that it does not need, because calls has to give one too."""
        x = a.id
        for i in urange(x % 20):
            if i > 5:
                x += i
                log(x)
        return x

    @arc4.abimethod
    def calls(self, a: UInt64) -> UInt64:
        n = self.used(Application(a % 9), Txn.sender)
        return n + self.used(Application(a % 7), Global.zero_address)
