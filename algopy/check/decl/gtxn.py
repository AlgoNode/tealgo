# What the compiler knows about algopy.gtxn. The text of a member is its field
# of the AVM. The classes that take their members from several of these, and
# the results in algopy.itxn, are put together in transactions.go.
from algopy import *

class TransactionBase:
    @property
    def sender(self) -> Account: "Sender"
    @property
    def fee(self) -> UInt64: "Fee"
    @property
    def first_valid(self) -> UInt64: "FirstValid"
    @property
    def first_valid_time(self) -> UInt64: "FirstValidTime"
    @property
    def last_valid(self) -> UInt64: "LastValid"
    @property
    def note(self) -> Bytes: "Note"
    @property
    def lease(self) -> Bytes: "Lease"
    @property
    def type_bytes(self) -> Bytes: "Type"
    @property
    def type(self) -> TransactionType: "TypeEnum"
    @property
    def group_index(self) -> UInt64: "GroupIndex"
    @property
    def txn_id(self) -> Bytes: "TxID"
    @property
    def rekey_to(self) -> Account: "RekeyTo"

class PaymentTransaction(TransactionBase):
    def __init__(self, group_index: UInt64 | int) -> None: ...
    @property
    def receiver(self) -> Account: "Receiver"
    @property
    def amount(self) -> UInt64: "Amount"
    @property
    def close_remainder_to(self) -> Account: "CloseRemainderTo"

class KeyRegistrationTransaction(TransactionBase):
    def __init__(self, group_index: UInt64 | int) -> None: ...
    @property
    def vote_key(self) -> Bytes: "VotePK"
    @property
    def selection_key(self) -> Bytes: "SelectionPK"
    @property
    def vote_first(self) -> UInt64: "VoteFirst"
    @property
    def vote_last(self) -> UInt64: "VoteLast"
    @property
    def vote_key_dilution(self) -> UInt64: "VoteKeyDilution"
    @property
    def non_participation(self) -> bool: "Nonparticipation"
    @property
    def state_proof_key(self) -> Bytes: "StateProofPK"

class AssetConfigTransaction(TransactionBase):
    def __init__(self, group_index: UInt64 | int) -> None: ...
    @property
    def config_asset(self) -> Asset: "ConfigAsset"
    @property
    def total(self) -> UInt64: "ConfigAssetTotal"
    @property
    def decimals(self) -> UInt64: "ConfigAssetDecimals"
    @property
    def default_frozen(self) -> bool: "ConfigAssetDefaultFrozen"
    @property
    def unit_name(self) -> Bytes: "ConfigAssetUnitName"
    @property
    def asset_name(self) -> Bytes: "ConfigAssetName"
    @property
    def url(self) -> Bytes: "ConfigAssetURL"
    @property
    def metadata_hash(self) -> Bytes: "ConfigAssetMetadataHash"
    @property
    def manager(self) -> Account: "ConfigAssetManager"
    @property
    def reserve(self) -> Account: "ConfigAssetReserve"
    @property
    def freeze(self) -> Account: "ConfigAssetFreeze"
    @property
    def clawback(self) -> Account: "ConfigAssetClawback"
    @property
    def created_asset(self) -> Asset: "CreatedAssetID"

class AssetTransferTransaction(TransactionBase):
    def __init__(self, group_index: UInt64 | int) -> None: ...
    @property
    def xfer_asset(self) -> Asset: "XferAsset"
    @property
    def asset_amount(self) -> UInt64: "AssetAmount"
    @property
    def asset_sender(self) -> Account: "AssetSender"
    @property
    def asset_receiver(self) -> Account: "AssetReceiver"
    @property
    def asset_close_to(self) -> Account: "AssetCloseTo"

class AssetFreezeTransaction(TransactionBase):
    def __init__(self, group_index: UInt64 | int) -> None: ...
    @property
    def freeze_asset(self) -> Asset: "FreezeAsset"
    @property
    def freeze_account(self) -> Account: "FreezeAssetAccount"
    @property
    def frozen(self) -> bool: "FreezeAssetFrozen"

class ApplicationCallTransaction(TransactionBase):
    def __init__(self, group_index: UInt64 | int) -> None: ...
    @property
    def app_id(self) -> Application: "ApplicationID"
    @property
    def on_completion(self) -> OnCompleteAction: "OnCompletion"
    @property
    def num_app_args(self) -> UInt64: "NumAppArgs"
    @property
    def num_accounts(self) -> UInt64: "NumAccounts"
    @property
    def approval_program(self) -> Bytes: "ApprovalProgram"
    @property
    def clear_state_program(self) -> Bytes: "ClearStateProgram"
    @property
    def num_assets(self) -> UInt64: "NumAssets"
    @property
    def num_apps(self) -> UInt64: "NumApplications"
    @property
    def global_num_uint(self) -> UInt64: "GlobalNumUint"
    @property
    def global_num_bytes(self) -> UInt64: "GlobalNumByteSlice"
    @property
    def local_num_uint(self) -> UInt64: "LocalNumUint"
    @property
    def local_num_bytes(self) -> UInt64: "LocalNumByteSlice"
    @property
    def extra_program_pages(self) -> UInt64: "ExtraProgramPages"
    @property
    def last_log(self) -> Bytes: "LastLog"
    @property
    def num_logs(self) -> UInt64: "NumLogs"
    @property
    def created_app(self) -> Application: "CreatedApplicationID"
    @property
    def num_approval_program_pages(self) -> UInt64: "NumApprovalProgramPages"
    @property
    def num_clear_state_program_pages(self) -> UInt64: "NumClearStateProgramPages"
    @property
    def reject_version(self) -> UInt64: "RejectVersion"
    def app_args(self, index: UInt64 | int, /) -> Bytes: "ApplicationArgs"
    def accounts(self, index: UInt64 | int, /) -> Account: "Accounts"
    def assets(self, index: UInt64 | int, /) -> Asset: "Assets"
    def apps(self, index: UInt64 | int, /) -> Application: "Applications"
    def approval_program_pages(self, index: UInt64 | int, /) -> Bytes: "ApprovalProgramPages"
    def clear_state_program_pages(self, index: UInt64 | int, /) -> Bytes: "ClearStateProgramPages"
    def logs(self, index: UInt64 | int, /) -> Bytes: "Logs"

class Transaction(TransactionBase):
    def __init__(self, group_index: UInt64 | int) -> None: ...
