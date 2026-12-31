# Contributing

Open an issue before a larger change, above all for a change of the language. A report of a wrong program needs the source, the command and what you expected. If a wrong program could cost somebody money, follow [SECURITY.md](SECURITY.md) instead.

## Checks

```sh
./check.sh                   # everything
./check.sh compiler server   # some of it
```

| Check | What it runs | Needs besides Go |
|---|---|---|
| `compiler` | Format, `go vet`, root module tests and the [offline playground](examples/golden/README.md#interactive-playground) build | |
| `server` | The same for the language server | |
| `kit` | The same for `tealgokit` and the Algorand Python compiler | |
| `contracts` | [Contract tests](docs/CLIENTS.md#contract-tests-in-go) on a private node | [Tools for the node](docs/LEDGER.md#what-you-need) |
| `ledger` | The [ledger comparison](docs/LEDGER.md) | The same |
| `scripts` | shellcheck and actionlint | shellcheck |
| `archive` | Builds the release archives and throws them away | GNU tar |

On four busy cores with empty caches `compiler` took 33 minutes, `contracts` 9, `ledger` 8, `archive` 4 and `kit` 2. GitHub Actions runs the same commands. The tests of the generated clients in TypeScript and Python are skipped there, and by you too unless you [install their tools](docs/CLIENTS.md#checking-this-page). All modules need Go 1.27. The node goes to `out/node` and stays there for the next run.

## Rules

- **A program keeps its bytes** unless the change is meant to change them. Say in the pull request which programs changed and why. The stored listings in `testdata` and the sizes in `m1/ledger.txt` show some of these changes, not all.
- **A change of the emitted code** needs the `ledger` check. If its results change on purpose, put the new `summary.txt` into `m1/ledger.txt`.
- **A bug fix** comes with a test that fails without it.
- **A new file** needs a line in [LICENSES.tsv](LICENSES.tsv). Work of others keeps its notice and brings the text of its license. Nothing under the GPL or AGPL can come in, and no code or text may be copied from the node or from PuyaPy.
- **A new module** that the compiler links needs a good reason.
- **Documents** say what a run showed, and what was not tested. Tests build every example in them. The [skill](skills/tealgo/SKILL.md) has the text of [AGENTS.md](AGENTS.md) below its own first part. Change both in the same way.
- Add a line to [CHANGELOG.md](CHANGELOG.md) if a user can notice the change.

Your contribution is under the [MIT License](LICENSE).
