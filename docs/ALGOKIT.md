# tealgokit and AlgoKit compared

What [tealgokit](KIT.md) does as AlgoKit does it, what it does in another way, what it does not have, and where it is worse. Compared on 30 December 2026 with AlgoKit CLI 2.10.2, the newest release that day, its Python template 1.8.1 and PuyaPy 5.8.1, which that template installed. The system was Linux on x86-64 with Docker 28.5.2. Only local networks were used.

**On Windows 11** both were tried on 30 December 2026, on a machine without Docker:

- **It worked in tealgokit:** the build of the program, `doctor`, settings, a new project from each of the three templates, `project list`, build and `vet`, the build of both typed clients, and the message for an error in a contract. In a session at the screen a key went into the Credential Manager, signed a transaction and was removed again.
- **It worked in AlgoKit:** a new project from its Python template and its build. AlgoKit also listed and built the project of tealgokit.
- **Not checked there:** the local network, contract tests, deployment and calls, because they need Docker. The same goes for questions at the terminal, which no test there can answer.
- **Over SSH** Windows opens no Credential Manager, so neither program can use it. `tealgokit` says so. Poetry then installs no packages, and `algokit init` still ends with 0.
- **With its output in a file** AlgoKit stopped at its first emoji until `PYTHONUTF8=1` was set. The code page of that Windows is 1250.

**On macOS 15** (arm64) `tools/kitcheck/macos.sh` ran on 31 December 2026 on a machine of GitHub without Docker, and all 36 steps passed. They include what is named above for Windows, zsh completions, contract tests on a private node, the tests of deployments and calls, and a key in the login keychain. AlgoKit made and built its Python project there with Python 3.13. With 3.14 its template cannot install the package `coincurve`. **Not checked there:** the local network.

## The same project with both

From an empty directory to a contract that is tested, deployed and called. The commands are the same, only the name of the program and of the template differ:

```sh
algokit init --name shop --template python --git --defaults      # tealgokit init --name shop --template contract --defaults
cd shop
algokit localnet start                                           # tealgokit localnet start --avm 13
algokit project run build
algokit project run test
algokit project deploy localnet
algokit localnet stop
```

It worked with the Python template of AlgoKit and with each of the three templates of tealgokit. AlgoKit also builds and deploys a project of tealgokit, because the project file names the commands. `tealgokit` has to be installed for that.

