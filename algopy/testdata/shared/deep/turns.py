from algopy import UInt64, subroutine

EVERY = 3


@subroutine
def down(a: UInt64) -> UInt64:
    # The other module imports this one, so that neither can be first.
    from shared.deep.sums import double
    from shared.deep import sums as more

    if a < 10:
        return a
    return up(a // 4) + double(UInt64(1)) + more.double(a % 2)


@subroutine
def up(a: UInt64) -> UInt64:
    return down(a) + EVERY
