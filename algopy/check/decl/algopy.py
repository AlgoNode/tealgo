# What the compiler knows about algopy, written from its public documentation
# at https://algorandfoundation.github.io/puya/api/algopy/algopy/. A name
# that is missing here is reported as not supported yet. The text of a function
# is its operation on the AVM, for which the arguments take the first type of
# their parameters. With assert in front it gives a flag too, which must be
# true. The others are part of the lowering.
class BytesBacked: ...

class UInt64:
    def __init__(self, value: int = 0, /) -> None: ...
    def __bool__(self) -> bool: ...
    def __eq__(self, other: UInt64 | int) -> bool: "=="
    def __ne__(self, other: UInt64 | int) -> bool: "!="
    def __lt__(self, other: UInt64 | int) -> bool: "<"
    def __le__(self, other: UInt64 | int) -> bool: "<="
    def __gt__(self, other: UInt64 | int) -> bool: ">"
    def __ge__(self, other: UInt64 | int) -> bool: ">="
    def __add__(self, other: UInt64 | int) -> UInt64: "+"
    def __sub__(self, other: UInt64 | int) -> UInt64: "-"
    def __mul__(self, other: UInt64 | int) -> UInt64: "*"
    def __floordiv__(self, other: UInt64 | int) -> UInt64: "/"
    def __mod__(self, other: UInt64 | int) -> UInt64: "%"
    def __pow__(self, other: UInt64 | int) -> UInt64: "exp"
    def __lshift__(self, other: UInt64 | int) -> UInt64: "shl"
    def __rshift__(self, other: UInt64 | int) -> UInt64: "shr"
    def __and__(self, other: UInt64 | int) -> UInt64: "&"
    def __or__(self, other: UInt64 | int) -> UInt64: "|"
    def __xor__(self, other: UInt64 | int) -> UInt64: "^"
    def __radd__(self, other: int) -> UInt64: "+"
    def __rsub__(self, other: int) -> UInt64: "-"
    def __rmul__(self, other: int) -> UInt64: "*"
    def __rfloordiv__(self, other: int) -> UInt64: "/"
    def __rmod__(self, other: int) -> UInt64: "%"
    def __rpow__(self, other: int) -> UInt64: "exp"
    def __rlshift__(self, other: int) -> UInt64: "shl"
    def __rrshift__(self, other: int) -> UInt64: "shr"
    def __rand__(self, other: int) -> UInt64: "&"
    def __ror__(self, other: int) -> UInt64: "|"
    def __rxor__(self, other: int) -> UInt64: "^"
    def __invert__(self) -> UInt64: "~"
    def __pos__(self) -> UInt64: ...

class BigUInt(BytesBacked):
    def __init__(self, value: UInt64 | int = 0, /) -> None: ...
    def __bool__(self) -> bool: ...
    def __eq__(self, other: BigUInt | UInt64 | int) -> bool: "b=="
    def __ne__(self, other: BigUInt | UInt64 | int) -> bool: "b!="
    def __lt__(self, other: BigUInt | UInt64 | int) -> bool: "b<"
    def __le__(self, other: BigUInt | UInt64 | int) -> bool: "b<="
    def __gt__(self, other: BigUInt | UInt64 | int) -> bool: "b>"
    def __ge__(self, other: BigUInt | UInt64 | int) -> bool: "b>="
    def __add__(self, other: BigUInt | UInt64 | int) -> BigUInt: "b+"
    def __sub__(self, other: BigUInt | UInt64 | int) -> BigUInt: "b-"
    def __mul__(self, other: BigUInt | UInt64 | int) -> BigUInt: "b*"
    def __floordiv__(self, other: BigUInt | UInt64 | int) -> BigUInt: "b/"
    def __mod__(self, other: BigUInt | UInt64 | int) -> BigUInt: "b%"
    def __and__(self, other: BigUInt | UInt64 | int) -> BigUInt: "b&"
    def __or__(self, other: BigUInt | UInt64 | int) -> BigUInt: "b|"
    def __xor__(self, other: BigUInt | UInt64 | int) -> BigUInt: "b^"
    def __radd__(self, other: UInt64 | int) -> BigUInt: "b+"
    def __rsub__(self, other: UInt64 | int) -> BigUInt: "b-"
    def __rmul__(self, other: UInt64 | int) -> BigUInt: "b*"
    def __rfloordiv__(self, other: UInt64 | int) -> BigUInt: "b/"
    def __rmod__(self, other: UInt64 | int) -> BigUInt: "b%"
    def __rand__(self, other: UInt64 | int) -> BigUInt: "b&"
    def __ror__(self, other: UInt64 | int) -> BigUInt: "b|"
    def __rxor__(self, other: UInt64 | int) -> BigUInt: "b^"
    def __pos__(self) -> BigUInt: ...
    @staticmethod
    def from_bytes(value: Bytes | bytes, /) -> BigUInt: "view"
    @property
    def bytes(self) -> Bytes: "view"

