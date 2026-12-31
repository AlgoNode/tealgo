# Security

Nobody outside the project has audited the compiler. Test each contract yourself before it holds money.

**Report in private:** write to security@nodely.io. Do not open a public issue for

- a program that does something else than its source says,
- a wrong bound in the manifest, such as a cost that a call can exceed,
- a check that the documents promise and the program does not have,
- a way to make the compiler, the assembler or the language server read, write or run something that it should not.

Send the source, the command, the version (`tealgo --help` prints it) and, if you have one, a call that shows the fault. If a contract on a public network is affected, say so first.

Fixes are made for the newest version only, as long as there is no release. A mistake in a contract that is not caused by the compiler belongs to the author of that contract. Report a fault of the node to [its project](https://github.com/algorand/go-algorand/security).
