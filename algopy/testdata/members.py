from algopy import Account, Application, ARC4Contract, Asset, Global, String, Txn, UInt64, arc4, log, op


class Members(ARC4Contract, avm_version=12):
    @arc4.abimethod
    def account(self, who: Account) -> UInt64:
        log(who.balance)
        log(who.min_balance)
        log(who.auth_address)
        log(who.total_num_uint)
        log(who.total_num_byte_slice)
        log(who.total_extra_app_pages)
        log(who.total_apps_created)
        log(who.total_apps_opted_in)
        log(who.total_assets_created)
        log(who.total_assets)
        log(who.total_boxes)
        return who.total_box_bytes

    @arc4.abimethod
    def asset(self, number: UInt64) -> Account:
        a = Asset(number)
        log(a.id)
        log(a.total)
        log(a.decimals)
        log(op.itob(UInt64(a.default_frozen)))
        log(a.unit_name)
        log(a.name)
        log(a.url)
        log(a.metadata_hash)
        log(a.manager)
        log(a.reserve)
        log(a.freeze)
        log(a.clawback)
        return a.creator

    @arc4.abimethod
    def application(self, number: UInt64) -> UInt64:
        a = Application(number)
        assert a, "0 is this application, whose program depends on the compiler"
        log(a.id)
        log(a.approval_program)
        log(a.clear_state_program)
        log(a.global_num_uint)
        log(a.global_num_bytes)
        log(a.local_num_uint)
        log(a.local_num_bytes)
        log(a.extra_program_pages)
        log(a.creator)
        log(a.address)
        return a.version

    @arc4.abimethod
    def holding(self, number: UInt64) -> tuple[UInt64, bool]:
        a = Asset(number)
        return a.balance(Txn.sender), a.frozen(Txn.sender)

    @arc4.abimethod
    def member(self, number: UInt64) -> tuple[bool, bool]:
        return Txn.sender.is_opted_in(Asset(number)), Txn.sender.is_opted_in(Application(number))

    # A member that nobody uses still needs its account, asset or application.
    @arc4.abimethod
    def exists(self, which: UInt64, number: UInt64) -> None:
        match which:
            case 0:
                Asset(number).total
            case 1:
                Application(number).creator
            case 2:
                Asset(number).frozen(Txn.sender)
            case 3:
                Txn.sender.is_opted_in(Asset(number))
            case _:
                Account().balance

    @arc4.abimethod
    def same(self, who: Account, number: UInt64) -> String:
        if who == Global.zero_address or who == "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAY5HFKQ":
            return String("nobody")
        if Asset(number) != 0 and Application(number) != Global.current_application_id:
            assert who != Txn.sender, "not the sender"
        return String("somebody")