class Bytes(BytesBacked):
    def __init__(self, value: bytes = b"", /) -> None: ...
    def __bool__(self) -> bool: ...
    def __eq__(self, other: Bytes | bytes) -> bool: "=="
    def __ne__(self, other: Bytes | bytes) -> bool: "!="
    def __add__(self, other: Bytes | bytes) -> Bytes: "concat"
    def __and__(self, other: Bytes | bytes) -> Bytes: "b&"
    def __or__(self, other: Bytes | bytes) -> Bytes: "b|"
    def __xor__(self, other: Bytes | bytes) -> Bytes: "b^"
    def __radd__(self, other: bytes) -> Bytes: "concat"
    def __rand__(self, other: bytes) -> Bytes: "b&"
    def __ror__(self, other: bytes) -> Bytes: "b|"
    def __rxor__(self, other: bytes) -> Bytes: "b^"
    def __invert__(self) -> Bytes: "b~"
    def __contains__(self, item: FixedBytes | Bytes | bytes) -> bool: ...
    @staticmethod
    def from_hex(value: str, /) -> Bytes: ...
    @staticmethod
    def from_base32(value: str, /) -> Bytes: ...
    @staticmethod
    def from_base64(value: str, /) -> Bytes: ...
    @property
    def length(self) -> UInt64: "len"

class String(BytesBacked):
    def __init__(self, value: str = "", /) -> None: ...
    def __bool__(self) -> bool: ...
    def __eq__(self, other: String | str) -> bool: "=="
    def __ne__(self, other: String | str) -> bool: "!="
    def __add__(self, other: String | str) -> String: "concat"
    def __radd__(self, other: str) -> String: "concat"
    def __contains__(self, item: String | str) -> bool: ...
    def startswith(self, prefix: String | str) -> bool: ...
    def endswith(self, suffix: String | str) -> bool: ...
    def join(self, others: tuple[String | str, ...], /) -> String: ...
    @staticmethod
    def from_bytes(value: Bytes | bytes, /) -> String: "view"
    @property
    def bytes(self) -> Bytes: "view"

class Account(BytesBacked):
    def __init__(self, value: Bytes | str = ..., /) -> None: ...
    def __bool__(self) -> bool: ...
    def __eq__(self, other: Account | str) -> bool: "=="
    def __ne__(self, other: Account | str) -> bool: "!="
    def validate(self) -> None: ...
    @staticmethod
    def from_bytes(value: Bytes | bytes, /) -> Account: "view"
    @property
    def bytes(self) -> Bytes: "view"
    @property
    def balance(self) -> UInt64: "assert acct_params_get AcctBalance"
    @property
    def min_balance(self) -> UInt64: "assert acct_params_get AcctMinBalance"
    @property
    def auth_address(self) -> Account: "assert acct_params_get AcctAuthAddr"
    @property
    def total_num_uint(self) -> UInt64: "assert acct_params_get AcctTotalNumUint"
    @property
    def total_num_byte_slice(self) -> UInt64: "assert acct_params_get AcctTotalNumByteSlice"
    @property
    def total_extra_app_pages(self) -> UInt64: "assert acct_params_get AcctTotalExtraAppPages"
    @property
    def total_apps_created(self) -> UInt64: "assert acct_params_get AcctTotalAppsCreated"
    @property
    def total_apps_opted_in(self) -> UInt64: "assert acct_params_get AcctTotalAppsOptedIn"
    @property
    def total_assets_created(self) -> UInt64: "assert acct_params_get AcctTotalAssetsCreated"
    @property
    def total_assets(self) -> UInt64: "assert acct_params_get AcctTotalAssets"
    @property
    def total_boxes(self) -> UInt64: "assert acct_params_get AcctTotalBoxes"
    @property
    def total_box_bytes(self) -> UInt64: "assert acct_params_get AcctTotalBoxBytes"
    def is_opted_in(self, asset_or_app: Asset | Application, /) -> bool: ...

