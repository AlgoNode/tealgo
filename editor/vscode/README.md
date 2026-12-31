# TealGo for VS Code

For contracts in [TealGo](https://github.com/AlgoNode/tealgo), Algorand smart contracts in Go syntax.

- Errors of the compiler while you type, completion, hover and formatting, from `tealgo-lsp`.
- Colors for the `//tealgo:` directives.
- **TealGo: Build Contract** builds the open file into `out/<name>`.
- **TealGo: Debug Last Trace** opens the last call of a failed test in the AlgoKit AVM Debugger, which is a separate extension of the Algorand Foundation.

Files with `//tealgo:app`, `//tealgo:lsig` or `//tealgo:package` get the language TealGo. All other Go files stay with the Go extension.

Install `tealgo` and `tealgo-lsp` first. The [editor guide](https://github.com/AlgoNode/tealgo/blob/main/docs/EDITOR.md) has the steps and the settings.
