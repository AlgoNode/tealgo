import type { AlgorandClient } from '@algorandfoundation/algokit-utils'
import { type SavingsClient, SavingsFactory } from './clients/savings'

/** What the first deposit of an account pays for its box, in microAlgos. */
export const boxCost = 18_900n

/** Creates the contract and pays the minimum balance of its account. */
export async function create(algorand: AlgorandClient, owner: string): Promise<SavingsClient> {
  const factory = algorand.client.getTypedAppFactory(SavingsFactory, { defaultSender: owner })
  const { appClient } = await factory.send.create.create({ args: [] })
  await algorand.send.payment({ sender: owner, receiver: appClient.appAddress, amount: (100_000).microAlgo() })
  return appClient
}

export async function balance(savings: SavingsClient, who: string): Promise<bigint> {
  return savings.balance({ args: { who } })
}

/** Both return what the account holds afterwards. */
export async function deposit(savings: SavingsClient, who: string, amount: bigint): Promise<bigint> {
  const first = (await balance(savings, who)) === 0n
  const payment = await savings.algorand.createTransaction.payment({
    sender: who,
    receiver: savings.appAddress,
    amount: (first ? amount + boxCost : amount).microAlgo(),
  })
  const done = await savings.send.deposit({ sender: who, args: { payment } })
  return done.return ?? 0n
}

export async function withdraw(savings: SavingsClient, who: string, amount: bigint): Promise<bigint> {
  // The caller also pays the fee of the payment that the contract makes.
  const done = await savings.send.withdraw({ sender: who, args: { amount }, extraFee: (1_000).microAlgo() })
  return done.return ?? 0n
}