class Asset:
    def __init__(self, asset_id: UInt64 | int = 0, /) -> None: ...
    def __bool__(self) -> bool: ...
    def __eq__(self, other: Asset | int) -> bool: "=="
    def __ne__(self, other: Asset | int) -> bool: "!="
    @property
    def id(self) -> UInt64: "view"
    @property
    def total(self) -> UInt64: "assert asset_params_get AssetTotal"
    @property
    def decimals(self) -> UInt64: "assert asset_params_get AssetDecimals"
    @property
    def default_frozen(self) -> bool: "assert asset_params_get AssetDefaultFrozen"
    @property
    def unit_name(self) -> Bytes: "assert asset_params_get AssetUnitName"
    @property
    def name(self) -> Bytes: "assert asset_params_get AssetName"
    @property
    def url(self) -> Bytes: "assert asset_params_get AssetURL"
    @property
    def metadata_hash(self) -> Bytes: "assert asset_params_get AssetMetadataHash"
    @property
    def manager(self) -> Account: "assert asset_params_get AssetManager"
    @property
    def reserve(self) -> Account: "assert asset_params_get AssetReserve"
    @property
    def freeze(self) -> Account: "assert asset_params_get AssetFreeze"
    @property
    def clawback(self) -> Account: "assert asset_params_get AssetClawback"
    @property
    def creator(self) -> Account: "assert asset_params_get AssetCreator"
    def balance(self, account: Account, /) -> UInt64: "assert asset_holding_get AssetBalance"
    def frozen(self, account: Account, /) -> bool: "assert asset_holding_get AssetFrozen"

class Application:
    def __init__(self, application_id: UInt64 | int = 0, /) -> None: ...
    def __bool__(self) -> bool: ...
    def __eq__(self, other: Application | int) -> bool: "=="
    def __ne__(self, other: Application | int) -> bool: "!="
    @property
    def id(self) -> UInt64: "view"
    @property
    def approval_program(self) -> Bytes: "assert app_params_get AppApprovalProgram"
    @property
    def clear_state_program(self) -> Bytes: "assert app_params_get AppClearStateProgram"
    @property
    def global_num_uint(self) -> UInt64: "assert app_params_get AppGlobalNumUint"
    @property
    def global_num_bytes(self) -> UInt64: "assert app_params_get AppGlobalNumByteSlice"
    @property
    def local_num_uint(self) -> UInt64: "assert app_params_get AppLocalNumUint"
    @property
    def local_num_bytes(self) -> UInt64: "assert app_params_get AppLocalNumByteSlice"
    @property
    def extra_program_pages(self) -> UInt64: "assert app_params_get AppExtraProgramPages"
    @property
    def creator(self) -> Account: "assert app_params_get AppCreator"
    @property
    def address(self) -> Account: "assert app_params_get AppAddress"
    @property
    def version(self) -> UInt64: "assert app_params_get AppVersion"

class OnCompleteAction(UInt64):
    NoOp: OnCompleteAction = 0
    OptIn: OnCompleteAction = 1
    CloseOut: OnCompleteAction = 2
    ClearState: OnCompleteAction = 3
    UpdateApplication: OnCompleteAction = 4
    DeleteApplication: OnCompleteAction = 5

