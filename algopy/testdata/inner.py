from algopy import Account, ARC4Contract, Asset, Bytes, Global, OnCompleteAction, TransactionType, Txn, UInt64, arc4, log, op, subroutine, urange

CODE = b"\x08\x26\x01\x03xyz\x28\xb0\x36\x1a\x00\xb0\x81\x01"
CLEAR = b"\x08\x81\x01"


@subroutine
def make_asset(total: UInt64) -> UInt64:
    op.ITxnCreate.begin()
    op.ITxnCreate.set_type_enum(TransactionType.AssetConfig)
    op.ITxnCreate.set_config_asset_total(total)
    op.ITxnCreate.set_config_asset_decimals(1)
    op.ITxnCreate.set_config_asset_default_frozen(False)
    op.ITxnCreate.set_config_asset_unit_name(b"U")
    op.ITxnCreate.set_config_asset_name(b"name")
    op.ITxnCreate.set_config_asset_url(b"url")
    op.ITxnCreate.set_config_asset_metadata_hash(op.sha256(b"metadata"))
    op.ITxnCreate.set_config_asset_manager(Global.current_application_address)
    op.ITxnCreate.set_config_asset_reserve(Global.creator_address)
    op.ITxnCreate.set_config_asset_freeze(Global.current_application_address)
    op.ITxnCreate.set_config_asset_clawback(Global.current_application_address)
    op.ITxnCreate.set_fee(0)
    op.ITxnCreate.submit()
    return op.ITxn.created_asset_id().id


