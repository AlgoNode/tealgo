# Editor support

TealGo sources look like Go, but Go tools do not know the built-in operations. Two tools help: `gofmt` for the layout and the language server `tealgo-lsp` for everything else.

## Formatting

Use `gofmt`. There is no `tealgo fmt`.

```sh
gofmt -d contract.go   # show the changes
gofmt -w contract.go   # write them
```

`gofmt` keeps the meaning of every valid source. Programs, manifest and ARC-56 file stay the same, apart from source positions, hashes and blanks inside descriptions. A [test](../compiler/format_test.go) checks this for all contracts in this repository, for generated programs, and for both again with scrambled layout.

- `gofmt` moves directives to the end of a doc comment. That is fine. They stay attached, in their order.
- `gofmt` can need a second pass before it changes nothing more: with an indented doc comment, CRLF line ends, or a `return` of several values broken in odd places. Only the layout differs.
- Fix mistyped directives before formatting. `gofmt` turns `//tealgo: method` into the ordinary comment `// tealgo: method`. The build then no longer reports it, and the function is not a method. The language server does not format such a file.

## Language server

```sh
go -C cmd/tealgo-lsp build -o ~/.local/bin/tealgo-lsp .
```

The editor starts it. It talks on standard input and output, writes no files and uses no network.

