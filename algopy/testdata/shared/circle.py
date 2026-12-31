from algopy import ARC4Contract, Application, UInt64, arc4, subroutine


class Turn(arc4.Struct):
    by: arc4.UInt64


@subroutine
def turned(a: UInt64) -> UInt64:
    return a ^ 1


class Circle(ARC4Contract):
    @arc4.abimethod
    def next(self, a: UInt64) -> UInt64:
        return turned(a)

    @arc4.abimethod
    def back(self, app: Application, a: UInt64) -> UInt64:
        from mixed import Mixed

        r, _t = arc4.abi_call(Mixed.circle, app, a, app_id=app)
        return r
