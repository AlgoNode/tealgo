from typing import Literal

from algopy import ARC4Contract, Account, BigUInt, Bytes, OnCompleteAction, String, UInt64, arc4, log, op, subroutine

LIMIT = 1000


@subroutine
def kind(n: UInt64) -> String:
    match n:
        case 0:
            return String("none")
        case 1 | 2 | 3:
            r = String("few")
        case UInt64(999) | UInt64(1001):
            return String("near")
        case _:
            return String("many")
    return r + "!"


class Matches(ARC4Contract):
    def __init__(self) -> None:
        self.special = UInt64(7)

    @arc4.abimethod
    def number(self, a: UInt64) -> String:
        text = kind(a)
        match a:
            case 5:
                text += "5"
            case self.special:
                text += "special"
        match a + 1:
            case 1:
                pass
            case 2:
                return text
        return text + "."

    @arc4.abimethod
    def bytes(self, a: Bytes, b: String) -> UInt64:
        n = UInt64(0)
        match a:
            case b"x" | b"none":
                n += 1
            case b"":
                n += 2
        match b:
            case "abc":
                n += 4
            case String("none"):
                n += 8
            case _:
                n += 16
        return n

    @arc4.abimethod
    def large(self, a: BigUInt, b: UInt64) -> UInt64:
        """A match compares bytes, so a zero in front matters."""
        n = UInt64(0)
        match a:
            case 1:
                n += 1
            case BigUInt(5):
                n += 2
        match a + b:
            case 1:
                n += 4
            case BigUInt(5):
                n += 8
            case 0:
                n += 16
            case _:
                n += 32
        return n

    @arc4.abimethod
    def rest(self, a: Account, flag: bool) -> UInt64:
        n = UInt64(0)
        match a:
            case op.Global.zero_address:
                n += 1
        match flag:
            case True:
                n += 2
            case False:
                n += 4
        for i in (UInt64(1), UInt64(2)):
            match i:
                case 1:
                    continue
                case _:
                    n += 8
        match op.Txn.on_completion:
            case OnCompleteAction.NoOp:
                log("no op")
            case _:
                log("other")
        return n

    @arc4.abimethod
    def words(self, a: UInt64, b: UInt64) -> UInt64:
        """match and case are also names, and a subject can start with a bracket."""
        n = UInt64(0)
        match (a + b) % 4:
            case 1:
                n += 1
            case 2:
                n += 2
        match(a * 2 + 1) // (b + 1):  # )
            case(1):
                n += 4
        match (a, b)[1]:
            case 3:
                n += 8
        match (
            # :
            a
        ) == b:
            case True:
                n += 16
        match = a % 8 + n
        case, type = b % 8, UInt64(1)
        match += case * 32
        match (match - 1) * type + case:
            case 16:
                match += 1024
        return match

    @arc4.abimethod
    def encoded(self, a: UInt64, b: arc4.UInt64, c: arc4.UInt256) -> UInt64:
        """A number as a case has the encoding of the type."""
        n = UInt64(0)
        match arc4.UInt8(a % 4):
            case 1:
                n += 1
            case 2 | 3:
                n += 2
        match arc4.UInt64(a % 4):
            case 0:
                n += 4
            case 3:
                n += 8
        match arc4.UInt512(a % 3):
            case 2:
                n += 16
        match arc4.Byte(255 if a % 2 else 7):
            case 0xFF:
                n += 32
        match b:
            case 0:
                n += 64
        match c:
            case 0 | 1:
                n += 128
            case _:
                n += 256
        return n

    @arc4.abimethod
    def others(self, a: UInt64, b: arc4.DynamicBytes) -> UInt64:
        n = UInt64(0)
        match arc4.Bool(a % 2 == 1):
            case True:
                n += 1
        match arc4.UFixedNxM[Literal[32], Literal[4]]("1.5" if a % 2 else "2.25"):
            case "1.5000":
                n += 2
        match b:
            case b"":
                n += 4
        match arc4.DynamicBytes(op.itob(a)[-1:]):
            case b"\x00" | b"\x01":
                n += 8
        return n
