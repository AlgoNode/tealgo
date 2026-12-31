# TealGo 0.9 AVM instruction appendix

This is part of the [language specification](TealGo.md). Each of the 200 names in the pinned GA `data/transactions/logic/langspec_v14.json` appears in the table exactly once. A row identifies a legal implementation or explicitly excludes the operation. There is no opcode escape. Compiler-only instructions do not grant the source program additional control over stack, scratch, control flow or argument access. A lowering must preserve the specified evaluation and failure order. Resolve [qualified names and typed forms](INTRINSICS.md#name-resolution) before using this table. They inherit the same target restrictions.

## Additional intrinsics

Use the exact case-sensitive field, algorithm and curve tokens below as compile-time operands. All values follow GA v14 application mode including errors, stack size, cost and availability. Reject an unknown token, wrong mode or wrong static type. Runtime operand errors remain traps. GA's pinned `fields.go` defines each field's result with the types that [Fields](TealGo.md#fields) and the [built-in index](INTRINSICS.md) give.

- `global.F` reads an application-readable global field, including GenesisHash and PayoutsGoOnlineFee. `Block(round,F)` reads a block field at a uint64 round. Preserve GA's validity window and unavailable-block failures. `OnlineStake()` returns uint64. `VoterParam(addr,F)` takes an address and returns (value,found) with the pinned balance-round rules. `CreatedID(i)` takes an absolute uint64 group index and returns the created uint64 ID. Preserve gaids failures for invalid references.
- `AddWide(a,b)` and `PowWide(a,b)` take uint64 values and return the high and low uint64 words. `DivModWide(ah,al,bh,bl)` takes four uint64 words and returns four uint64 words, quotient then remainder, each high first. Zero divisor traps. `Pow(a,b)` and floor `Sqrt(a)` take and return uint64. Both powers trap on zero to the zeroth power or result overflow.
- `BitLen(x)` accepts uint64 or bytes and returns the unsigned bit length as uint64, zero for zero. `GetBit(x,i)` returns uint64. `SetBit(x,i,v)` returns an updated copy of the input type. For uint64 count from the least significant bit, for bytes from the most significant bit of the first byte. `SetByte(b,i,v)` returns new bytes. Indices and v are uint64. Trap outside the input range or for v above 1 or 255 respectively. `ZeroBytes(n)` takes a uint64 byte count. `BytesAnd(a,b)`, `BytesOr(a,b)` and `BytesXor(a,b)` left-pad the shorter bytes operand with zeros. `BytesNot(a)` complements each byte. All return bytes.
- `Hash(H,data)` takes bytes and returns bytes. H is the exact hash mnemonic listed below. `VerifyEd25519(data,sig,key)` and `VerifyEd25519Bare(data,sig,key)` return bool from bytes operands. Only the former uses the GA program-bound domain, so a change of program may invalidate a signature. `VerifyECDSA(C,digest,r,s,x,y)` returns bool, C is Secp256k1 or Secp256r1 and all value operands are bytes. Apply GA's length and verification rules without converting errors to false. Use the standard evaluator as the test oracle.
- `ModExp(base,exponent,modulus)` takes unsigned big-endian bytes and returns the minimal big-endian bytes of the power modulo the modulus, empty for zero. A zero modulus and zero to the zeroth power trap. The cost grows with all three lengths.
- `VerifyRSA512(H,data,sig,modulus)`, `VerifyRSA1024`, `VerifyRSA2048` and `VerifyRSA4096` verify an RSASSA-PKCS1-v1_5 signature (RFC 8017, section 8.2.2) and return bool. H is `sha256` or `sha512` and is applied to data. The public exponent is always 65537. Signature and modulus are raw unsigned big-endian bytes of exactly the named size, without DER. After evaluating the operands from left to right, trap if the signature length, the modulus length or the modulus's top bit is wrong. A signature not below the modulus, or any other mismatch, returns false. Compare the whole expected encoding, never parse the recovered one. `sha512` does not fit a 512-bit key and is rejected at compile time with E_TYPE. 512-bit keys can be factored cheaply and 1024-bit keys are deprecated. Both exist only for legacy data. The function does not judge the modulus otherwise, so the contract must fix or authorize the key.
- `BoxSplice(name,start,count,data)` takes bytes, uint64, uint64, bytes and returns nothing. Use box_splice on an existing current-app box with GA's fixed final length, truncation, zero filling and range checks. It is a box write for clear and readonly rules.

## Instruction disposition

| GA v14 mnemonics | Source or implementation role |
|---|---|
| `err assert return` | Trap, assertions, Reject and entry exits |
| `sha256 keccak256 sha512_256 sha3_256 sha512 sumhash512` | Hash |
| `ed25519verify ed25519verify_bare ecdsa_verify` | VerifyEd25519, VerifyEd25519Bare, VerifyECDSA |
| `bmodexp` | ModExp and the VerifyRSA family |
| `+ - / * % < > <= >= == != ! \| & ^ ~ shl shr` | Word arithmetic, comparison, equality, negation, bitwise operations and shifts |
| `&& \|\|` | Compiler only, already evaluated predicates when equivalent to short circuit |
| `len itob btoi concat` | Len, Itob, Btoi and bytes addition |
| `mulw addw divmodw divw sqrt exp expw` | MulWide, AddWide, DivModWide, DivWide, Sqrt, Pow and PowWide. MulDiv combines mulw and divw. |
| `bsqrt b+ b- b/ b* b< b> b<= b>= b== b!= b%` | Big and Legacy families, including equivalent reversed or negated comparisons after ordered evaluation and required guards |
| `bitlen getbit setbit getbyte setbyte b\| b& b^ b~ bzero` | BitLen, GetBit, SetBit, ByteAt, SetByte, byte logic and ZeroBytes |
| `substring substring3 extract extract3 extract_uint16 extract_uint32 extract_uint64 replace2 replace3` | Extract, Replace and compiler-generated array and ABI operations |
| `intcblock intc intc_0 intc_1 intc_2 intc_3 bytecblock bytec bytec_0 bytec_1 bytec_2 bytec_3 pushbytes pushint pushbytess pushints` | Compiler constants |
| `txn gtxn txna gtxna gtxns gtxnsa txnas gtxnas gtxnsas` | Current and group reads including Arg, Field, Element and transaction field selection |
| `global block online_stake voter_params_get gaid gaids` | Global and aliases, Block, OnlineStake, VoterParam and CreatedID |
| `load store gload gloads gloadss loads stores` | Explicit scratch, group scratch and compiler slots. Dynamic instruction forms do not relax source slot constraints. |
| `bnz bz b switch match` | Compiler control flow and dispatch |
| `bury popn dupn pop dup dup2 dig swap select cover uncover` | Compiler stack scheduling |
| `callsub retsub proto frame_dig frame_bury` | Compiler function and frame handling |
| `balance min_balance app_opted_in asset_holding_get asset_params_get app_params_get acct_params_get` | Balance, MinBalance, OptedIn, Holding, AssetParam, AppParam and AccountParam |
| `app_local_get app_local_get_ex app_global_get app_global_get_ex app_local_put app_global_put app_local_del app_global_del` | Explicit state primitives. Use plain get only when absence semantics agree. |
| `log` | Log and ABI returns |
| `itxn_begin itxn_field itxn_submit itxn itxna itxn_next gitxn gitxna itxnas gitxnas` | Inner builder, fees, submission and result reads |
| `box_create box_extract box_replace box_del box_len box_get box_put box_splice box_resize` | Current application box primitives |
| `arg arg_0 arg_1 arg_2 arg_3 args` | Unsupported signature-mode arguments |
| `base64_decode json_ref` | [Base64Decode, JSONString, JSONUint64 and JSONObject](TealGo.md#base64-and-json) |
| `app_params_set app_box_create app_box_extract app_box_replace app_box_del app_box_len app_box_get app_box_put app_box_splice app_box_resize` | [parameter mutation and boxes of other applications](TealGo.md#boxes-of-other-applications) |
| `ecdsa_pk_decompress ecdsa_pk_recover falcon_verify vrf_verify ec_add ec_scalar_mul ec_pairing_check ec_multi_scalar_mul ec_subgroup_check ec_map_to mimc poseidon2` | [RecoverECDSA, the Curve functions, VerifyVRF, VerifyFalcon, MiMC and Poseidon2](TealGo.md#curves-proofs-and-field-hashes) |
| `mldsa_verify` | [VerifyMLDSA](TealGo.md#curves-proofs-and-field-hashes) |

A port needing an excluded capability without a behavior-preserving equivalent remains blocked. Record the operation and smallest witness before proposing an extension. No approval follows from instruction presence alone.
