"""Calls contracts of TealGo and Algorand Python on a private node through the clients
that tealgokit generated. See TestGeneratedClients."""

import base64
import os
from collections.abc import Callable
from typing import Any
from urllib.parse import urlparse

import algokit_utils as ak
from arrays_client import ArraysFactory, Cell, ComparedArgs, FlagsArgs
from pledges_client import EarnedArgs, MoveArgs, OfferArgs, PledgeArgs, PledgesFactory, RewardArgs, SweepArgs, TakeArgs, VisitArgs
from state_client import LocalArgs, NamedArgs, StateFactory
from tariff_client import SettleArgs, TariffFactory

url = urlparse(os.environ["ALGOD_URL"])
node = ak.AlgoClientNetworkConfig(f"http://{url.hostname}", os.environ["ALGOD_TOKEN"], url.port)
algorand = ak.AlgorandClient.from_config(node)
algorand.set_default_validity_window(1000)  # 10 rounds are over at once on a node with a round per transaction
owner = algorand.account.from_mnemonic(mnemonic=os.environ["FAUCET"]).address
other = algorand.account.random().address


def pay(receiver: str, micro: int) -> ak.PaymentParams:
    return ak.PaymentParams(sender=owner, receiver=receiver, amount=ak.AlgoAmount(micro_algo=micro))


def fee(micro: int) -> ak.CommonAppCallParams:
    return ak.CommonAppCallParams(extra_fee=ak.AlgoAmount(micro_algo=micro))


def refused(message: str, call: Callable[[], object]) -> None:
    try:
        call()
    except Exception as e:
        assert message in str(e), e
    else:
        raise AssertionError(f"expected {message}")


algorand.send.payment(pay(other, 10_000_000))

# Pledges: a payment as an argument, records in boxes, an event, opt-in, close-out and delete.
pledges, _ = algorand.client.get_typed_app_factory(PledgesFactory, default_sender=owner).send.create.create()
algorand.send.payment(pay(pledges.app_address, 1_000_000))
refused("only the owner", lambda: pledges.send.offer(OfferArgs(seconds=1, factor=1), ak.CommonAppCallParams(sender=other)))
assert pledges.send.offer(OfferArgs(seconds=100, factor=3)).abi_return == 1
assert [tuple(t) for t in pledges.state.box.terms] == [(100, 3)]
pledges.send.move(MoveArgs(next=1))
deposit = algorand.create_transaction.payment(pay(pledges.app_address, 1_100_000))
assert pledges.send.pledge(PledgeArgs(deposit=deposit, amount=1_000_000, term=0), fee(2000)).abi_return == 0
deposit = algorand.create_transaction.payment(pay(pledges.app_address, 300_000))
sent = pledges.send.reward(RewardArgs(deposit=deposit)).confirmation
assert base64.b64decode(sent["logs"][0])[:12] == bytes.fromhex("8531982e") + (300_000).to_bytes(8)  # type: ignore[call-overload]
earned = pledges.send.earned(EarnedArgs(who=owner)).abi_return
assert earned is not None and list(earned) == [300_000, [True, False, False, False]], earned
member = pledges.state.box.records.get_value(owner)
assert member is not None and member.Pledges[0][1] == 3_000_000
assert pledges.send.sweep(SweepArgs(who=[owner, other]), fee(20_000)).abi_return == 1
pledges.send.opt_in.bare()
assert pledges.send.visit(VisitArgs(note="hé")).abi_return == 1
assert pledges.state.local_state(owner).visits == 1
pledges.send.close_out.visit(VisitArgs(note="bye"))
refused("still in use", lambda: pledges.send.delete.bare(ak.AppClientBareCallParams(extra_fee=ak.AlgoAmount(micro_algo=1000))))
pledges.send.move(MoveArgs(next=2))
assert pledges.send.take(TakeArgs(slot=0), fee(1000)).abi_return == 1_000_000
assert pledges.send.collect(fee(1000)).abi_return == 300_000
assert pledges.state.global_state.members == 0
pledges.send.delete.bare(ak.AppClientBareCallParams(extra_fee=ak.AlgoAmount(micro_algo=1000)))

# Tariff: values of templates, among them the key of a state value, and read-only methods.
tariff, _created = algorand.client.get_typed_app_factory(TariffFactory, default_sender=owner).send.create.bare()
assert tariff.send.total().abi_return == 18
limits = tariff.send.limits().abi_return
assert limits is not None and list(limits) == [1, 0], limits
refused("fee", lambda: tariff.send.settle(SettleArgs(amount=4)))
tariff.send.settle(SettleArgs(amount=9))
assert tariff.state.global_state.paid == 9

# Arrays and State are written in Algorand Python: arrays, local state and maps.
arrays, _created = algorand.client.get_typed_app_factory(ArraysFactory, default_sender=owner).send.create.bare()
off = (False, False, False, False, False, False, False, False, False, False)
group = arrays.new_group().flags(FlagsArgs(a=[True, False], b=off, i=6))
for n in (1, 2, 3):
    group.compared(ComparedArgs(a=[n], b=[n], c=Cell(on=True, value=n)))  # for their opcode budget
flags: Any = group.send().returns[0].value
assert flags[2].index(True) == 6, flags
state, _created = algorand.client.get_typed_app_factory(StateFactory, default_sender=owner).send.create.bare()
state.send.opt_in.bare()
local = state.send.local(LocalArgs(a=5, b="n")).abi_return
assert local == 7, local
note = state.state.local_state(owner).note
assert (note.first, note.second) == (5, "n"), note
state.send.named(NamedArgs(a="ab", b=3))
name = state.state.global_state.names.get_value("ab")
assert name is not None and (name.first, name.second) == (3, "ab"), name
print("all calls are right")