class OpUpFeeSource(UInt64):
    GroupCredit: OpUpFeeSource = 0
    AppAccount: OpUpFeeSource = 1
    Any: OpUpFeeSource = 2

class TransactionType(UInt64):
    Payment: TransactionType = 1
    KeyRegistration: TransactionType = 2
    AssetConfig: TransactionType = 3
    AssetTransfer: TransactionType = 4
    AssetFreeze: TransactionType = 5
    ApplicationCall: TransactionType = 6

# The storage. The value of each class is its key.
class GlobalState[T]:
    @overload
    def __init__(self, type_: type[T], /, *, key: String | Bytes | bytes | str = ..., description: str = "") -> None: ...
    @overload
    def __init__(self, initial_value: T, /, *, key: String | Bytes | bytes | str = ..., description: str = "") -> None: ...
    def __bool__(self) -> bool: ...
    @property
    def key(self) -> Bytes: "view"
    @property
    def value(self) -> T: ...
    def get(self, default: T) -> T: ...
    def maybe(self) -> tuple[T, bool]: ...

class LocalState[T]:
    def __init__(self, type_: type[T], /, *, key: String | Bytes | bytes | str = ..., description: str = "") -> None: ...
    def __contains__(self, account: Account | UInt64 | int) -> bool: ...
    @property
    def key(self) -> Bytes: "view"
    def get(self, account: Account | UInt64 | int, default: T) -> T: ...
    def maybe(self, account: Account | UInt64 | int) -> tuple[T, bool]: ...

class GlobalMap[K, T]:
    def __init__(self, key_type: type[K], value_type: type[T], /, *, key_prefix: String | Bytes | bytes | str = ...) -> None: ...
    def __contains__(self, key: K) -> bool: ...
    @property
    def key_prefix(self) -> Bytes: "view"
    def get(self, key: K, *, default: T) -> T: ...
    def maybe(self, key: K) -> tuple[T, bool]: ...
    def state(self, key: K) -> GlobalState[T]: ...

class LocalMap[K, T]:
    def __init__(self, key_type: type[K], value_type: type[T], /, *, key_prefix: String | Bytes | bytes | str = ...) -> None: ...
    def __contains__(self, account_and_key: tuple[Account | UInt64 | int, K]) -> bool: ...
    @property
    def key_prefix(self) -> Bytes: "view"
    def get(self, account: Account | UInt64 | int, key: K, *, default: T) -> T: ...
    def maybe(self, account: Account | UInt64 | int, key: K) -> tuple[T, bool]: ...
    def state(self, key: K) -> LocalState[T]: ...

class BoxRef:
    def __init__(self, /, *, key: String | Bytes | bytes | str = ...) -> None: ...
    def __bool__(self) -> bool: ...
    @property
    def key(self) -> Bytes: "view"
    @property
    def length(self) -> UInt64: ...
    def create(self, *, size: UInt64 | int) -> bool: "box_create"
    def delete(self) -> bool: "box_del"
    def extract(self, start_index: UInt64 | int, length: UInt64 | int) -> Bytes: "box_extract"
    def resize(self, new_size: UInt64 | int) -> None: "box_resize"
    def replace(self, start_index: UInt64 | int, value: Bytes | bytes) -> None: "box_replace"
    def splice(self, start_index: UInt64 | int, length: UInt64 | int, value: Bytes | bytes) -> None: "box_splice"
    def get(self, *, default: Bytes | bytes) -> Bytes: ...
    def put(self, value: Bytes | bytes) -> None: "box_put"
    def maybe(self) -> tuple[Bytes, bool]: ...

