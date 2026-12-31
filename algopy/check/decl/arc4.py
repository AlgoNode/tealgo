# What the compiler knows about algopy.arc4, see algopy.py. Every value here is
# its ARC-4 encoding.
from typing import Literal
from algopy import ARC4Contract, Account, Array, BigUInt, Bytes, BytesBacked, FixedArray, UInt64 as Word, String as Text

class _ABI(BytesBacked):
    @staticmethod
    def from_bytes(value: Bytes | bytes, /) -> Self: "view"
    @staticmethod
    def from_log(log: Bytes, /) -> Self: ...
    @property
    def bytes(self) -> Bytes: "view"
    def validate(self) -> None: "validate"

class _Number(_ABI):
    def __init__(self, value: BigUInt | Word | int = 0, /) -> None: ...
    def __bool__(self) -> bool: ...
    def __eq__(self, other: _Number | BigUInt | Word | int) -> bool: "b=="
    def __ne__(self, other: _Number | BigUInt | Word | int) -> bool: "b!="
    def __lt__(self, other: _Number | BigUInt | Word | int) -> bool: "b<"
    def __le__(self, other: _Number | BigUInt | Word | int) -> bool: "b<="
    def __gt__(self, other: _Number | BigUInt | Word | int) -> bool: "b>"
    def __ge__(self, other: _Number | BigUInt | Word | int) -> bool: "b>="
    def as_uint64(self) -> Word: "btoi"
    def as_biguint(self) -> BigUInt: "view"

class UIntN[N](_Number):
    @property
    def native(self) -> Word: "btoi"
class BigUIntN[N](_Number):
    @property
    def native(self) -> BigUInt: "view"

class Byte(UIntN[Literal[8]]): ...
UInt8 = UIntN[Literal[8]]
UInt16 = UIntN[Literal[16]]
UInt32 = UIntN[Literal[32]]
UInt64 = UIntN[Literal[64]]
UInt128 = BigUIntN[Literal[128]]
UInt256 = BigUIntN[Literal[256]]
UInt512 = BigUIntN[Literal[512]]

class UFixedNxM[N, M](_ABI):
    def __init__(self, value: str = "0.0", /) -> None: ...
    def __bool__(self) -> bool: ...
    def __eq__(self, other: Self) -> bool: "=="
    def __ne__(self, other: Self) -> bool: "!="
class BigUFixedNxM[N, M](_ABI):
    def __init__(self, value: str = "0.0", /) -> None: ...
    def __bool__(self) -> bool: ...
    def __eq__(self, other: Self) -> bool: "=="
    def __ne__(self, other: Self) -> bool: "!="

class Bool(_ABI):
    def __init__(self, value: bool = False, /) -> None: ...
    def __bool__(self) -> bool: ...
    def __eq__(self, other: Bool | bool) -> bool: "=="
    def __ne__(self, other: Bool | bool) -> bool: "!="
    @property
    def native(self) -> bool: "getbit"

class String(_ABI):
    def __init__(self, value: Text | str = "", /) -> None: ...
    def __bool__(self) -> bool: ...
    def __eq__(self, other: String | Text | str) -> bool: "=="
    def __ne__(self, other: String | Text | str) -> bool: "!="
    def __add__(self, other: String | Text | str) -> String: "join"
    def __radd__(self, other: String | Text | str) -> String: "join"
    @property
    def native(self) -> Text: ...

class StaticArray[T, N](_ABI):
    def __init__(self, *items: T) -> None: "make"
    def __eq__(self, other: Self) -> bool: "=="
    def __ne__(self, other: Self) -> bool: "!="
    @property
    def length(self) -> Word: "count"
    def copy(self) -> Self: "copy"
    def to_native[E](self, element_type: type[E], /) -> FixedArray[E, N]: "native"

class DynamicArray[T](_ABI):
    def __init__(self, *items: T) -> None: "make"
    def __bool__(self) -> bool: ...
    def __eq__(self, other: Self) -> bool: "=="
    def __ne__(self, other: Self) -> bool: "!="
    def __add__(self, other: Iterable[T]) -> DynamicArray[T]: "join"
    @property
    def length(self) -> Word: "count"
    def append(self, item: T, /) -> None: "append"
    def extend(self, other: Iterable[T], /) -> None: "extend"
    def pop(self) -> T: "pop"
    def copy(self) -> Self: "copy"
    def to_native[E](self, element_type: type[E], /) -> Array[E]: "native"

class Address(StaticArray[Byte, Literal[32]]):
    def __init__(self, value: Account | str | Bytes = ..., /) -> None: ...
    def __bool__(self) -> bool: ...
    def __eq__(self, other: Address | Account | str) -> bool: "=="
    def __ne__(self, other: Address | Account | str) -> bool: "!="
    @property
    def native(self) -> Account: "view"

class DynamicBytes(DynamicArray[Byte]):
    @overload
    def __init__(self, value: Bytes | bytes = b"", /) -> None: ...
    @overload
    def __init__(self, *items: Byte | UIntN[Literal[8]] | int) -> None: ...
    def __eq__(self, other: DynamicBytes) -> bool: "=="
    def __ne__(self, other: DynamicBytes) -> bool: "!="
    @property
    def native(self) -> Bytes: ...

class Tuple(_ABI): # of any types
    @property
    def native(self) -> object: ...
    def __eq__(self, other: Self) -> bool: "=="
    def __ne__(self, other: Self) -> bool: "!="
    def copy(self) -> Self: "copy"

class Struct(_ABI):
    def __eq__(self, other: Self) -> bool: "=="
    def __ne__(self, other: Self) -> bool: "!="
    def copy(self) -> Self: "copy"

class ARC4Client: ...

def abi_call(method: object, /) -> None: ...
def arc4_create(method: object, /) -> None: ...
def arc4_update(method: object, /) -> None: ...
def emit(event: object, /) -> None: ...
def encode(value: object, /) -> Bytes: ...
def decode[T](typ: type[T], value: Bytes | bytes, /, *, validate: bool = True) -> T: ...
def arc4_signature(signature: object, /) -> Bytes: ...
def abimethod(*, name: str = ..., create: str = "disallow", allow_actions: object = ..., readonly: bool = False) -> None: ...
def baremethod(*, create: str = "disallow", allow_actions: object = ...) -> None: ...
