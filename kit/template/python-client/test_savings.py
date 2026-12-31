"""Uses the contract savings through its typed client. Without settings it runs on LocalNet, and
ALGOD_SERVER, ALGOD_PORT, ALGOD_TOKEN and DISPENSER_MNEMONIC name another network."""

import algokit_utils as ak
import pytest
from clients.savings import SavingsFactory


def test_savings():
    algorand = ak.AlgorandClient.from_environment()
    # New accounts, so that tests can run at the same time. from_environment would create a wallet on
    # LocalNet, and that fails if another program creates the same one.
    dispenser = algorand.account.dispenser_from_environment()
    owner, ann = algorand.account.random(), algorand.account.random()
    for account in (owner, ann):
        algorand.account.ensure_funded(account.address, dispenser, ak.AlgoAmount(algo=2))

    factory = algorand.client.get_typed_app_factory(SavingsFactory, default_sender=owner.address)
    savings, _ = factory.send.create.create()
    algorand.account.ensure_funded(savings.app_address, owner, ak.AlgoAmount(micro_algo=100_000))
    by_ann = ak.CommonAppCallParams(sender=ann.address)
    # The caller also pays the fee of the payment that the contract makes.
    with_payout = ak.CommonAppCallParams(sender=ann.address, extra_fee=ak.AlgoAmount(micro_algo=1000))

    # The first deposit pays 18,900 for the box of the account.
    payment = algorand.create_transaction.payment(
        ak.PaymentParams(sender=ann.address, receiver=savings.app_address, amount=ak.AlgoAmount(micro_algo=1_018_900))
    )
    assert savings.send.deposit((payment,), by_ann).abi_return == 1_000_000
    assert savings.send.withdraw((400_000,), with_payout).abi_return == 600_000
    assert savings.state.box.balances.get_value(ann.address) == 600_000
    with pytest.raises(Exception, match="amount"):
        savings.send.withdraw((600_001,), with_payout)
    with pytest.raises(Exception, match="only the owner"):
        savings.send.pause((0,), by_ann)
