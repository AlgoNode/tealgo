# Assembler

`tealgo asm` turns a `.teal` file of program version 13 or 14 into a program and a source map. It needs no node and no network.

```sh
tealgo asm contract.teal            # writes contract.bin and contract.map.json
tealgo asm -o out/app.bin contract.teal    # writes out/app.bin and out/app.map.json
```

The file must name its version with `#pragma version 13` or `14`. Every other version is refused, and so is a file without one. A file with an error changes no output. All errors are printed, each as `file:line:column: message`. Lines and columns start at one and a column counts bytes.

The source map has the [format of a build](BUILD.md#source-maps): the program counters of each instruction with its line and bytes in the file. A constant block or a salt that the assembler adds has a row without a line. An instruction from a macro points to the use of the macro.

## Language

Everything in the [TEAL documentation](https://dev.algorand.co/concepts/smart-contracts/languages/teal/) for the two versions:

- `#pragma version`, `#pragma typetrack`, `#pragma autosalt` and `#define`
- comments, labels and several instructions on a line, separated by `;`
- `int` with numbers and names, `byte` with strings, hex, base32 and base64, `addr` and `method`
- `txn`, `gtxn`, `gtxns`, `itxn`, `gitxn`, `extract` and `replace` by their number of immediates
- constants used more than once in a block, or the blocks of the file

As in the reference assembler, wrong types on the stack are errors until `#pragma typetrack false`. A program that can sign gets a salt if its address could be a public key, until `#pragma autosalt false`.

## Evidence

The assembler of the pinned node ran on the same files as `tealgo asm`. The comparison covers the bytes, the refusal, the first line with an error and the line of every instruction. Columns and texts of errors are not compared. Where the node gives the line of a `#define`, see below, the line of tealgo is not checked against it. The [unit tests](../compiler/assemble_test.go) and a fuzz target need no node.

The numbers are from 27 December 2026. There was no difference outside the list below.

| Files | Version 13 | Version 14 |
|---|---|---|
| Every instruction with every field, forms and limits of immediates and constants, and refused forms | 23,607 equal, 40,105 refused | 24,384 equal, 41,004 refused |
| Generated programs with constants, macros, labels and all instructions | 76,820 equal, 22,406 refused | 73,869 equal, 25,430 refused |
| Short programs with any types on the stack and in scratch space | 62,124 equal, 37,876 refused | 62,172 equal, 37,828 refused |
| Lines from pieces of words | 4,800 equal, 95,200 refused | 4,800 equal, 95,200 refused |
| Programs with one or more random changes | 5,032 equal, 83,276 refused | 4,951 equal, 83,448 refused |
| Branches over distances close to a limit | 8,588 equal, 1,412 refused | 8,588 equal, 1,412 refused |
| 2,082 TEAL files of other compilers and projects with their version replaced | 2,056 equal, 26 refused | 2,055 equal, 27 refused |

- The 392 listings of builds from our test contracts, for both versions and both optimization levels, give the programs of their builds.
- The nine of these files that are for version 13: seven equal, two refused, because they use an instruction that the pinned node has only in version 14. There is none for version 14.
- 27 other programs of version 13, disassembled by the node, give their own bytes again with `#pragma autosalt false`.

The node crashes on 0.7 to 0.8% of the generated programs, 0.6 to 0.7% of the changed programs and 24 of the forms for each version. Those are not compared. Of the changed programs 11% have another version or none.

## Differences

- Versions other than 13 and 14 are refused, and so is a file without a version. The node takes it as version 1.
- For a statement that starts with a macro, errors and the map give the line of its use. The node gives the line of the `#define`.
- For a line of 64 KiB or more, the error gives that line. The node gives the one before.
- `pushbytess base64 AA==` pushes one value. The type checks of the node count two, one for each word.
- The type checks use the value 8 for `int 010`. The node assembles 8 and checks with 10.
- More than 256 constants that are used twice, and `loads` or `stores` with a constant above 255, assemble. The node crashes on them.
- After an error the types on the stack are forgotten, so later lines can have fewer errors. The first line is the same.
- A branch that is out of reach is an error only when nothing but such branches and jumps to themselves is wrong, and one at a time. The node reports it next to other errors.
- A line that macros expand to more than 1,048,576 words is refused.
- There are no warnings. The node warns about a method signature that ARC-4 does not allow, for example.

## Not tested

The programs did not run on a ledger, because equal bytes behave the same. Program size and the limits of a deployment are not checked. Error columns have tests of their own only.