| Feature | What it does |
|---|---|
| Diagnostics | The same errors as `tealgo build -o`, with the same [identifiers](INTRINSICS.md#diagnostics), 0.1 s after you stop typing |
| Common mistakes | What [`tealgo vet`](VET.md) says about a file without errors: findings as warnings, hints as information, [hints on style](VET.md#style) fainter, each with its repair |
| Formatting | The same as `gofmt`. Nothing happens if the file does not parse |
| Quick fix | `tealgo fix` for a file that still has the older form of the language |
| Hover | Signature and effect of a built-in operation from the [index](INTRINSICS.md#signatures), the type of a field of `txn`, `global` and `app`, or the declaration of a name |
| Definition | Constants, storage, records, functions, [methods](TealGo.md#methods), parameters and local variables, also in an imported package. The path of an [embedded program](TealGo.md#programs-of-other-contracts) opens its file |
| Completion | Built-in operations, the members of `avm`, `txn`, `global`, `app` and imported packages, the methods of a value, the imports, and the declarations of the contract or package |

It reports nothing for ordinary Go files, which are those without any `//tealgo:` directive outside of a `testdata` directory, and all tests. In `testdata` a file without a directive gets the error that it is missing.

### Shared packages

The server finds [packages](TealGo.md#shared-packages) as a build does and reads the text of open files instead of the saved one. A new file counts before it is saved for the first time. The same holds for embedded programs. An error in another file appears at the import or path that leads there, with its place in the message. Editors that show related places can jump to it.

A file with `//tealgo:package` is checked as part of its package, without any contract. Rules that need the contract, such as its reservation, show only there.

### Template values

A source with [templates](TealGo.md#template-variables) needs its values in the editor too. Set them in the initialization options, by file name or by the end of the path. The longest match counts. Every value is text, as after `-D`. Restart the server after a change.

```json
{"templates": {"tariff.go": {"FEE": "5", "KEY": "\"low\""}}}
```

### Program version

Set `"avm": 13` next to the templates for sources that are built with [`-avm 13`](BUILD.md#targets). It holds for all files. The default is 14, as for a build.

```json
{"avm": 13, "templates": {}}
```

### Keep gopls away

`gopls` reports `undefined: Assert` and similar errors in TealGo files. The Go extension of VS Code can also add imports of Go packages, which TealGo rejects. The setups below give the files to `tealgo-lsp` instead.

If a Go module has contracts and Go tests, keep the contracts below a `testdata` directory. `gopls` and `go vet ./...` read all other directories of a module, whatever the editor calls the file. In a try with `gopls` and VS Code a contract outside of `testdata` had 24 errors, one below it none. Another way is the setting `"gopls": {"build.directoryFilters": ["-**/contracts"]}`, which also gave none.

The setups for Neovim and Helix were run with Neovim 0.13.0 and Helix 25.07.1, the one for VS Code with 1.151.1 on Linux.

### VS Code

The extension is in [editor/vscode](../editor/vscode). It is in no marketplace yet, so build it with [Bun](https://bun.sh):

```sh
cd editor/vscode
bun install
bun run package
code --install-extension tealgo-0.1.0.vsix
```

It needs `tealgo` and `tealgo-lsp` on the path, or their places in the settings.

A `.go` file with `//tealgo:app`, `//tealgo:lsig` or `//tealgo:package` in its first 50 lines gets the language TealGo, with the errors and the help of the server and colors for the directives. The Go extension can stay on. It keeps all other files and all tests.

| Command | What it does |
|---|---|
| TealGo: Build Contract | Builds the open file with [`-debug`](BUILD.md#maps-for-the-avm-debugger) into `out/<name>`. It replaces an older build there, but no other directory |
| TealGo: Debug Last Trace | Opens the newest trace of the folder in the debugger, see [below](#debugging) |

| Setting | Default | Meaning |
|---|---|---|
| `tealgo.path`, `tealgo.server.path` | `tealgo`, `tealgo-lsp` | Name or path of the two programs |
| `tealgo.avm` | 14 | [Program version](#program-version) for errors and builds |
| `tealgo.templates` | `{}` | [Values of templates](#template-values). The server starts again after a change |
| `tealgo.output` | `out` | Directory for builds |

The extension does nothing in a folder that you do not trust, because the settings name programs to run.

### Neovim

For Neovim 0.11 or newer, in `init.lua`. A Go file with a `//tealgo:` line in its first 50 lines becomes a `tealgo` file, so `gopls` does not start for it.

```lua
vim.filetype.add({
  pattern = {
    [".*%.go"] = {
      function(_, buf)
        for _, line in ipairs(vim.api.nvim_buf_get_lines(buf, 0, 50, false)) do
          if line:find("^//tealgo:") then return "tealgo" end
        end
      end,
      { priority = 10 },
    },
  },
})
vim.api.nvim_create_autocmd("FileType", {
  pattern = "tealgo",
  callback = function(event)
    vim.bo[event.buf].commentstring = "// %s"
    vim.schedule(function() vim.bo[event.buf].syntax = "go" end)
  end,
})
vim.lsp.config("tealgo", {
  cmd = { "tealgo-lsp" },
  filetypes = { "tealgo" },
  init_options = { templates = vim.empty_dict() },
})
vim.lsp.enable("tealgo")
```

### Helix

In `languages.toml`. Helix chooses by path, so name your directory in the glob.

```toml
[language-server.tealgo]
command = "tealgo-lsp"
config = { templates = {} }

[[language]]
name = "tealgo"
scope = "source.tealgo"
grammar = "go"
file-types = [{ glob = "contracts/*.go" }]
comment-token = "//"
indent = { tab-width = 4, unit = "\t" }
language-servers = ["tealgo"]
auto-format = true
```

For colors, create `runtime/queries/tealgo/highlights.scm` in the Helix configuration directory with the one line `; inherits: go`.

## Debugging

You can step through the source of a call that a [contract test](CLIENTS.md#contract-tests-in-go) made. This uses the [AlgoKit AVM Debugger](https://marketplace.visualstudio.com/items?itemName=algorandfoundation.algokit-avm-vscode-debugger) of the Algorand Foundation, an extension of its own. TealGo: Debug Last Trace offers to install it.

1. Run the tests with the folder that is open in the editor: `TEALGO_TRACE="$PWD" go test ./...`
2. Set a breakpoint in the contract, or in a package that it imports.
3. Run TealGo: Debug Last Trace.

The trace is a recording. You can step forward and back, into helpers and out of them, and see the call stack, the stack of the machine, the scratch slots, global and local state and boxes. A refused call ends at the line that refused it. The [variables of tealtest](CLIENTS.md#traces) choose which calls leave a trace.

Without our extension, open a file in `debug_traces` and use the button of the debugger. For a refused call with a `.sources.avm.json` of its own next to the trace, put that file into the launch configuration as `programSourcesDescriptionFile`.

What it does not show:

- **Names of variables.** The debugger knows slots, not variables. The operation in its state names the variable, as in `store 3 // price`. With `-O 0` a variable keeps its slot. The optimizer keeps many values only on the stack, drops lines and puts small helpers in place of their calls, so a test that wants every line builds with `tealtest.BuildWith` and `compiler.Options{Plain: true}`.
- **Columns.** All instructions of a line are one place. A breakpoint in a line stops before its first instruction.
- **Shared routines.** A routine of the compiler with several uses, such as the check of an array, has no line. Stepping passes over it.
- **Other contracts** without a map of ours. The debugger asks for a map or shows the disassembled program.

## Other tools

There is no JSON form of the errors. Each line has the stable form `file:line:column: IDENTIFIER: reason`, which editors and CI systems can read with a pattern. Columns count bytes from one. The language server converts them to the UTF-16 columns that editors expect.

## Limits

- After a change in a package, an open contract is checked again at its next edit.
- As in a build, only errors of the first failing stage appear. Fixing them can show others.
- The type behind `x.Name(` comes from the text of the file. If that does not tell it, as for the result of a [generic function](TealGo.md#generic-functions), hover, definition and completion give the methods of all types.
- Hover shows no types of local variables. Definition does not follow record fields or methods of remote interfaces.
- An editor replaces invalid UTF-8 before the server sees it, so only the build reports `E_INPUT` for such a file.
- The links in hover texts lead to the main branch of the repository on GitHub.

## Tests

The extension: `bun install`, `bun run check` and `bun test` in `editor/vscode`. [test/editor/run.ts](../editor/vscode/test/editor/run.ts) tries it in VS Code itself, with the Go extension and the debugger.

The server is a Go module of its own, so `go test ./...` in the root does not include it.

```sh
go -C cmd/tealgo-lsp test ./...
go -C cmd/tealgo-lsp test -run - -fuzz FuzzSource -fuzztime 1m -parallel 4 .
go -C cmd/tealgo-lsp test -run - -bench .
```
