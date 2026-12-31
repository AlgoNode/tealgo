package front

import "strings"

// builtinIndex holds every name of docs/INTRINSICS.md.
var builtinIndex = func() map[string]bool {
	index := map[string]bool{}
	for _, name := range strings.Fields(`
	Account AccountParam AccountParamRaw AddWide AddWrap AddressBytes AppParam AppParamRaw AppParamSet
	Address ApplicationID AsAddress AsString Assert AssetID AssetParam AssetParamRaw Balance Base64Decode Big
	BigAdd BigBytes BigDiv BigEq BigLE BigLT BigMod BigMul BigSqrt BigSub BitLen Block BoxCreate BoxDelete
	BoxExtract BoxGet BoxLen BoxPut BoxReplace BoxResize BoxSplice Btoi ByteAt BytesAnd BytesNot BytesOr
	BytesXor CellBytes CellUint Contains CreatedID CurveAdd CurveMapTo CurveMultiScalarMul CurvePairingCheck
	CurveScalarMul CurveSubgroupCheck Decode DecodeLog DecompressECDSA DivModWide DivWide Emit Encode
	EnsureBudget Extract ExtractUint16 ExtractUint32 ExtractUint64 FromBase32 FromBase64 FromHex FromScaled
	GDelete GExists GGetOr GLookup GMust GPut GRaw GetBit Group GroupScratch GroupScratchRaw HasPrefix
	HasSuffix Hash Holding HoldingRaw InnerAppend InnerBegin InnerDefaultFee InnerElement InnerFee InnerField
	InnerNext InnerSet InnerSubmit InterfaceID Itob JSONObject JSONString JSONUint64 Join LDelete LExists
	LGetOr LLookup LMust LPut LRaw Later Legacy LegacyAdd LegacyBytes LegacyDiv LegacyEq LegacyLE LegacyLT
	LegacyMod LegacyMul LegacySqrt LegacySub Len Log Magnitude MiMC MinBalance ModExp MulDiv MulWide MulWrap
	Narrow OnlineStake OptedIn OtherBoxCreate OtherBoxDelete OtherBoxExtract OtherBoxGet OtherBoxLen
	OtherBoxPut OtherBoxReplace OtherBoxResize OtherBoxSplice OtherGlobal OtherGlobalRaw OtherLocal
	OtherLocalRaw Pop Poseidon2 Pow PowWide RawBytes RawResult RecoverECDSA Reject Replace Scaled ScratchGet
	ScratchPut ScratchRaw Selector SetBit SetByte SizeOf Sqrt StringBytes SubWrap Template Trap ValidUTF8 VerifyECDSA
	VerifyEd25519 VerifyEd25519Bare VerifyFalcon VerifyMLDSA VerifyRSA1024 VerifyRSA2048 VerifyRSA4096
	VerifyRSA512 VerifyVRF VoterParam Zero ZeroBytes append delete len max min panic`) {
		index[name] = true
	}
	return index
}()

// Members maps the calls of avm, itxn and errors to names of the index. It is nil
// for a name that is no such space, and empty for one with fields. Every name is a
// member of avm. Those of errors declare a name and are in no index.
func Members(space string) map[string]string {
	all := map[string]string{}
	switch space {
	case "errors":
		return map[string]string{"New": "New", "Logged": "Logged"}
	case "avm":
		for name := range builtinIndex {
			all[name] = name
		}
	case "itxn", "txn", "global", "app":
	default:
		return nil
	}
	return all
}
