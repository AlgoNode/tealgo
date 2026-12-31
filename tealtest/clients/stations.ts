// Drives the example examples/testdata/stations.go on a private node with the client that
// algokit-client-generator made from a TealGo build.
import assert from 'node:assert/strict'
import { AlgorandClient } from '@algorandfoundation/algokit-utils'
import { StationsFactory } from './client'

const { ALGOD_URL, ALGOD_TOKEN, FAUCET } = process.env as Record<string, string>
const url = new URL(ALGOD_URL)
const algorand = AlgorandClient.fromConfig({
  algodConfig: { server: `${url.protocol}//${url.hostname}`, port: url.port, token: ALGOD_TOKEN },
})
algorand.setDefaultValidityWindow(1000)
const admin = algorand.account.fromMnemonic(FAUCET)
const reporter = algorand.account.random()
await algorand.send.payment({ sender: admin, receiver: reporter, amount: (1).algo() })

// Creation, first with an argument that the contract refuses.
const factory = algorand.client.getTypedAppFactory(StationsFactory, { defaultSender: admin })
await assert.rejects(factory.send.create.open({ args: [0] }), /limit is a percentage/)
const { appClient: stations } = await factory.send.create.open({ args: { arg1: 25 } })

await stations.send.addStation({ args: { arg1: 7, arg2: reporter.addr.toString() } })
await stations.send.report({ args: { arg1: 7, arg2: 1000 }, sender: reporter })
await stations.send.report({ args: [7, 1250], sender: reporter })

// The result has the type [bigint, bigint].
const { return: result } = await stations.send.latest({ args: { arg1: 7 } })
assert(result !== undefined)
const [value, time]: [bigint, bigint] = result
assert.equal(value, 1250n)
assert(time > 0n)

// A key with a descriptor has a typed read, a map one for each key.
assert.equal(await stations.state.global.count(), 1n)
assert.equal(await stations.state.global.reporters.value(7n), reporter.addr.toString())

// A refused call carries the message of the assertion.
await assert.rejects(stations.send.report({ args: [7, 1300] }), /Runtime error when executing stations .*: only the reporter of the station$/)
console.log(`value ${value} of application ${stations.appId}`)
