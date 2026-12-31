# What the compiler knows about algopy.op, written from its public documentation
# at https://algorandfoundation.github.io/puya/api/algopy/algopyop/, see
# algopy.py. The parameters of a function are the operands of the operation in
# its text. A $ stands for an operand that is part of the instruction.
#
# The members of most classes are the fields of an operation in the instruction
# tables of package avm. One declaration covers all of them, with a name that
# ends with an underscore, Any for the type and a * for the field. The text of a
# class without members is the operation whose fields are its values.
from algopy import Account, Application, Asset, BigUInt, Bytes, BytesBacked, UInt64
from typing import Any

class EC: "ec_add"
class Base64: "base64_decode"
class ECDSA: "ecdsa_verify"
class MiMCConfigurations: "mimc"
class Poseidon2Configurations: "poseidon2"
class VrfVerify: "vrf_verify"

class Txn:
    _: Any = "txn *"
    def _(a: UInt64 | int, /) -> Any: "txnas *"

class GTxn:
    def _(a: UInt64 | int, /) -> Any: "gtxns *"
    def _(a: UInt64 | int, b: UInt64 | int, /) -> Any: "gtxnsas *"

class ITxn:
    def _() -> Any: "itxn *"
    def _(a: UInt64 | int, /) -> Any: "itxnas *"

class GITxn:
    def _(t: int, /) -> Any: "gitxn $ *"
    def _(t: int, a: UInt64 | int, /) -> Any: "gitxnas $ *"

class ITxnCreate:
    def begin() -> None: "itxn_begin"
    def next() -> None: "itxn_next"
    def submit() -> None: "itxn_submit"
    def set_(a: Any, /) -> None: "itxn_field *"

class Global:
    _: Any = "global *"
    caller_application_id: UInt64 = "global CallerApplicationID"
    def opcode_budget() -> UInt64: "global OpcodeBudget"

class AcctParamsGet:
    def _(a: Account | UInt64 | int, /) -> tuple[Any, bool]: "acct_params_get *"
class AppParamsGet:
    def _(a: Application | UInt64 | int, /) -> tuple[Any, bool]: "app_params_get *"
class AppParamsSet:
    def _(a: bool | UInt64 | int, /) -> None: "app_params_set *"
class AssetHoldingGet:
    def _(a: Account | UInt64 | int, b: Asset | UInt64 | int, /) -> tuple[Any, bool]: "asset_holding_get *"
class AssetParamsGet:
    def _(a: Asset | UInt64 | int, /) -> tuple[Any, bool]: "asset_params_get *"
class VoterParamsGet:
    def _(a: Account | UInt64 | int, /) -> tuple[Any, bool]: "voter_params_get *"
class Block:
    def _(a: UInt64 | int, /) -> Any: "block *"
class JsonRef:
    def _(a: BytesBacked | bytes, b: BytesBacked | bytes, /) -> Any: "json_ref *"

class AppGlobal:
    def get_bytes(a: BytesBacked | bytes, /) -> Bytes: "app_global_get"
    def get_uint64(a: BytesBacked | bytes, /) -> UInt64: "app_global_get"
    def get_ex_bytes(a: Application | UInt64 | int, b: BytesBacked | bytes, /) -> tuple[Bytes, bool]: "app_global_get_ex"
    def get_ex_uint64(a: Application | UInt64 | int, b: BytesBacked | bytes, /) -> tuple[UInt64, bool]: "app_global_get_ex"
    def delete(a: BytesBacked | bytes, /) -> None: "app_global_del"
    def put(a: BytesBacked | bytes, b: UInt64 | BytesBacked | int | bytes, /) -> None: "app_global_put"

class AppLocal:
    def get_bytes(a: Account | UInt64 | int, b: BytesBacked | bytes, /) -> Bytes: "app_local_get"
    def get_uint64(a: Account | UInt64 | int, b: BytesBacked | bytes, /) -> UInt64: "app_local_get"
    def get_ex_bytes(a: Account | UInt64 | int, b: Application | UInt64 | int, c: BytesBacked | bytes, /) -> tuple[Bytes, bool]: "app_local_get_ex"
    def get_ex_uint64(a: Account | UInt64 | int, b: Application | UInt64 | int, c: BytesBacked | bytes, /) -> tuple[UInt64, bool]: "app_local_get_ex"
    def delete(a: Account | UInt64 | int, b: BytesBacked | bytes, /) -> None: "app_local_del"
    def put(a: Account | UInt64 | int, b: BytesBacked | bytes, c: UInt64 | BytesBacked | int | bytes, /) -> None: "app_local_put"