class Box[T]:
    def __init__(self, type_: type[T], /, *, key: String | Bytes | bytes | str = ...) -> None: ...
    def __bool__(self) -> bool: ...
    @property
    def key(self) -> Bytes: "view"
    @property
    def value(self) -> T: ...
    @property
    def length(self) -> UInt64: ...
    @property
    def ref(self) -> BoxRef: "view"
    def create(self, *, size: UInt64 | int = ...) -> bool: ...
    def get(self, *, default: T) -> T: ...
    def maybe(self) -> tuple[T, bool]: ...
    def extract(self, start_index: UInt64 | int, length: UInt64 | int) -> Bytes: "box_extract"
    def resize(self, new_size: UInt64 | int) -> None: "box_resize"
    def replace(self, start_index: UInt64 | int, value: Bytes | bytes) -> None: "box_replace"
    def splice(self, start_index: UInt64 | int, length: UInt64 | int, value: Bytes | bytes) -> None: "box_splice"

class BoxMap[K, T]:
    def __init__(self, key_type: type[K], value_type: type[T], /, *, key_prefix: String | Bytes | bytes | str = ...) -> None: ...
    def __contains__(self, key: K) -> bool: ...
    @property
    def key_prefix(self) -> Bytes: "view"
    def get(self, key: K, *, default: T) -> T: ...
    def maybe(self, key: K) -> tuple[T, bool]: ...
    def length(self, key: K) -> UInt64: ...
    def box(self, key: K) -> Box[T]: ...

class StateTotals:
    def __init__(self, *, global_uints: int = ..., global_bytes: int = ..., local_uints: int = ..., local_bytes: int = ...) -> None: ...

# Values with parts, each held as one encoded byte string.
class Struct(BytesBacked):
    def __eq__(self, other: Self) -> bool: "=="
    def __ne__(self, other: Self) -> bool: "!="
    def copy(self) -> Self: "copy"
    def validate(self) -> None: "validate"

class ImmutableFixedArray[T, N](BytesBacked):
    def __init__(self, values: Iterable[T] = ..., /) -> None: "make"
    def __eq__(self, other: Self) -> bool: "=="
    def __ne__(self, other: Self) -> bool: "!="
    @staticmethod
    def full(item: T, /) -> Self: "full"
    @property
    def length(self) -> UInt64: "count"
    def replace(self, index: UInt64 | int, value: T) -> Self: "set"
    def validate(self) -> None: "validate"

class FixedArray[T, N](BytesBacked):
    def __init__(self, values: Iterable[T] = ..., /) -> None: "make"
    def __eq__(self, other: Self) -> bool: "=="
    def __ne__(self, other: Self) -> bool: "!="
    @staticmethod
    def full(item: T, /) -> Self: "full"
    @property
    def length(self) -> UInt64: "count"
    def replace(self, index: UInt64 | int, value: T) -> Self: "set"
    def copy(self) -> Self: "copy"
    def freeze(self) -> ImmutableFixedArray[T, N]: "copy"
    def validate(self) -> None: "validate"

class ImmutableArray[T](BytesBacked):
    def __init__(self, values: Iterable[T] = ..., /) -> None: "make"
    def __bool__(self) -> bool: ...
    def __eq__(self, other: Self) -> bool: "=="
    def __ne__(self, other: Self) -> bool: "!="
    def __add__(self, other: Iterable[T]) -> Self: "join"
    @property
    def length(self) -> UInt64: "count"
    def replace(self, index: UInt64 | int, value: T) -> Self: "set"
    def append(self, item: T, /) -> Self: "add"
    def pop(self) -> Self: "rest"
    def validate(self) -> None: "validate"

class Array[T](BytesBacked):
    def __init__(self, values: Iterable[T] = ..., /) -> None: "make"
    def __bool__(self) -> bool: ...
    def __eq__(self, other: Self) -> bool: "=="
    def __ne__(self, other: Self) -> bool: "!="
    def __add__(self, other: Iterable[T]) -> Self: "join"
    @property
    def length(self) -> UInt64: "count"
    def append(self, item: T, /) -> None: "append"
    def extend(self, other: Iterable[T], /) -> None: "extend"
    def pop(self) -> T: "pop"
    def copy(self) -> Self: "copy"
    def freeze(self) -> ImmutableArray[T]: "copy"
    def validate(self) -> None: "validate"

