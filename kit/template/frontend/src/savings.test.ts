import { expect, test } from 'bun:test'
import { AlgorandClient, Config } from '@algorandfoundation/algokit-utils'
import { nullLogger } from '@algorandfoundation/algokit-utils/types/logging'
import { balance, create, deposit, withdraw } from './savings'

// Without settings this runs on LocalNet. ALGOD_SERVER, ALGOD_PORT, ALGOD_TOKEN
// and DISPENSER_MNEMONIC name another network.
test('savings', async () => {
  // Else the calls that must fail write long errors into the output of a test that passes.
  Config.configure({ logger: nullLogger })
  const algorand = AlgorandClient.fromEnvironment()
  // New accounts, so that tests can run at the same time. fromEnvironment would create a wallet on
  // LocalNet, and that fails if another program creates the same one.
  const dispenser = await algorand.account.dispenserFromEnvironment()
  const owner = algorand.account.random().addr.toString()
  const ann = algorand.account.random().addr.toString()
  for (const account of [owner, ann]) await algorand.account.ensureFunded(account, dispenser, (2).algo())

  const savings = await create(algorand, owner)
  expect(await deposit(savings, ann, 1_000_000n)).toBe(1_000_000n)
  expect(await withdraw(savings, ann, 400_000n)).toBe(600_000n)
  expect(await deposit(savings, ann, 5n)).toBe(600_005n)
  expect(await balance(savings, ann)).toBe(600_005n)
  await expect(withdraw(savings, ann, 600_006n)).rejects.toThrow('amount')
  await expect(savings.send.pause({ sender: ann, args: { until: 0n } })).rejects.toThrow('only the owner')
}, 60_000)
