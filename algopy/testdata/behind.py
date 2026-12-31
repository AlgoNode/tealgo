import abc
import typing

from algopy import Account, Application, ARC4Contract, Array, Asset, FixedArray, Global, GlobalState, String, UInt64, arc4, subroutine


class Many(ARC4Contract):
    @arc4.abimethod(resource_encoding="index")
    def many(
        self, a: UInt64, b: UInt64, c: UInt64, d: UInt64, e: UInt64, f: UInt64, g: UInt64, h: UInt64, i: UInt64, j: UInt64,
        k: UInt64, l: UInt64, m: UInt64, who: Account, text: String, app: Application, last: UInt64, coin: Asset,
    ) -> tuple[UInt64, UInt64, Account, UInt64, String]:
        """Has more arguments than a call.

        :param int a: the first one
        :type b: int
        :param nobody: no parameter
        :raises AssertionError: if it is not the caller
        :note: nothing
        """
        return last, app.id, who, coin.id, text


class Few(ARC4Contract):
    @arc4.abimethod(resource_encoding="index")
    def few(self, who: Account, coin: Asset, app: Application) -> tuple[Account, UInt64]:
        return who, coin.id + app.id


class Base(ARC4Contract, abc.ABC):
    @abc.abstractmethod
    def __init__(self) -> None: ...


class Middle(Base):
    def __init__(self) -> None:
        self.count: UInt64
        self.start()
        self.total: GlobalState[UInt64]
        self.total = GlobalState(UInt64(4), key="t")

    @arc4.abimethod
    def reset(self, n: UInt64) -> UInt64:
        """Counts, and starts again at 1.

        Note:
            The text says so.

        Args:
            n: what comes on top
            m: no parameter
        """
        self.total.value += 1
        self.count += n % 4
        if self.count > 5:
            Middle.__init__(self)
        return self.count + self.total.value

    @subroutine
    def start(self) -> None:
        self.count = UInt64(1)


class Behind(Middle):
    """Resources behind the first 14 arguments, and members with a type before they have a value."""

    @arc4.abimethod
    def call(self, coin: Asset) -> UInt64:
        app = arc4.arc4_create(Few).created_app
        got, t = arc4.abi_call(Few.few, app.address, coin, Global.current_application_id, app_id=app)
        assert got[0] == app.address and t.num_accounts == 1, "other places"
        return got[1]

    @arc4.abimethod
    def lists(self, texts: Array[String], flags: Array[bool], pairs: arc4.DynamicArray[arc4.DynamicBytes]) -> UInt64:
        assert texts.length != 2 or FixedArray[String, typing.Literal[2]](texts)[1].bytes.length < 9, "long"
        n = UInt64(0)
        if flags.length == 3:
            n += FixedArray[bool, typing.Literal[3]](flags)[2]
        return n + pairs.length

    @arc4.abimethod
    def two(self, texts: Array[String]) -> tuple[FixedArray[String, typing.Literal[2]], UInt64]:
        all = texts.copy()
        while all.length > 2:
            all.pop()
        while all.length < 2:
            all.append(String("more"))
        fixed = FixedArray[String, typing.Literal[2]](all)
        typing.reveal_type(fixed)
        typing.reveal_type(self.next())
        return fixed.copy(), self.count

    @subroutine
    def next(self) -> UInt64:
        self.count += 1
        return self.count

    @arc4.abimethod
    def between(self, n: UInt64, b: bool) -> bool:
        return n % 5 < 3 and 1 < (2 if b else 3) < 3 <= n
