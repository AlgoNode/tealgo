# Usage: awk -f m1/setters.awk compiler/avm/v14.tsv > setters.go
# Writes a contract that sets every inner transaction field in the pinned
# table from a record and reads any field of the result.
# m1/inner_test.go checks the list against the node.
BEGIN {
	FS = "\t"
	count = split("pay axfer afrz acfg keyreg appl", kinds, " ")
	# Zero is refused or means something else, so at most one of these is set.
	split("RekeyTo CloseRemainderTo AssetSender AssetCloseTo ConfigAsset ApplicationID", names, " ")
	for (i in names) optional[names[i]] = 1
	view["uint64"] = "Itob"; view["bool"] = "flag"; view["address"] = "AddressBytes"
}
function kindOf(name) {
	if (name ~ /^(Sender|Note|RekeyTo)$/) return "all"
	if (name ~ /^(Receiver|Amount|CloseRemainderTo)$/) return "pay"
	if (name ~ /^(XferAsset|Asset(Amount|Sender|Receiver|CloseTo))$/) return "axfer"
	if (name ~ /^Freeze/) return "afrz"
	if (name ~ /^ConfigAsset/) return "acfg"
	if (name ~ /^(Vote|SelectionPK|StateProofPK|Nonparticipation)/) return "keyreg"
	return "appl"
}
function add(kind, name, type) {
	record[kind] = record[kind] "\t" name " " (name in array ? "[]" : "") type "\n"
	if (name in optional)
		options[kind] = options[kind] "\t\tcase " code[name] ":\n\t\t\tInnerSet(" name ", v." name ")\n"
	else if (name in array)
		steps[kind] = steps[kind] "\t\tfor i := range 4 {\n\t\t\tif i < Len(v." name ") {\n\t\t\t\tInnerAppend(" name ", v." name "[i])\n\t\t\t}\n\t\t}\n"
	else
		steps[kind] = steps[kind] "\t\tInnerSet(" name ", v." name ")\n"
}
$1 == "field" && $2 == "itxna" { array[$3] = 1 }
$1 == "field" && $2 == "itxn_field" && $3 !~ /^(Type|TypeEnum|Fee)$/ { settable[++n] = $3; code[$3] = $4; types[$3] = $5 }
$1 == "field" && ($2 == "gitxn" || $2 == "gitxna") {
	call = $2 == "gitxn" ? "InnerField(0, " $3 ")" : "InnerElement(0, " $3 ", index)"
	reads = reads "\tcase " $4 ":\n\t\tLog(" view[$5] "(" call "))\n"
}
END {
	print "//tealgo:app extra=2\npackage setters\n"
	print "//tealgo:bare create NoOp\n//tealgo:bare call NoOp\nfunc Start() {}\n"
	print "func flag(on bool) bytes {\n\tif on {\n\t\treturn \"t\"\n\t}\n\treturn \"f\"\n}"
	for (i = 1; i <= n; i++) {
		name = settable[i]; kind = kindOf(name)
		type = types[name] ~ /^\[/ ? "bytes" : types[name]
		for (k = 1; k <= count; k++) if (kind == "all" || kind == kinds[k]) add(kinds[k], name, type)
	}
	for (k = 1; k <= count; k++) {
		kind = kinds[k]
		print "\ntype Member_" kind " struct {\n" record[kind] "}"
		arms = arms "\tcase \"" kind "\":\n\t\tv := Decode[Member_" kind "](raw)\n\t\tInnerBegin(" kind ")\n" steps[kind] "\t\tInnerFee(fee)\n\t\tswitch option {\n" options[kind] "\t\tdefault:\n\t\t}\n"
	}
	print "\n//tealgo:method\nfunc One(kind bytes, raw bytes, option uint64, fee uint64, field uint64, index uint64) {"
	print "\tswitch kind {\n" arms "\tdefault:\n\t\tReject()\n\t}\n\tInnerSubmit()"
	print "\tswitch field {\n" reads "\tdefault:\n\t}\n}\n"
	print "//tealgo:clear\nfunc Clear() bool { return true }"
}
