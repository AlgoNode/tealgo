// Calls contracts of TealGo and Algorand Python on a private node through the clients
// that tealgokit generated. See TestGeneratedClients.
import assert from 'node:assert/strict'
import { AlgorandClient } from '@algorandfoundation/algokit-utils'
import { ArraysFactory } from './ArraysClient'
import { type Member, PledgesFactory } from './pledgesClient'
import { StateFactory } from './StateClient'
import { TariffFactory } from './tariffClient'

const { ALGOD_URL, ALGOD_TOKEN, FAUCET } = process.env as Record<string, string>
const url = new URL(ALGOD_URL)
const algorand = AlgorandClient.fromConfig({
  algodConfig: { server: `${url.protocol}//${url.hostname}`, port: url.port, token: ALGOD_TOKEN },
})
algorand.setDefaultValidityWindow(1000)
const owner = algorand.account.fromMnemonic(FAUCET)
const other = algorand.account.random()
await algorand.send.payment({ sender: owner, receiver: other, amount: (10).algo() })
const defaults = { defaultSender: owner }

// Pledges: a payment as an argument, records in boxes, an event, opt-in, close-out and delete.
const { appClient: pledges } = await algorand.client.getTypedAppFactory(PledgesFactory, defaults).send.create.create({ args: {} })
const pay = (microAlgos: number) =>
  algorand.createTransaction.payment({ sender: owner.addr, receiver: pledges.appAddress, amount: microAlgos.microAlgo() })
await algorand.send.payment({ sender: owner, receiver: pledges.appAddress, amount: (1).algo() })
await assert.rejects(pledges.send.offer({ args: [1, 1], sender: other }), /only the owner/)
assert.equal((await pledges.send.offer({ args: { seconds: 100, factor: 3 } })).return, 1n)
assert.deepEqual(await pledges.state.box.terms(), [[100n, 3n]])
await pledges.send.move({ args: { next: 1 } })
const slot = await pledges.send.pledge({ args: { deposit: pay(1_100_000), amount: 1_000_000, term: 0 }, extraFee: (2000).microAlgo() })
assert.equal(slot.return, 0n)
const { confirmation } = await pledges.send.reward({ args: { deposit: pay(300_000) } })
assert.equal(Buffer.from(confirmation.logs![0]).toString('hex', 0, 12), `8531982e${(300_000).toString(16).padStart(16, '0')}`)
const earned: [bigint, [boolean, boolean, boolean, boolean]] | undefined = await pledges.earned({ args: { who: owner.toString() } })
assert.deepEqual(earned, [300_000n, [true, false, false, false]])
const member: Member | undefined = await pledges.state.box.records.value(owner.toString())
assert.equal(member?.pledges[0][1], 3_000_000n)
assert.equal((await pledges.send.sweep({ args: { who: [owner.toString(), other.toString()] }, extraFee: (20_000).microAlgo() })).return, 1n)
await pledges.send.optIn.bare()
assert.equal((await pledges.send.visit({ args: { note: 'hé' } })).return, 1n)
assert.equal(await pledges.state.local(owner).visits(), 1n)
await pledges.send.closeOut.visit({ args: { note: 'bye' } })
await assert.rejects(pledges.send.delete.bare({ extraFee: (1000).microAlgo() }), /still in use/)
await pledges.send.move({ args: { next: 2 } })
assert.equal((await pledges.send.take({ args: { slot: 0 }, extraFee: (1000).microAlgo() })).return, 1_000_000n)
assert.equal((await pledges.send.collect({ args: {}, extraFee: (1000).microAlgo() })).return, 300_000n)
assert.equal(await pledges.state.global.members(), 0n)
await pledges.send.delete.bare({ extraFee: (1000).microAlgo() })

// Tariff: values of templates, among them the key of a state value, and read-only methods.
const { appClient: tariff } = await algorand.client.getTypedAppFactory(TariffFactory, defaults).send.create.bare()
assert.equal(await tariff.total({ args: {} }), 18n)
assert.deepEqual(await tariff.limits({ args: {} }), [1n, 0])
await assert.rejects(tariff.send.settle({ args: { amount: 4 } }), /fee/)
await tariff.send.settle({ args: { amount: 9 } })
assert.equal(await tariff.state.global.paid(), 9n)

// Arrays and State are written in Algorand Python: arrays, local state and maps.
const { appClient: arrays } = await algorand.client.getTypedAppFactory(ArraysFactory, defaults).send.create.bare()
const off: [boolean, boolean, boolean, boolean, boolean, boolean, boolean, boolean, boolean, boolean] = Array(10).fill(false) as typeof off
const group = arrays.newGroup().flags({ args: { a: [true, false], b: off, i: 6 } })
for (const n of [1n, 2n, 3n]) group.compared({ args: { a: [n], b: [n], c: { on: true, value: n } } }) // for their opcode budget
const [flags] = (await group.send()).returns
assert.equal(flags?.[2].indexOf(true), 6)
const { appClient: state } = await algorand.client.getTypedAppFactory(StateFactory, defaults).send.create.bare()
await state.send.optIn.bare()
assert.equal((await state.send.local({ args: { a: 5, b: 'n' } })).return, 7n)
assert.deepEqual(await state.state.local(owner).note(), { first: 5n, second: 'n' })
assert.deepEqual((await state.send.named({ args: { a: 'ab', b: 3 } })).return, [[3n, 'ab'], false])
assert.deepEqual(await state.state.global.names.value('ab'), { first: 3n, second: 'ab' })
console.log('all calls are right')
