// Puts values into a finished signature program, as package fill does in Go. See
// "Values after the build" in docs/TealGo.md. tealtest/clients_test.go compares both.
import { createHash } from 'node:crypto'
import { ed25519 } from '@noble/curves/ed25519.js'
import { ABIType, type ABIValue, type Address, LogicSig } from 'algosdk'

interface Manifest {
  avm: number
  later?: { name: string; type: string; bytes: number; at: number[] }[]
  salt?: number
  check?: string
}

// A number is a bigint, one with decimals too: 1.25 of ufixed64x2 is 125n. An
// address is its text, and [32]byte takes a Uint8Array.
export type Value = bigint | boolean | string | Uint8Array

export function fill(manifest: Manifest, unfilled: Uint8Array, values: Record<string, Value>): { program: Uint8Array; address: Address } {
  const { avm, later = [], salt: last = -1, check } = manifest
  if (later.length === 0 || !check) throw new Error('the manifest has no values to fill in')
  if (unfilled[0] !== 127) throw new Error('the program is no program.unfilled')
  const text = `avm ${avm} salt ${last}\n` + later.map((v) => `${v.name} ${v.type} ${v.bytes} ${v.at.join(' ')}\n`).join('')
  if (createHash('sha256').update(unfilled).update(text).digest('hex') !== check) throw new Error('the program and the manifest are not of one build')
  const end = unfilled.length - 3 // the salt and its instruction, 0x20 0x01 0x00
  if (avm < 1 || avm > 126 || last !== end + 2 || [32, 1, 0].some((b, i) => unfilled[end + i] !== b)) throw new Error('the manifest has another format')
  for (const name of Object.keys(values)) if (!later.some((v) => v.name === name)) throw new Error(`the program has no value named ${name}`)

  const program = unfilled.slice()
  const used = new Set<number>([0])
  program[0] = avm
  for (const { name, type, bytes, at } of later) {
    if (!Object.hasOwn(values, name)) throw new Error(`no value for ${name}`)
    const data = encode(name, type, values[name])
    if (data.length !== bytes || at.length === 0) throw new Error(`the value of ${name} takes ${bytes} bytes`)
    for (const place of at) {
      for (let i = place; i < place + bytes; i++) {
        if (!(i > 0 && i < end) || used.has(i) || unfilled[i] !== 0) throw new Error(`the place of ${name} is not empty`)
        used.add(i)
      }
      program.set(data, place)
    }
  }
  // The first salt whose address is no point of the curve, so that nobody can have a key for it.
  for (let salt = 0; salt < 128; salt++) {
    program[last] = salt
    const address = new LogicSig(program).address()
    if (!onCurve(address.publicKey)) return { program, address }
  }
  throw new Error('no salt gives an address without a private key')
}

function encode(name: string, type: string, value: Value): Uint8Array {
  const wrong = new Error(`the value of ${name} is no ${type}`)
  if (/^\[[1-9]\d*\]byte$/.test(type)) {
    if (value instanceof Uint8Array) return value
    throw wrong
  }
  const want = type === 'bool' ? 'boolean' : type === 'address' ? 'string' : /^u(int|fixed)\d/.test(type) ? 'bigint' : ''
  if (typeof value !== want) throw wrong // also for a type that this file does not know
  if (typeof value === 'boolean') return Uint8Array.of(value ? 1 : 0)
  return ABIType.from(type).encode(value as ABIValue)
}

function onCurve(key: Uint8Array): boolean {
  try {
    ed25519.Point.fromBytes(key, true)
    return true
  } catch {
    return false
  }
}
