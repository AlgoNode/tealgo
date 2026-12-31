from algopy import (
    Account,
    ARC4Contract,
    BigUInt,
    Bytes,
    CompiledLogicSig,
    Global,
    String,
    TemplateVar,
    Txn,
    UInt64,
    arc4,
    compile_contract,
    compile_logicsig,
    itxn,
    log,
    logicsig,
    op,
    subroutine,
)
from shared.worded import Worded

LOWEST = 3


@logicsig(name="lasting")
def always() -> bool:
    return Txn.fee >= 2000


@logicsig
def capped(n: UInt64) -> bool:
    return Txn.fee + n % 100 < TemplateVar[UInt64]("CAP")


class Greeter(ARC4Contract):
    """Has a template of each kind."""

    def __init__(self) -> None:
        self.text = TemplateVar[String]("GREETING")

    @arc4.abimethod(create="require")
    def start(self, name: String) -> None:
        log(self.text, name)

    @arc4.abimethod
    def greet(self, name: String) -> String:
        assert TemplateVar[bool]("LOUD") or name != "x", "x is not loud"
        return self.text + " " + name

    @arc4.abimethod
    def numbers(self, n: UInt64) -> tuple[UInt64, BigUInt, Bytes, Account]:
        return n + TemplateVar[UInt64]("LEVEL"), TemplateVar[BigUInt]("HUGE"), TemplateVar[Bytes]("RAW"), TemplateVar[Account]("BOSS")


class Outer(ARC4Contract):
    @arc4.abimethod
    def size(self) -> UInt64:
        return compile_contract(Greeter, template_vars={"LEVEL": UInt64(1), "GREETING": String("in the middle")}).global_bytes


@subroutine
def owner(s: CompiledLogicSig, more: tuple[UInt64, CompiledLogicSig]) -> Account:
    return s.account if more[0] % 2 else more[1].account


@logicsig
def paying() -> bool:
    return Txn.receiver != compile_logicsig(always).account and Txn.amount < 5


class Holders(ARC4Contract):
    @arc4.abimethod
    def signer(self, signer: Account, n: UInt64) -> tuple[bool, bool, bool]:
        a, b = compile_logicsig(always), compile_logicsig(capped)
        log(owner(a, (n, b)))
        return signer == a.account, signer == b.account, signer == compile_logicsig(paying).account

    @arc4.abimethod
    def must(self, signer: Account) -> None:
        assert signer == compile_logicsig(always).account, "want the program always"

    @arc4.abimethod
    def pay(self, n: UInt64) -> UInt64:
        to = compile_logicsig(always)
        t = itxn.Payment(receiver=to.account, amount=100_000 + n % 10).submit()
        log(t.receiver)
        return t.amount + to.account.balance

    @arc4.abimethod
    def values(self, n: UInt64) -> tuple[bool, bool, bool]:
        cap = UInt64(2500)
        same = compile_logicsig(capped, template_vars={"CAP": cap})
        other = compile_logicsig(capped, template_vars={"CAP": UInt64(LOWEST + 40)})
        full = compile_logicsig(capped, template_vars_prefix="", template_vars={"TMPL_" + "CAP": UInt64(LOWEST * 14 + 1)})
        assert n < 60 or same != other, "never"
        if n > 5:
            log("big")
        given = compile_logicsig(capped).account
        return same.account == given, other.account == given, other.account == full.account

    @arc4.abimethod
    def make(self, name: String, n: UInt64) -> String:
        k = compile_contract(
            Greeter,
            template_vars={
                "GREETING": String("good evening"),
                "LOUD": False,
                "HUGE": BigUInt(2**70 + 1),
                "RAW": Bytes(b"\x00\xff"),
                "LEVEL": UInt64(9),
                "BOSS": Account("AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAY5HFKQ"),
            },
            extra_program_pages=1,
        )
        app = arc4.arc4_create(Greeter.start, "first", compiled=k).created_app
        got, _t = arc4.abi_call(Greeter.numbers, n, app_id=app)
        log(got[0], got[1], got[2], got[3])
        return arc4.abi_call(Greeter.greet, name, app_id=app)[0]

    @arc4.abimethod
    def prefixed(self, name: String) -> String:
        between = String(" and then ")
        k = compile_contract(Worded, template_vars={"BETWEEN": between}, template_vars_prefix="MY_")
        t = arc4.arc4_create(Worded.start, compiled=k)
        log(t.last_log)
        return arc4.abi_call(Worded.join, name, app_id=t.created_app)[0]

    @arc4.abimethod
    def nested(self, n: UInt64) -> UInt64:
        """The values for Outer are not those of what Outer holds."""
        k = compile_contract(Outer, template_vars={"LEVEL": UInt64(77)})
        app = arc4.arc4_create(Outer, compiled=k).created_app
        log(op.AppParamsGet.app_creator(app)[0] == Global.current_application_address)
        return arc4.abi_call(Outer.size, app_id=app)[0] + n
