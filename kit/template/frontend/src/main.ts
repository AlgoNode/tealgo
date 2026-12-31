// A page for LocalNet only: it takes the rich account of LocalNet and creates a
// contract at each start. Another network needs a wallet and a known application.
import './buffer'
import { AlgorandClient } from '@algorandfoundation/algokit-utils'
import { balance, create, deposit, withdraw } from './savings'

const form = document.querySelector('form') as HTMLFormElement
const show = (id: string, text: string) => {
  const place = document.getElementById(id)
  if (place) place.textContent = text
}
const algos = (micro: bigint) => (Number(micro) / 1e6).toString()

async function start() {
  const algorand = AlgorandClient.defaultLocalNet()
  const who = (await algorand.account.localNetDispenser()).addr.toString()
  const savings = await create(algorand, who)
  show('app', savings.appId.toString())
  show('account', who)
  show('held', algos(await balance(savings, who)))
  show('message', 'Ready')

  form.addEventListener('submit', async (event) => {
    event.preventDefault()
    const button = (event as SubmitEvent).submitter as HTMLButtonElement
    const amount = BigInt(Math.round(Number(new FormData(form).get('amount')) * 1e6))
    button.disabled = true
    show('message', 'Sending')
    try {
      const held = await (button.name === 'deposit' ? deposit : withdraw)(savings, who, amount)
      show('held', algos(held))
      show('message', 'Done')
    } catch (error) {
      show('message', `Failed: ${error instanceof Error ? error.message : error}`)
    } finally {
      button.disabled = false
    }
  })
}

start().catch((error) => show('message', `Is LocalNet running? ${error}`))
