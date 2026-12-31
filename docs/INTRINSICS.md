# TealGo 0.9 built-ins and diagnostics

This index closes the set of built-ins in the [language specification](TealGo.md). Each name in the first column is case sensitive and callable only as specified. Space-separated names on a row share a signature unless an alternative is shown. Apply the full preconditions and ordered failures of the specification and [instruction appendix](AVM14.md). The last column identifies the operation or implementation and its specific failure conditions. Ordinary target limits, budget, argument effects and evaluation order always apply.

## Name resolution

Use [namespaces and fields](TealGo.md#fields) in new source. Every operation in the signatures table also has an unambiguous `avm.` spelling, including `avm.GMust[address](key)`. Unqualified calls remain valid. Look up a declared source binding first, then a short built-in name. A non-callable binding produces E_TYPE. Never fall back on an overload after a type error. Reject source bindings named Assert, Reject, Trap or Template, which would change the control flow or the values of a build without notice. The other reserved names are listed under [declarations](TealGo.md#declarations-of-a-file). Names of fields, algorithms, curves and transaction kinds are read only in their own places. No declaration hides them there and they take no `avm.` prefix. A source function with the same name as a short built-in is still subject to the normal helper and entry rules.

The compiler resolves reserved qualifiers directly, independent of user functions. It also expands operators, directives, descriptor methods, transaction selectors and inner literals directly to their specified primitives. For example, a function named Sender cannot intercept `txn.Sender`. The fields behind `txn`, `global` and `app` are values, see [fields](TealGo.md#fields). `var g = Global[T](key)` declares a storage descriptor. It is legal only in a package declaration. `Local` and `BoxMap` have only the declaration form, and so do `GlobalMap`, `LocalMap` and `Box`. [Keyed state and single boxes](TealGo.md#keyed-state-and-single-boxes) has their rules. Its `Program` declares an [embedded program](TealGo.md#programs-of-other-contracts) in the same place. The methods `Approval`, `Clear` and `Address` of such a name are constants.

The [descriptor methods](TealGo.md#storage) inherit the effects of their expansions. Get, Must, GetOr and Exists read. Set and Delete write. Every BoxMap method counts as box access. `Create` writes, and `Part` reads or writes depending on where it stands. `Other(app)` in front of a method selects the box of another application and changes none of this. The [inner literals](TealGo.md#inner-transactions) are syntax for ordered builder operations and carry the same Inner effects. A literal that names an asset, or an application next to programs, also [traps for the ID zero](TealGo.md#transaction-literals). Neither descriptors nor literals are general callable values or additional types on the wire.

## Notation

- U means uint64, B bytes, A address, S string, P bool, I any fixed unsigned, X any fixed-point type, N biguint, L legacyuint, V a wire value, T a persistent primitive, C cell, H group transaction handle and F a compile-time token in the appropriate field or algorithm set. W means uint64 or bytes. R means a legal raw parameter payload type. A dash means no result. Type arguments in brackets are required. A repeated variable denotes the same type.
- Pure operations are deterministic on their inputs. Trap denotes a potentially failing computation. Read observes context, storage or scratch. Write modifies persistent data. Local modifies scratch. Inner changes or observes the inner group. Log emits a log. Exit terminates evaluation conditionally or unconditionally.
- Default availability covers approval, router, helpers and clear. Clear transitively excludes every box operation and inner construction. Readonly methods transitively exclude Write and inner construction. Inner result reads require a locally established result view. Binding operations require method inputs and RawResult requires a method return. For effect checking traverse all syntactic branches and callees even if an optimizer can remove a branch.

## Signatures

| Names | Inputs → outputs | Effect and implementation |
|---|---|---|
| `AddWrap SubWrap MulWrap` | U,U → U | Pure low word |
| `MulWide AddWide` | U,U → U,U | Pure double word |
| `MulDiv` | U,U,U → U | MulWide then DivWide. Trap on zero divisor or quotient overflow. |
| `DivWide` | U,U,U → U | Trap on zero divisor or quotient overflow |
| `DivModWide` | U,U,U,U → U,U,U,U | Trap on zero divisor |
| `Pow PowWide` | U,U → U or U,U respectively | Trap on zero to zero or overflow |
| `Sqrt BitLen` | U → U, W → U respectively | Pure floor root or unsigned bit length |
| `Big Legacy` | I → N or L respectively | Pure minimal representation |
| `BigBytes LegacyBytes` | B → N or L respectively | Pure byte-preserving view |
| `Magnitude` | N or L → B | Pure retained bytes |
| `Narrow` | [I](fixed unsigned, N or L as one operand) → I | Trap on numeric overflow |
| `Scaled FromScaled` | X → I and [X](I) → X respectively | Pure views of a fixed-point value as the integer of the same width and back. [Rules](TealGo.md#fixed-point-values) |
| `BigAdd BigSub BigMul BigDiv BigMod` | N,N → N | Byte math, trap on result overflow, underflow or division by zero as applicable |
| `BigEq BigLT BigLE BigSqrt` | N,N → P, except square root N → N | Pure byte math |
| `LegacyAdd LegacySub LegacyMul LegacyDiv LegacyMod` | L,L → L | Same arithmetic traps plus operand lengths |
| `LegacyEq LegacyLT LegacyLE LegacySqrt` | L,L → P, except square root L → L | Trap on operand lengths |
| `HasPrefix HasSuffix Contains` | B,B or S,S → P | Pure search for the second value. Contains costs 13 or 14 units for each place. [Rules](TealGo.md#searching-and-joining) |
| `Join` | array of B or S, separator of that type → B or S | Trap on oversized result. [Rules](TealGo.md#searching-and-joining) |
| `Itob Btoi` | U → B and B → U respectively | Pure serialization or trap on more than eight bytes |
| `AsAddress AddressBytes Zero` | B → A, A → B, () → A respectively | AsAddress traps on width. Others pure. |
| `AsString StringBytes ValidUTF8` | B → S, S → B, B → P respectively | Pure views or explicit UTF-8 test. [`string(b)` and `bytes(s)`](TealGo.md#text-and-characters) are the same views, and StringBytes takes a text in quotes |
| `Len` | B, S or array as one operand → U | Pure count. A constant for a constant text, where only a constant can stand |
| `len` | As `Len` | The same operation. [Rules](TealGo.md#built-in-functions-of-go) |
| `min max` | two or more I, X or N of one type → that type | Pure. Each argument is evaluated once. [Rules](TealGo.md#built-in-functions-of-go) |
| `Extract Replace` | B,U,U → B and B,U,B → B respectively | Trap on invalid range |
| `ExtractUint16 ExtractUint32 ExtractUint64` | B,U → U | Big-endian number of 2, 4 or 8 bytes at an index. Trap on invalid range. [Rules](TealGo.md#sizes-selectors-and-literals) |
| `ByteAt SetByte` | B,U → U and B,U,U → B respectively | Trap on range or invalid byte |
| `GetBit SetBit` | W,U → U and W,U,U → W respectively | Trap on range or invalid bit |
| `BytesAnd BytesOr BytesXor BytesNot` | B,B → B except complement B → B | Pure byte logic |
| `ZeroBytes` | U → B | Trap above 4096 |
| `ModExp` | B,B,B → B | Pure bmodexp, minimal result. Trap on zero modulus or zero to zero. |
| `Hash` | F,B → B | Pure hash per algorithm |
| `VerifyEd25519 VerifyEd25519Bare VerifyECDSA` | B,B,B → P except ECDSA F,B,B,B,B,B → P | Program-bound verification reads program identity. Apply GA verification traps including operand widths. |
| `VerifyRSA512 VerifyRSA1024 VerifyRSA2048 VerifyRSA4096` | F,B,B,B → P | Hash and bmodexp. Trap on a wrong signature or modulus width. |
| `RecoverECDSA DecompressECDSA` | F,B,U,B,B → B,B and F,B → B,B respectively | Pure key coordinates. Trap on widths, an invalid key or a failed recovery. [Rules](TealGo.md#curves-proofs-and-field-hashes) |
| `CurveAdd CurveScalarMul CurveMultiScalarMul CurveMapTo` | F,B,B → B except map F,B → B | Pure point. Trap on widths, unreduced numbers or a point off the curve. No subgroup check. [Rules](TealGo.md#curves-proofs-and-field-hashes) |
| `CurvePairingCheck CurveSubgroupCheck` | F,B,B → P and F,B → P respectively | Pure test. Trap on invalid points, for pairings also outside the subgroup. [Rules](TealGo.md#curves-proofs-and-field-hashes) |
| `VerifyMLDSA` | F,B,B,B,B → P | Pure verification. Trap on a wrong width of key or signature or a context above 255 bytes. AVM 14. [Rules](TealGo.md#curves-proofs-and-field-hashes) |
| `VerifyVRF VerifyFalcon` | F,B,B,B → B,P and F,B,B,B → P respectively | Pure verification. Trap on a wrong key or proof width. [Rules](TealGo.md#curves-proofs-and-field-hashes) |
| `Base64Decode` | F,B → B | Pure decoding with `URLEncoding` or `StdEncoding`. Trap on any other text. [Rules](TealGo.md#base64-and-json) |
| `JSONString JSONUint64 JSONObject` | B,B → S, B,B → U and B,B → B respectively | Read one key of a JSON object. Trap if the text, the key or the kind of the value is wrong. [Rules](TealGo.md#base64-and-json) |
| `MiMC Poseidon2` | F,B → B | Pure hash over field elements. Trap on empty data, widths or an element that is too large. [Rules](TealGo.md#curves-proofs-and-field-hashes) |
| `Assert Trap Reject` | P with optional message literal → – for Assert, () → – otherwise | Exit on false, unconditional trap or unconditional reject respectively |
| `panic` | message literal, constant or declared error → – | `Trap` with a text in the source map. [Rules](TealGo.md#built-in-functions-of-go) |
| `Log` | B → – | Log, trap on limits |
| `delete` | map in storage and a key → – | The `Delete` of that entry, whose result is dropped. [Rules](TealGo.md#storage-like-variables-and-maps) |
| `Emit` | record → – | Log of an ARC-28 event, trap on limits. [Rules](TealGo.md#events) |
| `append` | []T, T, … or []T, []T... → []T | Trap above 4096 bytes. [Rules](TealGo.md#growing-arrays) |
| `Pop` | []T → []T, T | Trap if empty. [Rules](TealGo.md#growing-arrays) |
| `EnsureBudget` | U, payer → – | Inner calls that raise the opcode budget. [Rules](TealGo.md#opcode-budget) |
| `Selector` | signature literal or [a method](TealGo.md#sizes-selectors-and-literals) → B | Pure compile-time selector |
| `InterfaceID` | interface name or standard literal → B | Interface ID of ARC-73, evaluated by the compiler. [Rules](TealGo.md#standards) |
| `SizeOf` | [T]() → U | Compile-time constant, the encoded size of a type of fixed size. [Rules](TealGo.md#sizes-selectors-and-literals) |
| `Template` | [T](name literal) → T | Value from the build, only as the whole value of a package constant: `const fee = Template[uint64]("FEE")`. T is a fixed unsigned or fixed-point number, bool, bytes, address or a type over one of them. In a `Program` declaration it takes a name and a value, without a type. [Rules](TealGo.md#template-variables) |
| `Later` | [T](name literal) → T | Value of a signature program that is filled in after the build, only as the whole value of a package variable: `var customer = Later[uint64]("CUSTOMER")`. T is a fixed unsigned or fixed-point number, bool, address, [n]byte or a type over one of them. [Rules](TealGo.md#values-after-the-build) |
| `Address` | text literal or constant of 58 characters → A | Compile-time address with a checked checksum. [Rules](TealGo.md#sizes-selectors-and-literals) |
| `FromHex FromBase32 FromBase64` | text literal or constant → B | Compile-time bytes. [Rules](TealGo.md#sizes-selectors-and-literals) |
| `Encode Decode` | V → B and [V](B) → V respectively | Trap on oversized result or invalid encoding |
| `DecodeLog` | [V](B) → V | Result of a method in its log. Trap on a wrong prefix or encoding. [Rules](TealGo.md#sizes-selectors-and-literals) |
| `RawBytes RawResult` | Raw[R] → B and [V](B) → Raw[V] respectively | Pure binding views |
| `Account ApplicationID AssetID` | account → A, application → U, asset → U respectively | Pure resolved bindings |
| `GLookup GMust GGetOr` | [T](B) → T,P or T for Must. GetOr [T](B,T) → T | Read, typed checks and missing Must trap |
| `LLookup LMust LGetOr` | As global with A first | Read, same traps plus local access |
| `OtherGlobal OtherLocal` | [T](U,B) → T,P and [T](U,A,B) → T,P respectively | Read, typed and foreign access traps |
| `GRaw LRaw OtherGlobalRaw OtherLocalRaw` | (B), (A,B), (U,B), (U,A,B) respectively → C,P | Read, state access traps |
| `GExists LExists` | B → P and A,B → P respectively | Read, state access traps |
| `CellBytes CellUint` | C → B or U respectively | Trap on wrong AVM kind |
| `GPut GDelete LPut LDelete` | (B,T), (B), (A,B,T), (A,B) respectively → – | Write, state access and schema traps |
| `BoxGet BoxLen BoxExtract` | B → B,P or U,P respectively. Extract B,U,U → B | Read, box access and size traps. Extract requires presence and range. |
| `BoxCreate BoxDelete` | B,U → P and B → P respectively | Write, box access and size traps |
| `BoxPut BoxResize BoxReplace BoxSplice` | (B,B), (B,U), (B,U,B), (B,U,U,B) respectively → – | Write, box access, presence, size and range per operation |
| `OtherBoxGet OtherBoxLen OtherBoxExtract` | As BoxGet, BoxLen and BoxExtract with the application's ID, a U, first | Read a box of another application. Traps also without its permission. [Rules](TealGo.md#boxes-of-other-applications) |
| `OtherBoxCreate OtherBoxDelete OtherBoxPut OtherBoxResize OtherBoxReplace OtherBoxSplice` | As the operation without Other, with the application's ID first | Write a box of another application, which pays its minimum balance. Traps also without its permission. [Rules](TealGo.md#boxes-of-other-applications) |
| `AppParamSet` | AppForeignBoxReads or AppFamilyBoxAccess, P → – | Write a setting of the current application: who else can use its boxes. [Rules](TealGo.md#access-settings) |
| `Block` | U,F → field type | Read, block window and availability traps |
| `Group` | U → H | Pure handle |
| `CreatedID` | U → U | Read, preceding creation required |
| `Balance MinBalance OnlineStake` | A → U except OnlineStake () → U | Read, ledger availability |
| `OptedIn` | A,U → P | Read, account and application access |
| `Holding AssetParam AppParam AccountParam VoterParam` | (A,U,F), (U,F), (U,F), (A,F), (A,F) respectively → field type,P | Read, ledger and cross-resource access |
| `HoldingRaw AssetParamRaw AppParamRaw AccountParamRaw` | Corresponding typed inputs → C,P | Read, identical access traps |
| `InnerBegin InnerNext` | transaction kind → – | Inner, group construction limits |
| `InnerSet InnerAppend` | F,field type → – | Inner, field validation and limits |
| `InnerFee InnerDefaultFee InnerSubmit` | U for Fee, otherwise () → – | Inner, explicit fee, retained default or submission with ledger traps |
| `InnerField InnerElement` | constant U,F or constant U,F,U respectively → field type | Inner read with result and index checks |
| `ScratchPut` | constant U,W → – | Local write |
| `ScratchGet GroupScratch` | [W](constant U) or [W](U,constant U) respectively → W | Read, kind and earlier transaction checks as applicable |
| `ScratchRaw GroupScratchRaw` | constant U or U,constant U respectively → C | Read, earlier transaction checks as applicable |

## Diagnostics

Use the following primary identifiers. Stop at the first failing stage. In a stage report independent errors in the specification's sort order, suppressing consequences of invalid inputs. Use the specific subsystem identifier in preference to a general one.

| Stage | Identifier and meaning |
|---|---|
| Input and syntax | E_INPUT unreadable or invalid unit, imported package or embedded program, E_PARSE Go parse failure, E_SYNTAX excluded AST form, E_DIRECTIVE malformed or misplaced directive |
| Resolution | E_NAME missing, reserved or conflicting name, E_CYCLE circular dependency of values, functions, packages or embedded programs |
| Interface | E_ROUTE entry or selector conflict, E_ABI invalid wire type or binding, E_SCHEMA invalid reservation, key collision or unavailable inference |
| Body | E_TYPE operand or result mismatch, E_FLOW control or return error or an unused variable, E_INNER builder error, E_CLEAR forbidden clear effect, E_READONLY forbidden readonly effect |
| Backend | E_TARGET capability that the [program version](BUILD.md#targets) or the kind of program lacks, E_STACK stack or scratch verification, E_LAYOUT encoding or branch failure, E_SIZE page overrun, E_VERIFY independent check failure |
| Publication | E_OUTPUT invalid destination or publication failure |

A diagnostic about the whole unit uses its first byte. Attach expression diagnostics to the offending operand or call, conflicting declarations to the later declaration and missing returns to the closing brace. Lines and byte columns are one-based. Runtime failures belong to the separate simulation outcome model.
