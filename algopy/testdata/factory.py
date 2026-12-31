from algopy import (
    Account,
    ARC4Contract,
    Application,
    Bytes,
    CompiledContract,
    Contract,
    OnCompleteAction,
    Txn,
    UInt64,
    arc4,
    compile_contract,
    itxn,
    log,
    op,
    subroutine,
)
from child import Child


class Plain(Contract):
    def __init__(self) -> None:
        self.x = UInt64(5)

    def approval_program(self) -> bool:
        assert Txn.num_app_args != 3, "three"
        log("plain")
        return True

    def clear_state_program(self) -> bool:
        return True


class Bare(ARC4Contract):
    @arc4.baremethod(create="require", allow_actions=["OptIn"])
    def start(self) -> None:
        log("bare")

    @arc4.baremethod(allow_actions=["UpdateApplication"])
    def renew(self) -> None:
        log("renewed")


@subroutine
def programs(n: UInt64) -> CompiledContract:
    return compile_contract(Child, global_uints=n, extra_program_pages=1)


@subroutine(inline=False)
def never() -> CompiledContract:
    return compile_contract(Factory)


class Factory(ARC4Contract):
    """Creates other contracts from their classes."""

    def __init__(self) -> None:
        self.child = Application(0)

    @arc4.abimethod
    def make(self, start: UInt64, name: Bytes) -> UInt64:
        t = arc4.arc4_create(Child.make, start, name, note="made")
        self.child = t.created_app
        log(t.global_num_uint, t.global_num_bytes, t.local_num_uint, t.extra_program_pages)
        return t.num_app_args

    @arc4.abimethod
    def quick(self) -> None:
        arc4.arc4_create(Child.quick)

    @arc4.abimethod
    def custom(self, n: UInt64) -> None:
        k = programs(n % 9)
        log(k.extra_program_pages, k.global_uints, k.global_bytes, k.local_uints, k.local_bytes)
        t = arc4.arc4_create(Child.make, 5, b"custom", compiled=k, fee=n % 2)
        log(t.extra_program_pages, t.global_num_uint)

    @arc4.abimethod
    def bare(self) -> None:
        t = arc4.arc4_create(Bare)
        log(t.on_completion)
        t = arc4.arc4_update(Bare, app_id=t.created_app)
        log(t.on_completion, t.last_log)

    @arc4.abimethod
    def plain(self) -> None:
        k = compile_contract(Plain)
        t = itxn.ApplicationCall(
            approval_program=k.approval_program,
            clear_state_program=k.clear_state_program,
            global_num_uint=k.global_uints,
        ).submit()
        log(t.created_app, t.last_log)

    @arc4.abimethod
    def use(self, n: UInt64) -> UInt64:
        assert self.child, "make one first"
        arc4.arc4_update(Child.renew, b"renewed", app_id=self.child)
        return arc4.abi_call(Child.add, n, app_id=self.child)[0]

    @arc4.abimethod
    def nested(self) -> UInt64:
        app = arc4.arc4_create(Child.make, 1, b"").created_app
        itxn.Payment(receiver=Account.from_bytes(op.sha512_256(b"appID" + op.itob(app.id))), amount=300_000).submit()
        return arc4.abi_call(Child.nested, app_id=app)[0]

    @arc4.abimethod
    def drop(self) -> None:
        itxn.ApplicationCall(app_id=self.child, on_completion=OnCompleteAction.DeleteApplication).submit()
        self.child = Application(0)