| Step | AlgoKit | tealgokit |
|---|---|---|
| Before `init` | Python 3.12 and Poetry or pipx. With Python 3.14 the installation failed that day, at the package coincurve | Go. The template `python-client` needs uv, `frontend` needs Bun |
| `init` | Without a terminal it stops at the question about Git, unless `--git` or `--no-git` is given | `--defaults` answers that one too |
| Tests | Only with the answers `preset_name custom` and `use_python_pytest yes`. One runs without a node, two need LocalNet | In each template. The contract test starts a node of its own, the clients need LocalNet |
| Deployment | A program in the project decides, pays the application 1 Algo and calls it once | [Built in](KIT.md#deployment). It does not pay or call the application |
| Call | In the program that deploys, or with a typed client | With [`project call`](KIT.md#call-a-contract), or with a typed client in two of the templates |
| Size of the project | 160 MB with its Python packages | 0.4 MB for `contract`, 32 MB with the Python client, 228 MB with the page. The node for tests, 87 MB, is shared |

**Times of steps that you repeat**, in seconds, the middle one of five. The machine was busy with other work, so only the size of a difference means something. The contracts are not the same: each kit has the one of its template. AlgoKit also makes a client in its build.

| Step | AlgoKit | tealgokit |
|---|---|---|
| Any command starts (`--version`) | 0.7 | 0.01 |
| Build after a change | 7.5 | 0.04 |
| Test | 6.5 | 1.0, and 0.2 if nothing changed |
| Deployment that finds nothing to do | 3.3 | 0.9 |
| `localnet start` after a stop | 2.1 | 2.8 |
| `localnet status` | 1.2 | 0.1 |

## Mistakes of a beginner

Both end with the same exit code in each of these cases, except where the table says so.

| Case | AlgoKit | tealgokit |
|---|---|---|
| Docker is not installed or does not run | Says so in one line | The same |
| Port 4001 is taken | Starts the other containers, then shows the error of Docker. The database keeps running | Looks first and starts nothing. Names who has the port, and an option for other ports |
| A directory without a project | `project run build`: `No such command 'build'` | The same, and that there is no project file |
| `.env.NETWORK` is missing | Names the file | The same |
| The network does not run | `project deploy` ends with the stack trace of Python | One line that names `tealgokit localnet start` |
| The contract does not compile | File, line, message, and the line with a mark below the place. The build of the template said it twice | File, line, column and message, once. It does not show the line |
| A wrong option | Names similar options | The same |
| A wrong command | Does not | Names similar commands |
| The name of the project exists | Asks. Without a terminal it stops, exit code 1 | Names the files in the way and stops, exit code 1 |
| Packages cannot be installed by `init` | Exit code 0 | Exit code 1 |

**After a stop** both keep their stopped containers with the chain, a Docker network and a directory of settings. No process stays. Neither has a command that removes the containers, see [Local network](KIT.md#local-network) for ours.

**Start after a stop.** A container of the node could end at once when it was started again: the image keeps the numbers of its processes in files, and `goal` then ends whatever has such a number now. In one series that hit 8 of 25 starts of AlgoKit LocalNet, and 10 of 25 of ours. Since the repair ours failed in none of 50 more starts. With AlgoKit `localnet reset` helps, which makes a new chain.

## Where tealgokit is worse

- **No release.** You clone TealGo and build the program. A project has the path of that clone in `go.mod`, so another developer has to change it.
- **No debugger.** AlgoKit steps through the source in VS Code. Our source maps have a format of their own, which that debugger cannot read.
- **Errors do not show the line of the source,** only its number.
- **Three templates** against six, and no list of examples to start from. No template for TypeScript, for TEALScript, or for a page with wallets.
- **No dispenser** for TestNet.
- **Not tried by many.** AlgoKit has years of users. Ours ran on one machine with Windows and one with macOS, both without a local network.
- **Windows has no node for contract tests.** They need a running local network there. AlgoKit runs its first test without any node.
- **No completions** for the shells of Windows. That is so in AlgoKit too.
- **The node is no release** of go-algorand, but the [build that the compiler was compared with](CLIENTS.md#setup).
- **The images of the local network change only with tealgokit.** AlgoKit updates them with `localnet reset --update`.

## Every command

One row for each command of either program. "Same" means the same options, and no difference that we know. The options come from `--help` of both. A test writes all columns but the last one, and fails if a command or an option is not in the table or if a difference has no reason. Not in the table are the commands that a project defines, below `project run` and `generate`.

<!-- commands: go test ./internal/command -run AlgoKitTable -update writes all but the last column -->
| Command | Result | Only in AlgoKit | Only in tealgokit | Difference and reason |
|---|---|---|---|---|
| `(no command)` | different |  |  | `tealgokit` has no version check, so `--skip-version-check` does nothing |
| `compile` | different |  | `--lookup`, `-O`, `--optimization-level`, `--out-dir`, `--strict`, `--target-avm-version`, `-T`, `--template-var` | Without a language it builds the whole project in both, which AlgoKit leaves to the project |
| `compile py` | different | `--log-level`, `--output-assembly-report`, `--output-arc32`, `--output-client`, `--debug-level`, `-g`, `--treat-warnings-as-errors`, `-Werror`, `--no-treat-warnings-as-errors`, `--resource-encoding`, `--locals-coalescing-strategy`, `--validate-abi-args`, `--no-validate-abi-args`, `--validate-abi-return`, `--no-validate-abi-return`, `--template-vars-prefix`, `--output-awst`, `--output-awst-json`, `--output-source-annotations-json`, `--output-ssa-ir`, `--output-optimization-ir`, `--output-destructured-ir`, `--output-memory-ir`, `--output-teal-intermediates`, `--output-op-statistics` |  | Built in, so neither Python nor PuyaPy is needed. The files that a build always has cannot be left out, and outputs for the developers of PuyaPy do not exist. [From PuyaPy](PYTHON.md) has the rest. AVM 14 without an option, PuyaPy has 11 |
| `compile python` | different | `--log-level`, `--output-assembly-report`, `--output-arc32`, `--output-client`, `--debug-level`, `-g`, `--treat-warnings-as-errors`, `-Werror`, `--no-treat-warnings-as-errors`, `--resource-encoding`, `--locals-coalescing-strategy`, `--validate-abi-args`, `--no-validate-abi-args`, `--validate-abi-return`, `--no-validate-abi-return`, `--template-vars-prefix`, `--output-awst`, `--output-awst-json`, `--output-source-annotations-json`, `--output-ssa-ir`, `--output-optimization-ir`, `--output-destructured-ir`, `--output-memory-ir`, `--output-teal-intermediates`, `--output-op-statistics` | `--lookup`, `--strict`, `-v` | Built in, so neither Python nor PuyaPy is needed. The files that a build always has cannot be left out, and outputs for the developers of PuyaPy do not exist. [From PuyaPy](PYTHON.md) has the rest. AVM 14 without an option, PuyaPy has 11 |
| `compile tealgo` | ours |  |  | Ours: TealGo contracts only |
| `compile ts` | missing |  |  | TealGo does not compile TypeScript. A project can call `algokit compile ts` in `project.run` |
| `compile typescript` | missing |  |  | TealGo does not compile TypeScript. A project can call `algokit compile ts` in `project.run` |
| `completions` | same |  |  |  |
| `completions install` | same |  |  |  |
| `completions uninstall` | same |  |  |  |
| `config` | same |  |  |  |
| `config container-engine` | different |  |  | Settings of its own, not those of AlgoKit |
| `config js-package-manager` | different |  |  | Settings of its own, not those of AlgoKit |
| `config py-package-manager` | different |  |  | Settings of its own, not those of AlgoKit |
| `config version-prompt` | missing |  |  | There is no release to ask for |
| `dispenser` | missing |  |  | Not built in. `project deploy --dispenser` pays the deployer from an account of yours |
| `dispenser fund` | missing |  |  | Not built in. `project deploy --dispenser` pays the deployer from an account of yours |
| `dispenser limit` | missing |  |  | Not built in. `project deploy --dispenser` pays the deployer from an account of yours |
| `dispenser login` | missing |  |  | Not built in. `project deploy --dispenser` pays the deployer from an account of yours |
| `dispenser logout` | missing |  |  | Not built in. `project deploy --dispenser` pays the deployer from an account of yours |
| `dispenser refund` | missing |  |  | Not built in. `project deploy --dispenser` pays the deployer from an account of yours |
| `doctor` | different |  |  | Also shows the project file as it was read, and a node that is too old |
| `explore` | same |  |  |  |
| `generate` | different |  |  | A generator is asked about before it runs commands |
| `generate client` | different |  |  | The same generators. A path can be a contract too, which is built first. Two contracts for one file are an error |
| `goal` | same |  |  |  |
| `init` | different |  |  | Other templates. No file is overwritten, no command of a template runs, a foreign template installs nothing without `--bootstrap`, and a failed installation gives the exit code 1 |
| `init example` | missing |  |  | No collection of examples. The [golden examples](../examples/golden/README.md) are contracts to read and copy |
| `localnet` | same |  |  |  |
| `localnet codespace` | different |  | `--keep` | `--keep` stops the Codespace instead of deleting it. Exit code 1 if something fails, where AlgoKit gives 0 |
| `localnet config` | different |  |  | Settings of its own, not those of AlgoKit |
| `localnet console` | same |  |  |  |
| `localnet explore` | same |  |  |  |
| `localnet logs` | same |  |  |  |
| `localnet reset` | different |  |  | The images are fixed by the version of `tealgokit`, so `--check` and `--update` do nothing |
| `localnet start` | different |  | `--avm`, `--port-offset` | AVM 14 or 13, and other ports to run beside another network. The ports are open to this machine only. `--check` does nothing |
| `localnet status` | different |  |  | The images are fixed by the version of `tealgokit`, so `--check` and `--update` do nothing |
| `localnet stop` | same |  |  |  |
| `project` | same |  |  |  |
| `project bootstrap` | same |  |  |  |
| `project bootstrap all` | different |  | `--force` | In ours `--force` stands behind each command too |
| `project bootstrap bun` | ours |  |  | Ours: packages with Bun |
| `project bootstrap env` | different |  | `--no-ci`, `--force` | Each of these commands takes the same options in ours |
| `project bootstrap go` | ours |  |  | Ours: Go modules and the node for contract tests |
| `project bootstrap npm` | different |  | `--interactive`, `--non-interactive`, `--force` | Each of these commands takes the same options in ours |
| `project bootstrap pnpm` | different |  | `--interactive`, `--non-interactive`, `--force` | Each of these commands takes the same options in ours |
| `project bootstrap poetry` | different |  | `--ci`, `--interactive`, `--no-ci`, `--non-interactive`, `--force` | Each of these commands takes the same options in ours |
| `project bootstrap uv` | different |  | `--ci`, `--interactive`, `--no-ci`, `--non-interactive`, `--force` | Each of these commands takes the same options in ours |
| `project call` | ours |  |  | [Calls a method](KIT.md#call-a-contract) of a deployed contract. In AlgoKit a program of the project does that |
| `project deploy` | different |  | `--dry-run`, `--yes`, `--on-update`, `--on-schema-break`, `--app-id`, `--abandon` | Deploys by itself if the project names no command of its own. The options are for that |
| `project link` | different |  |  | Two different contracts with one name are an error, AlgoKit keeps the last one |
| `project list` | same |  |  |  |
| `project run` | different |  |  | In a workspace it shows the output of each project. AlgoKit shows only that it worked |
| `task` | same |  |  |  |
| `task analyze` | different |  |  | Our own checks on TealGo sources, not Tealer on TEAL. `--force` does nothing |
| `task ipfs` | same |  |  |  |
| `task ipfs login` | same |  |  |  |
| `task ipfs logout` | same |  |  |  |
| `task ipfs upload` | same |  |  |  |
| `task mint` | different |  | `--again`, `--yes` | `--yes` answers the questions, such as the one before MainNet. `--again` sends the same a second time within five minutes |
| `task nfd-lookup` | same |  |  |  |
| `task opt-in` | different |  | `--again`, `--yes` | `--yes` answers the questions, such as the one before MainNet. `--again` sends the same a second time within five minutes |
| `task opt-out` | different |  | `--again`, `--yes` | `--yes` answers the questions, such as the one before MainNet. `--again` sends the same a second time within five minutes |
| `task send` | different |  | `--allow-close`, `--allow-rekey`, `--yes` | Closing an account and giving a key away need an option of their own |
| `task sign` | different |  | `--allow-close`, `--allow-rekey` | Closing an account and giving a key away need an option of their own |
| `task transfer` | different |  | `--again`, `--yes` | `--yes` answers the questions, such as the one before MainNet. `--again` sends the same a second time within five minutes |
| `task vanity-address` | different |  |  | The key goes to the key store and is not printed |
| `task wallet` | same |  |  |  |
| `task wallet add` | different |  |  | A mnemonic that is not that of the address is refused, AlgoKit warns |
| `task wallet backup` | ours |  |  | Ours: shows the words of a stored key once, at a terminal |
| `task wallet get` | same |  |  |  |
| `task wallet list` | same |  |  |  |
| `task wallet remove` | same |  |  |  |
| `task wallet reset` | same |  |  |  |
| `test` | ours |  |  | Ours: runs `project.run.test`, or `go test` |
| `vet` | ours |  |  | Ours: the [checks](VET.md) for common mistakes |
<!-- end of commands -->
