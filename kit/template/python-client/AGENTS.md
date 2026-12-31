# A client for contracts

Python with uv and pytest. Never use pip or poetry here.

- The contract is another project of this workspace. Read its `AGENTS.md` before you change it.
- `clients/` is generated. Do not edit it: `tealgokit project run build` writes it from the build of the contract, so build that first.
- Amounts are integers in microAlgos. A method that pays out needs `extra_fee` for its inner transaction.
- Read values from `client.state`. A call of a read-only method asks the node for a trace, which works on LocalNet but not on a node without `EnableDeveloperAPI`.
- Done means that `tealgokit project run build` and `test` pass. `test` needs LocalNet. If there is none, say that it did not run.
- Never write a mnemonic or key into a file that Git sees.