class ReferenceArray[T]:
    def __init__(self, values: Iterable[T] = ..., /) -> None: "make"
    def __bool__(self) -> bool: ...
    @property
    def length(self) -> UInt64: "count"
    def append(self, item: T, /) -> None: "append"
    def extend(self, other: Iterable[T], /) -> None: "extend"
    def pop(self) -> T: "pop"
    def copy(self) -> Self: "copy"
    def freeze(self) -> ImmutableArray[T]: "freeze"

class FixedBytes[N](BytesBacked):
    def __init__(self, value: Bytes | bytes = ..., /) -> None: ...
    def __eq__(self, other: FixedBytes | Bytes | bytes) -> bool: "=="
    def __ne__(self, other: FixedBytes | Bytes | bytes) -> bool: "!="
    def __contains__(self, item: FixedBytes | Bytes | bytes) -> bool: ...
    def __add__(self, other: FixedBytes | Bytes | bytes) -> Bytes: "concat"
    def __radd__(self, other: Bytes | bytes) -> Bytes: "concat"
    @overload
    def __and__(self, other: Self) -> Self: "b&"
    @overload
    def __and__(self, other: FixedBytes | Bytes | bytes) -> Bytes: "b&"
    def __rand__(self, other: Bytes | bytes) -> Bytes: "b&"
    @overload
    def __or__(self, other: Self) -> Self: "b|"
    @overload
    def __or__(self, other: FixedBytes | Bytes | bytes) -> Bytes: "b|"
    def __ror__(self, other: Bytes | bytes) -> Bytes: "b|"
    @overload
    def __xor__(self, other: Self) -> Self: "b^"
    @overload
    def __xor__(self, other: FixedBytes | Bytes | bytes) -> Bytes: "b^"
    def __rxor__(self, other: Bytes | bytes) -> Bytes: "b^"
    def __invert__(self) -> Self: "b~"
    @staticmethod
    def from_bytes(value: Bytes | bytes, /) -> Self: ...
    @staticmethod
    def from_hex(value: str, /) -> Self: ...
    @staticmethod
    def from_base32(value: str, /) -> Self: ...
    @staticmethod
    def from_base64(value: str, /) -> Self: ...
    def validate(self) -> None: "validate"
    @property
    def length(self) -> UInt64: ...
    @property
    def bytes(self) -> Bytes: "view"

# Only a for loop can use these three, see also reversed of Python.
class urange:
    @overload
    def __init__(self, stop: UInt64 | int, /) -> None: ...
    @overload
    def __init__(self, start: UInt64 | int, stop: UInt64 | int, step: UInt64 | int = 1, /) -> None: ...
class uenumerate:
    def __init__(self, iterable: object, /) -> None: ...

class Contract: ...
class ARC4Contract(Contract): ...

class CompiledContract: ...
def compile_contract(contract: object, /) -> CompiledContract: ...
class CompiledLogicSig: ...
def compile_logicsig(logicsig: object, /) -> CompiledLogicSig: ...
# The value has the type in the brackets.
class TemplateVar[T]:
    def __init__(self, variable_name: str, /, *, prefix: str = "TMPL_") -> None: ...

def logicsig(*, name: str = ..., avm_version: int = ..., scratch_slots: object = ..., autosalt: bool = ..., validate_encoding: str = "args") -> None: ...
def subroutine(*, inline: object = ...) -> None: ...
def log(*, sep: Bytes | String | bytes | str = b"") -> None: ...
def logged_assert(condition: object, /, error_code: str, error_message: str = ..., prefix: str = "ERR", *, desc: str = ...) -> None: ...
def logged_err(error_code: str, /, error_message: str = ..., prefix: str = "ERR", *, desc: str = ...) -> Never: ...
def ensure_budget(required_budget: UInt64 | int, fee_source: OpUpFeeSource = ...) -> None: ...
def size_of(type_or_expression: object, /) -> UInt64: ...
def zero_bytes[T](typ: type[T], /) -> T: ...