class Inner(ARC4Contract, avm_version=12):
    @arc4.abimethod
    def pay(self, to: Account, amount: UInt64, note: Bytes) -> Bytes:
        op.ITxnCreate.begin()
        op.ITxnCreate.set_type(b"pay")
        op.ITxnCreate.set_sender(Global.current_application_address)
        op.ITxnCreate.set_receiver(to)
        op.ITxnCreate.set_amount(amount)
        op.ITxnCreate.set_note(note)
        op.ITxnCreate.set_fee(0)
        op.ITxnCreate.submit()
        return op.ITxn.tx_id()

    @arc4.abimethod
    def close(self, amount: UInt64) -> None:
        op.ITxnCreate.begin()
        op.ITxnCreate.set_type_enum(1)
        op.ITxnCreate.set_receiver(Txn.sender)
        op.ITxnCreate.set_close_remainder_to(Global.creator_address)
        op.ITxnCreate.set_amount(amount % 1000)
        op.ITxnCreate.submit()
        log(op.ITxn.close_remainder_to())

    @arc4.abimethod
    def assets(self, total: UInt64, frozen: bool) -> UInt64:
        made = make_asset(total)
        op.ITxnCreate.begin()
        op.ITxnCreate.set_type_enum(5)
        op.ITxnCreate.set_freeze_asset(made)
        op.ITxnCreate.set_freeze_asset_account(Global.current_application_address)
        op.ITxnCreate.set_freeze_asset_frozen(frozen)
        op.ITxnCreate.set_fee(0)
        op.ITxnCreate.next()
        op.ITxnCreate.set_type_enum(4)
        op.ITxnCreate.set_xfer_asset(made)
        op.ITxnCreate.set_asset_amount(1)
        op.ITxnCreate.set_asset_sender(Global.current_application_address)
        op.ITxnCreate.set_asset_receiver(Global.current_application_address)
        op.ITxnCreate.set_fee(0)
        op.ITxnCreate.next()
        op.ITxnCreate.set_type_enum(3)
        op.ITxnCreate.set_config_asset(made)
        op.ITxnCreate.set_fee(0)
        op.ITxnCreate.submit()
        return op.GITxn.freeze_asset(0).id + op.GITxn.asset_amount(1)

    @arc4.abimethod
    def leave(self, number: UInt64, amount: UInt64) -> Account:
        op.ITxnCreate.begin()
        op.ITxnCreate.set_type_enum(4)
        op.ITxnCreate.set_xfer_asset(number)
        op.ITxnCreate.set_asset_receiver(Global.current_application_address)
        op.ITxnCreate.next()
        op.ITxnCreate.set_type_enum(4)
        op.ITxnCreate.set_xfer_asset(number)
        op.ITxnCreate.set_asset_amount(amount // 1000)
        op.ITxnCreate.set_asset_receiver(Global.current_application_address)
        op.ITxnCreate.set_asset_close_to(Asset(number).creator)
        op.ITxnCreate.submit()
        return op.ITxn.asset_close_to()

    @arc4.abimethod
    def call(self, first: Bytes, version: UInt64) -> UInt64:
        op.ITxnCreate.begin()
        op.ITxnCreate.set_type_enum(6)
        op.ITxnCreate.set_approval_program(CODE)
        op.ITxnCreate.set_clear_state_program_pages(CLEAR)
        op.ITxnCreate.set_global_num_uint(1)
        op.ITxnCreate.set_global_num_byte_slice(2)
        op.ITxnCreate.set_local_num_uint(3)
        op.ITxnCreate.set_local_num_byte_slice(4)
        op.ITxnCreate.set_extra_program_pages(1)
        op.ITxnCreate.set_application_args(b"created")
        op.ITxnCreate.set_fee(0)
        op.ITxnCreate.submit()
        made = op.ITxn.created_application_id().id
        op.ITxnCreate.begin()
        op.ITxnCreate.set_type_enum(6)
        op.ITxnCreate.set_application_id(made)
        op.ITxnCreate.set_on_completion(OnCompleteAction.UpdateApplication)
        op.ITxnCreate.set_approval_program_pages(CODE)
        op.ITxnCreate.set_approval_program_pages(b"")
        op.ITxnCreate.set_clear_state_program(CLEAR)
        op.ITxnCreate.set_application_args(first)
        op.ITxnCreate.set_application_args(b"second")
        op.ITxnCreate.set_accounts(Global.creator_address)
        op.ITxnCreate.set_applications(Global.current_application_id.id)
        op.ITxnCreate.set_reject_version(version)
        op.ITxnCreate.set_fee(0)
        op.ITxnCreate.submit()
        log(op.ITxn.logs(1))
        log(op.ITxn.application_args(1))
        return op.ITxn.num_app_args()

    @arc4.abimethod
    def with_asset(self) -> UInt64:
        made = make_asset(UInt64(10))
        op.ITxnCreate.begin()
        op.ITxnCreate.set_type_enum(6)
        op.ITxnCreate.set_approval_program(CODE)
        op.ITxnCreate.set_clear_state_program(CLEAR)
        op.ITxnCreate.set_application_args(b"")
        op.ITxnCreate.set_assets(made)
        op.ITxnCreate.submit()
        return op.ITxn.assets(0).id - made + op.ITxn.num_assets()

    @arc4.abimethod
    def key(self, last: UInt64) -> None:
        op.ITxnCreate.begin()
        op.ITxnCreate.set_type_enum(2)
        op.ITxnCreate.set_vote_pk(op.sha256(b"vote"))
        op.ITxnCreate.set_selection_pk(op.sha256(b"selection"))
        op.ITxnCreate.set_state_proof_pk(op.concat(op.sha256(b"x"), op.sha256(b"y")))
        op.ITxnCreate.set_vote_first(Global.round)
        op.ITxnCreate.set_vote_last(Global.round + last)
        op.ITxnCreate.set_vote_key_dilution(10)
        op.ITxnCreate.submit()

    @arc4.abimethod
    def quiet(self, on: bool) -> bool:
        op.ITxnCreate.begin()
        op.ITxnCreate.set_type_enum(2)
        op.ITxnCreate.set_nonparticipation(on)
        op.ITxnCreate.submit()
        return op.ITxn.nonparticipation()

    @arc4.abimethod
    def rekey(self) -> Account:
        op.ITxnCreate.begin()
        op.ITxnCreate.set_type_enum(1)
        op.ITxnCreate.set_rekey_to(Global.current_application_address)
        op.ITxnCreate.submit()
        return op.ITxn.rekey_to()

    # A loop builds a group. Without a transaction there is nothing to submit.
    @arc4.abimethod
    def many(self, n: UInt64) -> UInt64:
        op.ITxnCreate.begin()
        for i in urange(n):
            if i > 0:
                op.ITxnCreate.next()
            op.ITxnCreate.set_type_enum(1)
            op.ITxnCreate.set_receiver(Txn.sender)
            op.ITxnCreate.set_amount(i)
            op.ITxnCreate.set_fee(0)
        op.ITxnCreate.submit()
        return op.GITxn.amount(0) + op.ITxn.amount()