class Box:
    def create(a: BytesBacked | bytes, b: UInt64 | int, /) -> bool: "box_create"
    def delete(a: BytesBacked | bytes, /) -> bool: "box_del"
    def extract(a: BytesBacked | bytes, b: UInt64 | int, c: UInt64 | int, /) -> Bytes: "box_extract"
    def get(a: BytesBacked | bytes, /) -> tuple[Bytes, bool]: "box_get"
    def length(a: BytesBacked | bytes, /) -> tuple[UInt64, bool]: "box_len"
    def put(a: BytesBacked | bytes, b: BytesBacked | bytes, /) -> None: "box_put"
    def replace(a: BytesBacked | bytes, b: UInt64 | int, c: BytesBacked | bytes, /) -> None: "box_replace"
    def resize(a: BytesBacked | bytes, b: UInt64 | int, /) -> None: "box_resize"
    def splice(a: BytesBacked | bytes, b: UInt64 | int, c: UInt64 | int, d: BytesBacked | bytes, /) -> None: "box_splice"

class AppBox:
    def create(a: Application | UInt64 | int, b: BytesBacked | bytes, c: UInt64 | int, /) -> bool: "app_box_create"
    def delete(a: Application | UInt64 | int, b: BytesBacked | bytes, /) -> bool: "app_box_del"
    def extract(a: Application | UInt64 | int, b: BytesBacked | bytes, c: UInt64 | int, d: UInt64 | int, /) -> Bytes: "app_box_extract"
    def get(a: Application | UInt64 | int, b: BytesBacked | bytes, /) -> tuple[Bytes, bool]: "app_box_get"
    def length(a: Application | UInt64 | int, b: BytesBacked | bytes, /) -> tuple[UInt64, bool]: "app_box_len"
    def put(a: Application | UInt64 | int, b: BytesBacked | bytes, c: BytesBacked | bytes, /) -> None: "app_box_put"
    def replace(a: Application | UInt64 | int, b: BytesBacked | bytes, c: UInt64 | int, d: BytesBacked | bytes, /) -> None: "app_box_replace"
    def resize(a: Application | UInt64 | int, b: BytesBacked | bytes, c: UInt64 | int, /) -> None: "app_box_resize"
    def splice(a: Application | UInt64 | int, b: BytesBacked | bytes, c: UInt64 | int, d: UInt64 | int, e: BytesBacked | bytes, /) -> None: "app_box_splice"

class EllipticCurve:
    def add(g: EC, a: BytesBacked | bytes, b: BytesBacked | bytes, /) -> Bytes: "ec_add $"
    def map_to(g: EC, a: BytesBacked | bytes, /) -> Bytes: "ec_map_to $"
    def scalar_mul_multi(g: EC, a: BytesBacked | bytes, b: BytesBacked | bytes, /) -> Bytes: "ec_multi_scalar_mul $"
    def pairing_check(g: EC, a: BytesBacked | bytes, b: BytesBacked | bytes, /) -> bool: "ec_pairing_check $"
    def scalar_mul(g: EC, a: BytesBacked | bytes, b: BytesBacked | bytes, /) -> Bytes: "ec_scalar_mul $"
    def subgroup_check(g: EC, a: BytesBacked | bytes, /) -> bool: "ec_subgroup_check $"

class Scratch:
    def load_bytes(a: UInt64 | int, /) -> Bytes: "loads"
    def load_uint64(a: UInt64 | int, /) -> UInt64: "loads"
    def store(a: UInt64 | int, b: UInt64 | BytesBacked | int | bytes, /) -> None: "stores"

