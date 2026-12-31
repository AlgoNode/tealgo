# What the compiler knows about algopy.itxn. The common parameters of all
# transactions, the members set, submit, copy and stage, and what an
# InnerTransaction takes are added in transactions.go. So are the results.
from algopy import *

class _Set: ...

class _Common(_Set):
    def __init__(self, *, sender: Account | str = ..., fee: UInt64 | int = 0, note: String | Bytes | str | bytes = ..., rekey_to: Account | str = ...) -> None: ...

class Payment(_Set):
    def __init__(self, *, receiver: Account | str, amount: UInt64 | int = ..., close_remainder_to: Account | str = ...) -> None: ...

class KeyRegistration(_Set):
    def __init__(self, *, vote_key: Bytes | bytes = ..., selection_key: Bytes | bytes = ..., vote_first: UInt64 | int = ..., vote_last: UInt64 | int = ...,
        vote_key_dilution: UInt64 | int = ..., non_participation: bool = ..., state_proof_key: Bytes | bytes = ...) -> None: ...

class AssetConfig(_Set):
    def __init__(self, *, config_asset: Asset | UInt64 | int = ..., total: UInt64 | int = ..., unit_name: String | Bytes | str | bytes = ...,
        asset_name: String | Bytes | str | bytes = ..., decimals: UInt64 | int = ..., default_frozen: bool = ..., url: String | Bytes | str | bytes = ...,
        metadata_hash: Bytes | bytes = ..., manager: Account | str = ..., reserve: Account | str = ..., freeze: Account | str = ..., clawback: Account | str = ...) -> None: ...

class AssetTransfer(_Set):
    def __init__(self, *, xfer_asset: Asset | UInt64 | int, asset_receiver: Account | str, asset_amount: UInt64 | int = ..., asset_sender: Account | str = ...,
        asset_close_to: Account | str = ...) -> None: ...

class AssetFreeze(_Set):
    def __init__(self, *, freeze_asset: Asset | UInt64 | int, freeze_account: Account | str, frozen: bool) -> None: ...

class ApplicationCall(_Set):
    def __init__(self, *, app_id: Application | UInt64 | int = ..., approval_program: Bytes | bytes | tuple[Bytes, ...] = ...,
        clear_state_program: Bytes | bytes | tuple[Bytes, ...] = ..., on_completion: OnCompleteAction | UInt64 | int = ..., global_num_uint: UInt64 | int = ...,
        global_num_bytes: UInt64 | int = ..., local_num_uint: UInt64 | int = ..., local_num_bytes: UInt64 | int = ..., extra_program_pages: UInt64 | int = ...,
        app_args: tuple[object, ...] = ..., accounts: tuple[Account, ...] = ..., assets: tuple[Asset, ...] = ..., apps: tuple[Application, ...] = ...,
        reject_version: UInt64 | int = ...) -> None: ...

class InnerTransaction(_Set):
    def __init__(self, *, type: TransactionType) -> None: ...

class _Result(TransactionBase): ...

def submit_txns(first: _Set, /) -> None: ...
def submit_staged() -> None: ...
def abi_call(method: object, /) -> None: ...
