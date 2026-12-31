# A page for contracts

TypeScript with Bun, Biome and TypeScript 7. Never use npm, ESLint or Prettier here.

- The contract is another project of this workspace. Read its `AGENTS.md` before you change it.
- `src/clients/` is generated. Do not edit it: `tealgokit project run build` writes it from the build of the contract, so build that first.
- Calls of the contract belong in `src/savings.ts`, each with a case in `src/savings.test.ts`. `src/main.ts` only shows them.
- Amounts are `bigint` in microAlgos. A method that pays out needs `extraFee` for its inner transaction.
- Done means that `tealgokit project run build`, `vet` and `test` pass. `test` needs LocalNet. If there is none, say that it did not run.
- The page is for LocalNet. Do not put a mnemonic or key into it.
