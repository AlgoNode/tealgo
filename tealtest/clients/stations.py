"""Drives the example examples/testdata/stations.go on a private node with the client that
algokit-client-generator made from a TealGo build."""

import os
from urllib.parse import urlparse

import algokit_utils as ak
from client import StationsFactory

url = urlparse(os.environ["ALGOD_URL"])
node = ak.AlgoClientNetworkConfig(f"http://{url.hostname}", os.environ["ALGOD_TOKEN"], url.port)
algorand = ak.AlgorandClient.from_config(node)
admin = algorand.account.from_mnemonic(mnemonic=os.environ["FAUCET"])
reporter = algorand.account.random()
algorand.send.payment(ak.PaymentParams(sender=admin.address, receiver=reporter.address, amount=ak.AlgoAmount(algo=1)))


def refused(message, call):
    try:
        call()
    except Exception as e:
        assert str(e).endswith(f": {message}"), e
        print(e)
    else:
        raise AssertionError(f"expected {message}")


factory = algorand.client.get_typed_app_factory(StationsFactory, default_sender=admin.address)
refused("limit is a percentage", lambda: factory.send.create.open((0,)))
stations, _ = factory.send.create.open((25,))
stations.send.add_station((7, reporter.address))
stations.send.report((7, 1000), ak.CommonAppCallParams(sender=reporter.address))
stations.send.report((7, 1250), ak.CommonAppCallParams(sender=reporter.address))
value, time = stations.send.latest((7,)).abi_return
assert value == 1250 and time > 0
assert stations.state.global_state.count == 1
assert stations.state.global_state.reporters.get_value(7) == reporter.address
refused("only the reporter of the station", lambda: stations.send.report((7, 1300)))
print(f"value {value} of application {stations.app_id}")