def addw(a: UInt64 | int, b: UInt64 | int, /) -> tuple[UInt64, UInt64]: "addw"
def app_opted_in(a: Account | UInt64 | int, b: Application | UInt64 | int, /) -> bool: "app_opted_in"
def arg(a: UInt64 | int, /) -> Bytes: "args"
def balance(a: Account | UInt64 | int, /) -> UInt64: "balance"
def base64_decode(e: Base64, a: BytesBacked | bytes, /) -> Bytes: "base64_decode $"
def bitlen(a: UInt64 | BytesBacked | int | bytes, /) -> UInt64: "bitlen"
def bsqrt(a: BigUInt | int, /) -> BigUInt: "bsqrt"
def btoi(a: BytesBacked | bytes, /) -> UInt64: "btoi"
def bzero(a: UInt64 | int, /) -> Bytes: "bzero"
def concat(a: BytesBacked | bytes, b: BytesBacked | bytes, /) -> Bytes: "concat"
def divmodw(a: UInt64 | int, b: UInt64 | int, c: UInt64 | int, d: UInt64 | int, /) -> tuple[UInt64, UInt64, UInt64, UInt64]: "divmodw"
def divw(a: UInt64 | int, b: UInt64 | int, c: UInt64 | int, /) -> UInt64: "divw"
def ecdsa_pk_decompress(v: ECDSA, a: BytesBacked | bytes, /) -> tuple[Bytes, Bytes]: "ecdsa_pk_decompress $"
def ecdsa_pk_recover(v: ECDSA, a: BytesBacked | bytes, b: UInt64 | int, c: BytesBacked | bytes, d: BytesBacked | bytes, /) -> tuple[Bytes, Bytes]: "ecdsa_pk_recover $"
def ecdsa_verify(v: ECDSA, a: BytesBacked | bytes, b: BytesBacked | bytes, c: BytesBacked | bytes, d: BytesBacked | bytes, e: BytesBacked | bytes, /) -> bool: "ecdsa_verify $"
def ed25519verify(a: BytesBacked | bytes, b: BytesBacked | bytes, c: BytesBacked | bytes, /) -> bool: "ed25519verify"
def ed25519verify_bare(a: BytesBacked | bytes, b: BytesBacked | bytes, c: BytesBacked | bytes, /) -> bool: "ed25519verify_bare"
def err(a: str = "", /) -> Never: ...
def exit(a: UInt64 | int, /) -> Never: "return"
def exp(a: UInt64 | int, b: UInt64 | int, /) -> UInt64: "exp"
def expw(a: UInt64 | int, b: UInt64 | int, /) -> tuple[UInt64, UInt64]: "expw"
def extract(a: BytesBacked | bytes, b: UInt64 | int, c: UInt64 | int, /) -> Bytes: "extract3"
def extract_uint16(a: BytesBacked | bytes, b: UInt64 | int, /) -> UInt64: "extract_uint16"
def extract_uint32(a: BytesBacked | bytes, b: UInt64 | int, /) -> UInt64: "extract_uint32"
def extract_uint64(a: BytesBacked | bytes, b: UInt64 | int, /) -> UInt64: "extract_uint64"
def falcon_verify(a: BytesBacked | bytes, b: BytesBacked | bytes, c: BytesBacked | bytes, /) -> bool: "falcon_verify FalconDet1024"
def gaid(a: UInt64 | int, /) -> UInt64: "gaids"
def getbit(a: UInt64 | BytesBacked | int | bytes, b: UInt64 | int, /) -> bool: "getbit"
def getbyte(a: BytesBacked | bytes, b: UInt64 | int, /) -> UInt64: "getbyte"
def gload_bytes(a: UInt64 | int, b: UInt64 | int, /) -> Bytes: "gloadss"
def gload_uint64(a: UInt64 | int, b: UInt64 | int, /) -> UInt64: "gloadss"
def itob(a: UInt64 | int, /) -> Bytes: "itob"
def keccak256(a: BytesBacked | bytes, /) -> Bytes: "keccak256"
def mimc(c: MiMCConfigurations, a: BytesBacked | bytes, /) -> Bytes: "mimc $"
def min_balance(a: Account | UInt64 | int, /) -> UInt64: "min_balance"
def mulw(a: UInt64 | int, b: UInt64 | int, /) -> tuple[UInt64, UInt64]: "mulw"
def online_stake() -> UInt64: "online_stake"
def poseidon2(c: Poseidon2Configurations, a: BytesBacked | bytes, /) -> Bytes: "poseidon2 $"
def replace(a: BytesBacked | bytes, b: UInt64 | int, c: BytesBacked | bytes, /) -> Bytes: "replace3"
def select_bytes(a: BytesBacked | bytes, b: BytesBacked | bytes, c: bool | UInt64 | int, /) -> Bytes: "select"
def select_uint64(a: UInt64 | int, b: UInt64 | int, c: bool | UInt64 | int, /) -> UInt64: "select"
def setbit_bytes(a: BytesBacked | bytes, b: UInt64 | int, c: bool, /) -> Bytes: "setbit"
def setbit_uint64(a: UInt64 | int, b: UInt64 | int, c: bool, /) -> UInt64: "setbit"
def setbyte(a: BytesBacked | bytes, b: UInt64 | int, c: UInt64 | int, /) -> Bytes: "setbyte"
def sha256(a: BytesBacked | bytes, /) -> Bytes: "sha256"
def sha3_256(a: BytesBacked | bytes, /) -> Bytes: "sha3_256"
def sha512(a: BytesBacked | bytes, /) -> Bytes: "sha512"
def sha512_256(a: BytesBacked | bytes, /) -> Bytes: "sha512_256"
def shl(a: UInt64 | int, b: UInt64 | int, /) -> UInt64: "shl"
def shr(a: UInt64 | int, b: UInt64 | int, /) -> UInt64: "shr"
def sqrt(a: UInt64 | int, /) -> UInt64: "sqrt"
def substring(a: BytesBacked | bytes, b: UInt64 | int, c: UInt64 | int, /) -> Bytes: "substring3"
def sumhash512(a: BytesBacked | bytes, /) -> Bytes: "sumhash512"
def vrf_verify(s: VrfVerify, a: BytesBacked | bytes, b: BytesBacked | bytes, c: BytesBacked | bytes, /) -> tuple[Bytes, bool]: "vrf_verify $"
