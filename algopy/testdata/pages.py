from algopy import ARC4Contract, Bytes, CompiledContract, String, UInt64, arc4, compile_contract, itxn, log, logicsig, op, subroutine

SALTED = True


class Small(ARC4Contract, autosalt=not SALTED):
    @arc4.abimethod(create="require")
    def make(self) -> None:
        log("made")

    @arc4.abimethod
    def half(self, n: UInt64) -> UInt64:
        assert n % 5 != 1, "not one"
        return n // 2


# Its program needs more than one page of 4,096 bytes.
class Large(Small, autosalt=SALTED):
    @arc4.abimethod
    def words(self, n: UInt64) -> Bytes:
        match n % 3:
            case 0:
                text = Bytes(b"red" * 700)
            case 1:
                text = Bytes(b"green" * 420) + op.itob(n)
            case _:
                text = Bytes(b"blue" * 525)
        return text[n % 2000 :][:200]


class Pages(ARC4Contract):
    @subroutine
    def size(self, pages: tuple[Bytes, Bytes, Bytes, Bytes]) -> UInt64:
        total = UInt64(0)
        for page in pages:
            total += page.length
        return total

    @arc4.abimethod
    def small(self) -> UInt64:
        k = compile_contract(Small)
        one, two, three, four = k.approval_program
        assert one.length and not two, "one page"
        log(three, k.clear_state_program[3], four, sep=",")
        return k.clear_state_program[2].length + k.extra_program_pages

    @arc4.abimethod
    def large(self, n: UInt64) -> Bytes:
        k = compile_contract(Large)
        assert k.approval_program[0].length == 4096 and k.approval_program[1], "two pages"
        assert self.size(k.approval_program) > 6300
        app = arc4.arc4_create(Large.make, compiled=k).created_app
        log(app.extra_program_pages > 2)
        return arc4.abi_call(Large.words, n, app_id=app)[0]

    @arc4.abimethod
    def pieces(self, n: UInt64, name: String) -> UInt64:
        k = compile_contract(Large)
        a, b, c, d = k.approval_program
        k = CompiledContract((a, b, c, d), k.clear_state_program, UInt64(3), n % 4, UInt64(0), UInt64(0), UInt64(0))
        app = arc4.arc4_create(Large.make, compiled=k, note=name.bytes).created_app
        t = itxn.ApplicationCall(app_id=app, app_args=(arc4.arc4_signature("words(uint64)byte[]"), op.itob(n))).submit()
        log(t.last_log)
        t = itxn.ApplicationCall(
            approval_program=(Bytes(b"\x0b"), Bytes(b"\x81"), Bytes(b"\x01"), d),
            clear_state_program=Bytes(b"\x0b\x81\x01"),
        ).submit()
        return app.global_num_uint + t.num_approval_program_pages


@logicsig(autosalt=False)
def unsalted(n: UInt64) -> bool:
    return n == 7


@logicsig(autosalt=SALTED, name="always")
def salted(n: UInt64) -> UInt64:
    return n % 3
