# tealgokit

`tealgokit` works on a whole project, with the commands and the project file of [AlgoKit](https://github.com/algorandfoundation/algokit-cli). It builds contracts in TealGo and in Algorand Python, runs their tests and starts a local network. It makes new projects and deploys them. Building needs neither Python nor Docker nor a network, and it collects no use data. More commands are planned.

[tealgokit and AlgoKit compared](ALGOKIT.md) has every command and option of both, what is missing and what is worse.

There are no binaries yet. In a clone of the repository:

```sh
go -C kit build -o ~/.local/bin/tealgokit ./cmd/tealgokit
```

## New project

```sh
tealgokit init                                                # asks
tealgokit init --name shop --defaults                         # a workspace with a contract
tealgokit init --name shop --defaults --no-workspace          # only the contract
tealgokit init --name shop --template frontend --defaults
```

| Template | Contents |
|---|---|
| `contract` | A savings contract, its test, `AGENTS.md` and `CLAUDE.md` for coding agents, settings for VS Code, a workflow for GitHub, README |
| `python-client` | The contract, and beside it a typed client with a test. Needs [uv](https://docs.astral.sh/uv) |
| `frontend` | The contract, and beside it a small page with a typed client and a test. Needs [Bun](https://bun.sh). The page works on LocalNet only, since it has no wallet |

The options are those of `algokit init`: `--name`, `--template`, `--template-url`, `--template-url-ref`, `--defaults`, `--answer NAME VALUE`, `--git`, `--bootstrap`, `--workspace`, `--ide`, and `--no-` before the last four. In a workspace the project is added to it, and a client comes without a second contract if there is a contract project. `init` never overwrites a file, and if one is in the way it writes nothing.

**Contracts before clients.** `init` writes the names of all contract projects into `build` under `[project.run]` in the file of the workspace. So `project run build` builds them first, and `algokit project run build` does too. If `algokit init` adds a contract, add its name yourself.

**Your clone of TealGo.** `go.mod` of a new project names a clone, where coding agents also read the documents. `init` takes the one that `tealgokit` was built in, or `TEALGO_REPO`, or `-a tealgo_path DIR`. A project can also take [a fixed version without a clone](CLIENTS.md#contract-tests-in-go).

**Other templates.** `--template-url` takes a directory or a Git repository with a [Copier](https://copier.readthedocs.io) template. `init` warns first, because the files of a template are programs that you will run. It runs no command of a template itself, and it installs nothing for such a project unless you say `--bootstrap` or yes. Read the files first. Templates with `_tasks`, `_migrations` or `_jinja_extensions` are refused.

**With AlgoKit.** Our templates work there too. Python and TypeScript clients need a workspace with the contract:

```sh
algokit init --template-url https://github.com/AlgoNode/tealgo -a tealgo_path /path/of/your/clone
```

## Project commands

| Command | What it does |
|---|---|
| `project bootstrap all` | Copies `.env.template` to `.env`, gets the Go modules and the node for contract tests if there is none or it is [too old](CLIENTS.md#a-node-that-is-too-old), and the packages with uv, poetry, npm, pnpm or bun. Never installs those programs. The node comes from the script of this `tealgokit`, not from the project. `--ci` asks nothing |
| `project run NAME` | Runs an entry of `project.run`. In a workspace it runs in each project that has it, side by side unless the workspace file gives an order. `-p`, `-t` and `-l` choose projects or only show them |
| `project list` | The projects of the workspace |
| `project call METHOD ARG...` | Calls a [method of a deployed contract](#call-a-contract) |
| `project link` | In a project of the type `frontend`: generates typed clients for the contracts of the workspace. `--all`, `-p NAME`, `-l python` |

Options and exit codes are those of AlgoKit, except here:

- A failed bootstrap in `init` gives the exit code 1. AlgoKit gives 0.
- A question ends with the exit code 1 and changes nothing if the program gets SIGINT, SIGTERM or SIGHUP, or if its terminal is gone.
- `project run` in a workspace shows the output of each project.
- A lock file decides about the package manager before your setting does.
- `project bootstrap go` and `bun` are ours. No node is built for Windows, so `go` says there how contract tests use the local network.
- `project link` stops with an error if two different contracts have the same name, and keeps the first client. AlgoKit keeps the last one and says nothing. The names of the files are those of AlgoKit: for a contract `Same` it is `Same.ts` or `same.py`.
- `project link` generates with version 6.0.2 for TypeScript and 2.2.0 for Python, unless the project has the generator or `--version` names another.

## Build

```sh
tealgokit compile                      # the project
tealgokit compile contracts/counter.go # files or directories
tealgokit compile python               # one language: tealgo or python
```

```
contracts/counter.go: artifacts/contracts/counter (approval 79, clear 4 bytes)
py/hello.py: artifacts/py/Hello (approval 84, clear 4 bytes)
```

Each contract gets a directory with [the files of `tealgo build`](BUILD.md), byte for byte. An error in one contract does not stop the others. The exit code is 1 if one failed, 2 if the command line is wrong, else 0. Findings of the [static checks](#check) are printed too, but they stop nothing.

| Option | Meaning |
|---|---|
| `--out-dir DIR` | Where the directories go, instead of the directory of the project |
| `--target-avm-version 13` | [Program version](BUILD.md#targets), 14 by default. Use 13 for consensus v43 |
| `-O 0` | Without the [optimizer](BUILD.md#optimizer) |
| `-T NAME=VALUE` | Value of a [template](TealGo.md#template-variables), once for each. All contracts that declare it get it |
| `--strict` | Do not write a TealGo contract with a finding of [`vet`](VET.md), and print the hints too. There are no such checks for Algorand Python. No contract is written that [fell back to the direct translation](BUILD.md#if-the-optimizer-is-wrong). An older build stays |
| `--lookup KIND` | How a TealGo program [finds the method](BUILD.md#method-lookup) |
| `-v VERSION` | Stop unless the compiler has this version |

**What is a contract.** A `.go` file with a line `//tealgo:app` or `//tealgo:lsig`, and each contract class of a `.py` file that imports `algopy`. Tests, hidden directories, `vendor`, `node_modules`, virtual environments and the output directory are left out. A file that you name goes to the compiler in any case. `tealgokit -v compile` names Python files that turned out to have no contract. If there is none at all, you get a warning and the exit code 0, as from PuyaPy.

**Where a build goes.** To `project.artifacts` of the project file, or to `artifacts`. Below it the path follows that of the source, seen from the parent of the output directory or else from the project. With `--out-dir` it is seen from the path that you name. The last part is the name of the `.go` file or of the Python class. `compile python --out-dir DIR` starts `DIR` at the path, not at the current directory. That is how PuyaPy does it.

**What is replaced.** A new build replaces an old one as a whole. A directory with any other file in it stays as it is, and the build of that contract fails. So does a build that would share its directory with another contract. If a contract has an error, its older build stays.

**Other than PuyaPy:** the files have the names of `tealgo build`, such as `Hello/contract.arc56.json`. For Algorand Python there is also `Hello.arc56.json` beside the directory `Hello`, the name that the templates of AlgoKit look for. It has the programs and messages, so a client made from it can create the contract. There is no ARC-32 file. Only some options of PuyaPy exist. [From PuyaPy to tealgo-py](PYTHON.md) tells what is refused, what can differ and how to compare both.

## Typed clients

```sh
tealgokit generate client contracts/counter.go -l typescript     # counterClient.ts
tealgokit generate client -l python                              # all contracts of the project
tealgokit generate client artifacts/py/Hello -o 'clients/{contract_name}.ts'
```

```
contracts/counter.go: built artifacts/contracts/counter, because there was no build
artifacts/contracts/counter/contract.arc56.json: counterClient.ts
```

The path is a contract, a build, an interface file of any compiler, ARC-56 or ARC-32, or a directory with some of them. Without a path it is the project. A build that is missing or does not fit the source is made first, with the options of the old build. What counts is the text of the source and of its imports, not the time.

`-o`, `-l`, `-v`, the default names, `{contract_name}`, `{app_spec_dir}` and the exit codes are those of AlgoKit. Options that `tealgokit` does not know go to the generator. A build is compared with its source first, as in a [deployment](#deployment). The generators are those of AlgoKit, version 6.0.2 for TypeScript and 2.2.0 for Python. One in the project comes first, `-v` names another version. One that has to be fetched starts in an empty directory, so an `.npmrc` or `uv.toml` of the project does not count for it. Put the generator into the project if you need a registry of your own. Nothing is installed: bun, pnpm or npm runs the one for TypeScript, uv or pipx the one for Python. [Clients](CLIENTS.md#typed-clients) tells how to use the result and which names differ in it.

Other than AlgoKit:

- A missing directory for the client is made.
- Two different contracts for one file are an error that names both. AlgoKit keeps the first and says nothing.
- A contract whose name has other characters than letters, digits, `_` and `-` is refused, because the name becomes a part of a path.
- A missing file or one that is no interface gives a warning and the exit code 0, as in AlgoKit.

To use `algokit generate client` on a build of ours, name `Hello.arc56.json`, or the output of `tealgo clientspec`. For the directory AlgoKit takes `Hello/contract.arc56.json`, and that client cannot create the contract.

**Generators of the project.** `[generate.NAME]` with `path` and `description` in `.algokit.toml` adds the command `tealgokit generate NAME`. The path has a Copier template. `-a QUESTION ANSWER` answers a question, `-p` names another path. No file is overwritten.

Such a generator is a program: it can run commands with your rights. So `tealgokit` asks before it runs one. A yes counts for this generator until one of its files changes, and is kept in `generators.toml` of the [settings](#settings-shell-and-help-with-problems). It does not count for a path of `-p`. `--force` skips the question. Without a terminal and without a yes nothing runs.

## Check

`tealgokit vet` runs [the checks of `tealgo vet`](VET.md) on all TealGo contracts of the project, or on the files and directories that you name. It has the options `-T` and `--target-avm-version` of `compile`, and `--json` for one list of all findings. The exit code is 1 with findings, and 2 if a contract could not be checked. Hints do not count. Algorand Python contracts are not checked.

## Test

`tealgokit test` runs the commands of `project.run.test`, or `go test ./...` in a Go module. In a workspace it runs the tests of each project. The exit code is 1 if one failed. Arguments go to the last command, options for it after two dashes:

```sh
tealgokit test -- -run Counter
```

[Clients and contract tests](CLIENTS.md#contract-tests-in-go) shows how to write tests. A test for AVM 14 stops with a clear message if the node is [too old](CLIENTS.md#a-node-that-is-too-old). `tealgokit doctor` shows the same without a test. If you write `test = { commands = ["tealgokit test"] }`, `algokit project run test` works too.

As in AlgoKit, a command runs without a shell, so it has no pipes and no variables, and `env_file` does not change a variable that is already set. Unlike AlgoKit, `tealgokit` does not turn `poetry run` into `uv run`, and a `dir` that is missing is an error.

## Local network

`tealgokit localnet` runs a private Algorand network in containers: a node, KMD and the indexer. It needs Docker Engine 25 and Docker Compose 2.23.1 or later. The first start downloads about 400 MB.

```sh
tealgokit localnet start             # AVM 14
tealgokit localnet start --avm 13    # consensus v43
```

| Service | Address |
|---|---|
| algod | `http://localhost:4001` |
| KMD | `http://localhost:4002` |
| indexer | `http://localhost:8980` |

Ports and token (64 times the letter `a`) are those of AlgoKit LocalNet, so its libraries find this network without a setting. The accounts with funds are in the wallet of KMD that has no password.

| Command | What it does |
|---|---|
| `localnet start` | Starts the network as it was, or makes one. Another AVM version, `--no-dev` or `--port-offset` needs a new network. You are asked first, or say `--force` |
| `localnet stop`, `reset` | Stops it and keeps its state, or replaces it by a new one with the same settings |
| `localnet status`, `logs` | Addresses, versions and rounds, or the output of the containers. `status` ends with 1 if something does not run |
| `goal ARGS`, `localnet console` | Runs [goal](https://dev.algorand.co/docs/algokit-cli/python/latest/features/goal/) in the container, or opens a shell there. `goal` starts the network if needed. Files that the arguments name are copied in, and what goal writes is copied back |
| `explore`, `localnet explore` | Opens the explorer [Lora](https://lora.algokit.io/). It also takes `testnet` and `mainnet` |

**Beside AlgoKit LocalNet.** `tealgokit` never changes a network of AlgoKit, running or stopped, and AlgoKit does not see ours. Only one of them can have the ports. If they are taken, `start` says by whom and names the way out: `tealgokit localnet start --port-offset 100` adds 100 to every port. Lora does not find a network at other ports.

**Networks with a name.** `--name NAME` makes another network with files of its own, below `localnet_NAME` in the directory of the [settings](#settings-shell-and-help-with-problems) or in that of `--config-dir`. You can change its `docker-compose.yml`. That of the network without a name is written anew at each start. If you name another image for the node and it is too old for AVM 14, `start` says so and ends with 1. One network runs at a time, and the other commands mean the one that runs.

**Without containers here.** `tealgokit localnet codespace` runs the same network in a [GitHub Codespace](https://docs.github.com/en/codespaces) and leads its ports to this machine:

```sh
gh auth login --scopes codespace     # once, with the GitHub CLI gh
tealgokit localnet codespace         # until Ctrl-C, at most four hours
```

It makes the Codespace in your GitHub account, where it [can cost money](https://docs.github.com/en/billing/concepts/product-billing/github-codespaces). At the end, also after an error, it deletes the Codespace. If it cannot, it says so and names the command that does.

| Option | Meaning |
|---|---|
| `--keep` | Stops the new Codespace at the end and does not delete it. It costs no compute time then, but its storage counts until you delete it. The commands to use it again and to delete it are printed |
| `-n`, `--codespace-name NAME` | The Codespace of that name is used again with its network. It was there before, so it is only stopped at the end. If there is none, a new one gets the name |
| `-f`, `--force` | Deletes the earlier Codespaces whose names begin with `tealgokit-localnet_`. Without it you are asked, and without a terminal nothing is deleted |
| `-t`, `--timeout MINUTES` | When the end comes at the latest, 240 by default |
| `-m`, `--machine TYPE` | `basicLinux32gb` by default, the smallest one |
| `-a`, `-k`, `-i` | Ports here for algod, KMD and the indexer. `TEALGO_LOCALNET` needs that of KMD right after that of algod |
| `-r`, `--repo-url REPO` | Another repository for a new Codespace. Its image needs Docker Compose 2.23.1 and an SSH server, as the default image of GitHub has |

`gh` opens the ports to the network around this machine too. On first use it can make a key pair in `~/.ssh`. The other `localnet` commands and `goal` do not reach a network in a Codespace. It was tried on GitHub on 30 December 2026 with the smallest machine: a new network answered after about 80 seconds, contract tests ran against it, and stopping, using it again and deleting worked. Not tried there: Ctrl-C while the Codespace is still being made, and whether blocks from before a stop are still there after it. GitHub can refuse the ports at first (400: Bad Request). The command then connects again by itself.

**Other than AlgoKit:**

- `localnet codespace` deletes the Codespace at the end, as AlgoKit does. `--keep` is ours, and so is that a Codespace named with `-n` is used again and stays. If something fails the exit code is 1, where AlgoKit gives 0. It neither installs `gh` nor logs in for you.
- The images are fixed by the version of `tealgokit`, so `--check` and `--update` do nothing.
- The ports are open to this machine only, not to the network around it.
- The containers can use 2 GB of memory together.
- The node is the build of go-algorand that the [compiler was compared with](CLIENTS.md#setup), not the last release. That one runs AVM 14 at older prices.

To remove a network with all it stored: `docker compose --project-name tealgokit_localnet down --volumes`.

## Deployment

```sh
tealgokit compile --target-avm-version 13
tealgokit project deploy localnet
tealgokit project deploy testnet --dry-run    # shows what would happen and sends nothing
```

`project deploy` creates the application of each contract, changes it, or leaves it as it is. It uses the builds in the project, and refuses one that is missing or older than its source. It also compiles each source again in memory, with the options that the build names, and compares the programs and the interface. This takes less than a second for most contracts. If they differ, or if another version of the compiler made the build, nothing is sent and the message says how to build again. Values of [templates](TealGo.md#template-variables) are part of the build, so look at them in the plan. This is the first deployment on a local network:

```text
KMD gets the account DEPLOYER with 1,000 ALGO
localnet (http://localhost:4001) as 3TYJISXMXWHGF2YGHV7X5BN7GSDRPCSVYX3OPA6FXPZTPPY6ZFCVF634JQ
vault: create
  why       the account has no application of this name
  programs  113 and 4 bytes for AVM 13, 0 extra pages, from artifacts/contracts/vault
  storage   global 1 numbers and 1 byte values, local 1 and 0
  templates FEE=5
  costs     0.001 ALGO of fees, locks 0.1785 ALGO of the balance
vault: application 1005 created, transaction FTIUTUFM4DTM66Z3WEQUBSYWKCQZTWQM5GTFPIKBMD5GKMO2NXJQ
```

A second call says `vault: stays as it is, application 1005`. If the program changed, it stops and names the ways to go on.

**Call it.** A contract is not called by its deployment. [`project call`](#call-a-contract) does it:

```sh
tealgokit project call deposit --pay 5
```

**It finds the application by the account and the name.** So always deploy with the same account. Another one would get a second application, and `DEPLOYER_SENDER` in `.env.NETWORK` prevents that: any other key is refused.

| Option | Meaning |
|---|---|
| `--dry-run` | Reads the network, simulates each transaction on the node and shows the result. Sends nothing, and needs no key if `DEPLOYER_SENDER` or `--deployer` tells the address |
| `--on-update ANSWER` | If the programs differ. `fail` is the default. `update` changes the application in place, and it keeps its state. `append` makes a second one. `replace` deletes it with its state and makes a new one |
| `--on-schema-break ANSWER` | If the application needs more global state, local state or program pages. The answers are the same. `update` enlarges it in place. For local state the ledger cannot do that |
| `--yes` | Yes to all questions: before an update, a deletion and MainNet. In the [project file](#settings) it answers only for an update or a deletion that loses nothing |
| `--ci`, `--non-interactive` | Asks nothing, so it stops where a question is open. Also with the variable `CI`. Together with a `--yes` of the project file, a typed `--ci` lets that answer for MainNet too. The variable does not |
| `--app-id ID` | The application to change, if the account has two of the same name |
| `--abandon` | `replace` also deletes an application that holds Algos, assets or boxes. They are lost. In the project file it counts only if you type `--ci` |
| `--deployer NAME`, `--dispenser NAME` | Accounts from the key store. The dispenser pays what the deployer lacks |
| `-p NAME`, `-P DIRECTORY` | Only this project of the workspace, or another directory |
| `-- CONTRACT...` | Only these contracts |

Before the first transaction all contracts are checked and simulated, and if one cannot go on, nothing is sent. If a deployment stops half way, call it again: it finds what is there and does the rest.

| Case | What happens |
|---|---|
| Another template value | It is another program, so `--on-update` decides |
| The program takes no update or deletion | It stops, because the node simulates that first. `append` is the way on |
| `replace`, and the application holds something | It stops, unless you say `--abandon` |
| Two applications of the name | The newest counts. `update` and `replace` want `--app-id` |
| An application of another account | It is never changed, even if its program would allow it |
| Two deployments at the same time | The ledger takes only one creation of a name |
| No indexer, or it is behind | It waits a little and stops, unless the account has no application yet |

### Call a contract

`project call` calls a method of the contract that `project deploy` deployed. These are calls of the starter contract on a local network:

```sh
tealgokit project call                       # shows the methods
tealgokit project call deposit --pay 5       # pays 5 Algos to the application before the call
tealgokit project call withdraw 1000000
tealgokit project call balance ADDRESS       # a readonly method: nothing is sent
```

The third one writes this:

```text
withdraw of savings, application 1002 on LocalNet, as VQQYNYYKQDFVSV5CVYCGYLNXRLZ2USHYNWNDBSI7PLZLIY2IFTOBQVUXVY
  fee     0.002 ALGO for 2 transactions
event   Paid {"To":"VQQYNYYKQDFVSV5CVYCGYLNXRLZ2USHYNWNDBSI7PLZLIY2IFTOBQVUXVY","Amount":1000000}
result  3881100
transaction https://lora.algokit.io/localnet/transaction/U7JKQWWHYSOKCE5ENSAYUIGCMIFKTUPACOFJW3LNHE374GCNAL4Q
```

**What it finds by itself.** The application comes from the account that deployed and the name of the contract, as in `project deploy`. The node simulates the call before anything is sent. That tells the boxes, accounts, assets and applications that the call uses, and what its inner transactions cost. If the call needs a larger budget or more than 8 references, further transactions follow it, each for one more fee. They create an application and delete it at once, so nothing stays. A call that would fail is not sent, so it costs nothing, and the message is the text in your contract, with the code of a [logged error](TealGo.md#errors-that-log-their-code).

**A readonly method is only simulated.** It costs nothing and needs no key. On a public network `DEPLOYER_SENDER`, `--deployer` or `--app-id` has to tell where the application is.

| Argument | How to write it |
|---|---|
| Number, bool | `1000000`, `true` |
| Text | As it is, in quotes for the shell |
| Address, account | The address, or the name of an account of [`task wallet`](#tasks) |
| Asset, application | Its ID |
| Bytes | `0x0102`, `b64:AQI=` or `str:hello`, so that nobody has to guess |
| List, struct | JSON: `'[1, 2]'`, `'{"Name": "tea", "Price": 5}'`. A struct can also be a list of its values. Bytes and addresses in it are written as above |
| Payment, asset transfer | No argument. The options `--pay` and `--transfer` make them |

| Option | Meaning |
|---|---|
| `-n NETWORK` | `localnet` is the default. The same [networks and keys](#networks-and-keys) as for a deployment |
| `--pay ALGOS` | Pays the application before the call, in Algos such as `2.5` |
| `--transfer ASSET=AMOUNT` | Sends the application units of an asset before the call, `1234=2.5` with the decimals of the asset. Both can be repeated if the method takes several |
| `-s ACCOUNT` | Who calls: an address or a name. Without it, the account that deployed |
| `--opt-in`, `--close-out` | The call also opts the account in to the application, or ends that and deletes its local state. Without a method it is a bare call |
| `--dry-run` | Simulates the call, shows the answer and sends nothing. Needs no key if `DEPLOYER_SENDER` or `--deployer` tells the address |
| `--json` | Writes only JSON: `result`, `events`, `logs`, `fee` in microAlgos, `transaction`, and `error` if the call fails. For scripts and agents |
| `--yes` | Yes to the question before MainNet |
| `--again` | Sends a call that was sent in the last 100 rounds already, which are about 5 minutes. Without it the ledger takes the same call only once, so that a repeated command does not pay twice. Not needed on a local network |
| `--ci` | Asks nothing. Also with the variable `CI` |
| `--app-id ID` | Another application than the one of the deployer. If it runs another program than your build, you are warned |
| `--contract NAME`, `-p NAME`, `-P DIRECTORY` | Which contract, project or directory, if there are several |
| `--deployer NAME` | The account in the key store that deployed |

The exit code is 0, 1 if the call or anything else fails, and 2 for a wrong command line or argument.

It does not create, update or delete an application, which is the work of `project deploy`. It has no option to rekey or close an account or to take assets back. Other transactions before the call, such as a call of another application, need a [client](#typed-clients).

### Networks and keys

`localnet`, `testnet` and `mainnet` need no file and use the same nodes as AlgoKit, for the last two free public ones. The name `localnet` is only for this machine, private addresses, names of containers and ports of a Codespace. Another name needs `.env.NAME`. Variables come from the environment, `.env.NETWORK`, `.env` and the defaults, in this order.

| Variable | Use |
|---|---|
| `ALGOD_SERVER`, `ALGOD_PORT`, `ALGOD_TOKEN` | The node. The same with `INDEXER_`, which finds the earlier applications |
| `DEPLOYER_MNEMONIC` | The 25 words of the account that deploys. Without it you are asked, and nothing shows on the screen. Without a terminal one line of the input is read, so a password manager can give it |
| `DEPLOYER_SENDER` | The address that has to deploy. It can be an account that was rekeyed to that key |
| `DISPENSER_MNEMONIC` | The account that pays what the deployer lacks |

On a local network the deployer is the account `DEPLOYER` in KMD, the same as in AlgoKit. The first deployment makes it.

**Never commit an environment file with a key.** `--deployer NAME` avoids the file: the key is in the key store of the system, Keychain, Credential Manager or Secret Service. [`tealgokit task wallet add NAME -m`](#tasks) puts it there. No key is printed or given to a program as an argument.

### Settings

```toml
[project.deploy]
command = "tealgokit project deploy --"          # so that algokit project deploy does the same
environment_secrets = ["DEPLOYER_MNEMONIC"]      # algokit asks for it

[project.deploy.localnet]
environment_secrets = []
on_update = "replace"
on_schema_break = "replace"

[project.deploy.contracts.vault]
version = "1.2"                                  # only for the note of the transaction
create = ["make", "a title", 7]                  # a method that needs arguments
```

`on_update`, `on_schema_break`, `update` and `delete` can stand there for a contract too, and all of it for one network, as `[project.deploy.localnet.contracts.vault]`. The command line comes before the file, a contract before all, and a network before the general part. A creation, update or deletion without arguments needs no setting.

**Through AlgoKit** nobody can answer a question of `tealgokit`, because AlgoKit keeps the output for itself. So an update, a deletion and MainNet stop there without a yes. Give it on the command line: `algokit project deploy mainnet -- --yes`. A `--yes` in the command of the file is enough for an update or a deletion that loses nothing, not for MainNet and not for what an application holds. `tealgokit` knows that AlgoKit runs that command by its words, so whoever types the same words without a network has to add the yes once more. Options from the file are shown before the plan.

**Another command** in `project.deploy.command`, or with `-C`, runs as in AlgoKit, with the variables above in its environment. The options `--dry-run`, `--yes`, `--on-update`, `--on-schema-break`, `--app-id` and `--abandon` are then refused, since that command would not know them.

**Other than AlgoKit:**

- AlgoKit leaves the decisions to a program in the project. Here they are built in, with the same words and the same note in the transaction. Applications that the libraries of AlgoKit deployed are found, and they find ours.
- `update` as an answer to `--on-schema-break` is ours, and so are the six options that the last paragraph names.
- A file of the project comes before the defaults of a network. AlgoKit 2.10.2 ignores the addresses in `.env.localnet`, `.env.testnet` and `.env.mainnet`.
- An option that does not exist is an error. AlgoKit gives it to the command. An unknown name after `-p` is an error in a workspace too.
- The question before MainNet has No as its default. It also comes if another name leads to MainNet, unless the project has another command. `--ci` does not answer it, except for another command.
- `--deployer` takes names of `tealgokit`, not those of `algokit task wallet`.

**Limits.** AVM 14 is refused on MainNet and TestNet, which run AVM 13. Signature programs are left out. The deployer has to be one key, not a multisig account or a hardware wallet. It was tried once on TestNet and never on MainNet.

## Tasks

```sh
tealgokit task wallet add alice -a ADDRESS -m      # asks for the mnemonic, nothing shows
tealgokit task transfer -s alice -r bob -a 5 --whole-units -n testnet
tealgokit task sign -a alice -f payment.txn | tealgokit task send
```

| Command | What it does |
|---|---|
| `wallet add`, `get`, `list`, `remove`, `reset` | Short names for addresses. `-m` also stores the key, in the key store of the system. All other commands take the name in place of an address |
| `wallet backup` | Shows the 25 words of a stored key once, for you to write down |
| `sign` | Shows transactions of `--file` or `--transaction`, asks, and signs. It needs no network |
| `send` | Sends signed transactions of `--file`, of `--transaction` or from `sign` in a pipe |
| `transfer` | Algos, or units of the asset `--id` |
| `opt-in`, `opt-out` | Lets an account receive assets, or closes holdings with a balance of zero, all of them with `--all` |
| `mint` | Puts an image and its metadata on IPFS and makes the asset, by ARC-19 (`--mutable`, the default) or ARC-3 (`--immutable`) |
| `ipfs login`, `logout`, `upload` | Files on IPFS with your account at [Pinata](https://docs.pinata.cloud/quickstart). Everybody can get them |
| `nfd-lookup` | The address of a name such as `name.algo`, or the name of an address |
| `vanity-address` | Makes an account with a word in its address. `-j` limits the cores, and it says how long it can take |
| `analyze` | [`vet`](#check) for files and directories, with reports and `--diff` against the last one |

`-n` names the network, `localnet` without it. Each command has `-h`. Names, options and exit codes are those of AlgoKit.

**Before a key signs.** This is what `sign` shows for a transaction that closes an account. It comes from the very bytes that are signed, and a field that `tealgokit` does not know is an error.

```text
Transaction 1 of 1: 1.500000 ALGO to FCLM...NUBM (bob) from BWXJ...IRJE (alice)
  CLOSES THE ACCOUNT BWXJ...IRJE (alice): all that is left goes to FCLM...NUBM (bob)
  type             payment
  from             BWXJ...IRJE (alice)
  to               FCLM...NUBM (bob)
  amount           1.500000 ALGO
  close to         FCLM...NUBM (bob)
  fee              0.001000 ALGO
  ...
  note             "rent"
  ID               O4EBOWQTKVPGUPX5QJYGOHD4BZ5WMGSOOOCULFUOVMBD4R5RHU7A

Error: transaction 1 closes an account or a holding, see above. If you want that, say --allow-close
```

The addresses are shortened here, and four lines are left out. On the screen all is complete.

- **MainNet always asks**, with the amount, the receiver and the network. `--yes` answers. MainNet is known by the hash of its genesis, so another name or server does not avoid the question.
- **To close** an account or a holding needs `--allow-close` in `sign` and `send`, and a yes on every network. `opt-out` asks too.
- **To give another key the right to sign** needs `--allow-rekey`.
- **The same transaction twice** in 100 rounds, about 5 minutes, is refused by the ledger: a repeated `transfer`, `opt-in`, `opt-out` or `mint` pays once. If you want two equal payments, say `--again`. On a local network each command counts.
- **A fee above 0.1 ALGO** is refused for a transaction that `tealgokit` makes, whatever the node asks for. One that you sign from a file gets a line in capital letters.
- **A line in capital letters** also marks a change of the roles of an asset, the update or deletion of an application, a clear state, and an account that can never take part in the consensus again.
- **A key never shows,** except in `wallet backup`. It is in no output, file, error or argument. Without a terminal the mnemonic is one line of the input.
- **Make a backup.** The key store is on this computer only. If you lose the computer, you lose each account whose 25 words you do not have elsewhere, such as one from `vanity-address`. `tealgokit task wallet backup NAME` shows them after a question, on a screen of its own that goes away when you press a key. `wallet add NAME -m -a ADDRESS` brings the account back. It works only for a person at a terminal: it refuses a pipe, a file and CI, and no option answers the question. A name without a key has no words. After a rekey the words of the old key no longer sign, so back up the name of the new one. A program that records your terminal or shares your screen sees the words too.
- **An account that was rekeyed** signs with the key it was rekeyed to. Store that under any name, the commands find it.

**Other than AlgoKit:**

- `vanity-address` gives the address and the name of the account, not the mnemonic. AlgoKit writes that to the terminal or a file. `wallet backup` is ours.
- `--yes`, `--allow-close`, `--allow-rekey` and `-j` are ours, and so are the questions before MainNet. The documentation of AlgoKit names none for its tasks.
- `wallet add -m` refuses a mnemonic that is not that of the address. AlgoKit warns and stores it. A name can have 50 characters, and there is no limit of 50 names.
- `send` refuses a group with a transaction missing, or in another order, before it sends anything.
- `opt-in` leaves out an asset that the account has already.
- `mint` asks for missing values at a terminal only. In a script, without `--total`, `--decimals` and `--network`, it makes an NFT with one unit on the local network. The metadata of an ARC-3 asset has its hash in the asset and `image_integrity` in the form of the standard. If the metadata has other decimals than the asset, it stops.
- `analyze` runs our own checks on TealGo sources, not Tealer on TEAL.
- The names of `algokit task wallet` are not taken over.

**Limits.** One key signs, not a multisig account or a hardware wallet. Nothing was sent to TestNet or MainNet, to Pinata or to NFD in tests, those were servers of the test. The CID of a file up to 256 KB is compared to the file. For a larger one the answer of Pinata counts, and a warning says so. Compare such a file before you name it in an asset that cannot change.

## Project file

```toml
[project]
type = "contract"
name = "shop"
artifacts = "artifacts"

[project.run]
test = { commands = ["go test ./..."] }
```

`.algokit.toml` is the file of AlgoKit, and `tealgokit` finds it from any directory of the project. If it comes from a directory above, a line on the error output names it. The search ends at your home directory and at the border of a file system. A file of another user is not read: `tealgokit` leaves one above out and stops at one in the current directory. If you trust it, name the directory in `safe.directory`, as for Git: `git config --global --add safe.directory DIR`. A project needs no file. No shell runs a command of the file, so there is no pipe and no variable in it. On Windows a backslash there is a part of a path, and only double quotes keep words together, as in AlgoKit. In a workspace, `compile` builds the projects of type `contract`. Keys that AlgoKit has and `tealgokit` does not use yet are listed by `tealgokit doctor`. A key that AlgoKit does not have is ignored with a message. A file that cannot be read as such is an error.

## What it protects you from

`tealgokit` signs with your keys and runs programs. This is what it checks, and what it cannot.

| If this is hostile | It protects you | It does not |
|---|---|---|
| **A project** that you got from others | A build that does not fit its source is not deployed. MainNet and a loss of funds need a yes that the project cannot give. Nothing is written through a link. Options and accounts from the file are shown. A generator is asked about | **The commands of a project run with your rights:** `project run`, `test`, `bootstrap`, a command in `project.deploy`, and packages with their install scripts. The source itself, its template values and the servers in its `.env` files are what the project says. Read them, or use a machine without keys |
| **A node** | The genesis that it names first counts for the whole command, and the question about MainNet comes from the bytes that are signed. Fees have a limit. You see what is signed | It can lie about balances, results and simulations, keep a transaction back, and see what you send. A readonly call shows what the node says |
| **An indexer** | It cannot name an application of another account or change a program: those come from the node | It can hide an application, so that you would create a second one, or point to another one of the same account. The plan says what comes from the indexer. `--app-id` names the right one |
| **A template** | Its commands are never run, and nothing is installed without your word. Names in it cannot lead outside of the project or into `.git`. Git runs without hooks then | Its files are programs. The first `test` or `bootstrap` runs them |

**What it compares less.** `project call` of a readonly method compares only the digest of the source that the build names, and does not compile again. The digest of a generator that npm or PyPI delivers is not checked, only its version is fixed. Before an update in place it compares the global keys of the ledger with the interface, not local state and boxes: the plan lists the keys, so read it.

## Settings, shell and help with problems

| Command | What it does |
|---|---|
| `tealgokit doctor` | Shows versions, missing programs, a node that is too old for AVM 14, and the project as it was read. `-c` also copies the text |
| `tealgokit config container-engine`, `py-package-manager`, `js-package-manager` | Asks for the value or takes it as an argument. The local network uses the first one. `project bootstrap` and `link` use the package managers if a project does not decide. They are not the settings of AlgoKit |
| `tealgokit completions install`, `uninstall` | Completions for bash and zsh. bash needs the package `bash-completion`. `--shell` names the shell |

Settings are in `~/.config/tealgokit`, or below `XDG_CONFIG_HOME` or `APPDATA`.

The options `--verbose`, `--color`, `--no-color` and `--skip-version-check` come before the command, as in AlgoKit. There is no version check, so the last one does nothing.

## Checking this page

```sh
cd kit
GOWORK=off go test ./...
ALGOKIT=$(which algokit) GOWORK=off go test ./cmd/tealgokit -run AlgoKit
TEALGOKIT_CLIENTS=1 GOWORK=off go test ./cmd/tealgokit -run Clients
COPIER=$(which copier) GOWORK=off go test ./internal/copier -run Copier
TEALGOKIT_DOCKER=1 GOWORK=off go test ./cmd/tealgokit -run Docker
```

`go test ./internal/command -run AlgoKitTable` compares the options of all commands with the list of AlgoKit, and with [the table](ALGOKIT.md#every-command). The tests of new projects need the node in `TEALGO_ALGOD`. The second line makes the same calls to AlgoKit 2.10.2 and compares exit codes, projects, test commands and a new project. The third gets packages from the network and runs both clients on a private node. It also makes clients for six contracts, checks their types and calls four of the contracts through both. The fourth compares the files of our templates with those of Copier 9.19.3. For `generate` the second line needs pipx and the network. It compares exit codes and Python clients, and with `ALGOKIT_PROJECT=<a project of a template of AlgoKit>` also what the generators of that project write. TypeScript clients were not compared with those of AlgoKit. The comparison with AlgoKit gives both programs a home directory of their own. The second line also makes the calls of `project deploy` and `task` to both programs and compares what the command of a project gets. The last one also deploys to a local network with KMD and the indexer. The page was tried once in the browser Lightpanda, on a local network of `tealgokit`. No test calls the real `gh`. The last line runs a real network under the name `test` at free ports, with contracts for AVM 13 and 14, and removes it. It takes about a minute. Podman was not tried. On Windows 11 the tests ran too, on 30 December 2026. Those that need a node, Docker, bash or a terminal are left out there, and each says why. The tests did not run on macOS.
