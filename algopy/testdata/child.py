from algopy import ARC4Contract, Bytes, LocalState, UInt64, arc4, compile_contract


class Grandchild(ARC4Contract):
    @arc4.abimethod
    def ping(self) -> UInt64:
        return UInt64(1)


class Child(ARC4Contract):
    """Is created by another contract, and holds one itself."""

    def __init__(self) -> None:
        self.start = UInt64(1)
        self.name = Bytes()
        self.points = LocalState(UInt64)

    @arc4.abimethod(create="require")
    def make(self, start: UInt64, name: Bytes) -> None:
        assert start != 13, "unlucky"
        self.start = start
        self.name = name

    @arc4.abimethod(create="require")
    def quick(self) -> UInt64:
        self.name = Bytes(b"quick")
        return UInt64(7)

    @arc4.abimethod
    def add(self, n: UInt64) -> UInt64:
        self.start += n
        return self.start

    @arc4.abimethod(allow_actions=["UpdateApplication"])
    def renew(self, name: Bytes) -> None:
        self.name = name

    @arc4.baremethod(allow_actions=["DeleteApplication"])
    def leave(self) -> None:
        pass

    @arc4.abimethod
    def nested(self) -> UInt64:
        app = arc4.arc4_create(Grandchild).created_app
        assert compile_contract(Grandchild).global_uints == 0
        return arc4.abi_call(Grandchild.ping, app_id=app)[0]
