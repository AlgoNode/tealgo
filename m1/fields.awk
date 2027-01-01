# Usage: awk -f m1/fields.awk compiler/avm/v14.tsv > fields.go
# Writes a contract that reads every application field in the pinned table.
# m1/fields_test.go checks the list and the conversions against the node.
BEGIN {
	FS = "\t"
	split("gtxns gtxnsa global block asset_holding_get asset_params_get app_params_get acct_params_get voter_params_get", ops, " ")
	head["gtxns"] = "Scalar(f uint64, i uint64)"; read["gtxns"] = "Group(i).%s"
	head["gtxnsa"] = "Element(f uint64, i uint64, n uint64)"; read["gtxnsa"] = "Group(i).%s[n]"
	head["global"] = "Globals(f uint64)"; read["global"] = "global.%s"
	head["block"] = "Blocks(f uint64, round uint64)"; read["block"] = "Block(round, %s)"
	head["asset_holding_get"] = "Held(f uint64, who address, id uint64)"; read["asset_holding_get"] = "Holding(who, id, %s)"
	head["asset_params_get"] = "Asset_(f uint64, id uint64)"; read["asset_params_get"] = "AssetParam(id, %s)"
	head["app_params_get"] = "App_(f uint64, id uint64)"; read["app_params_get"] = "AppParam(id, %s)"
	head["acct_params_get"] = "Account_(f uint64, who address)"; read["acct_params_get"] = "AccountParam(who, %s)"
	head["voter_params_get"] = "Voter(f uint64, who address)"; read["voter_params_get"] = "VoterParam(who, %s)"
	# Clients call the two that read a holding by a name that is taken in the source.
	named["asset_holding_get"] = " name=holding"
	split("CurrentApplicationAddress app.Address CreatorAddress app.Creator CurrentApplicationID app.ID CallerApplicationID app.CallerID CallerApplicationAddress app.CallerAddress ZeroAddress Zero()", forms, " ")
	for (i = 1; i in forms; i += 2) own[forms[i]] = forms[i + 1]
	view["uint64"] = "Itob"; view["bool"] = "flag"; view["address"] = "AddressBytes"; view["[]byte"] = ""
	print "//tealgo:app extra=3\npackage fields\n"
	print "//tealgo:bare create NoOp\n//tealgo:bare call NoOp\nfunc Start() {}\n"
	print "func flag(on bool) bytes {\n\tif on {\n\t\treturn \"t\"\n\t}\n\treturn \"f\"\n}\n"
	print "func pair(v bytes, found bool) {\n\tLog(v)\n\tLog(flag(found))\n}\n"
	print "//tealgo:clear\nfunc Clear() bool { return true }"
}
$1 == "field" && ($2 in head) && $6 != 1 {
	kind = ($5 ~ /^\[/) ? "[]byte" : $5
	call = $2 == "global" && ($3 in own) ? own[$3] : sprintf(read[$2], $3)
	if ($2 !~ /_get$/) {
		rows[$2] = rows[$2] "\tcase " $4 ":\n\t\tLog(" view[kind] "(" call "))\n"
		next
	}
	rows[$2] = rows[$2] "\tcase " $4 ":\n\t\tv, ok := " call "\n\t\tpair(" view[kind] "(v), ok)\n"
	if ($2 == "voter_params_get") next
	sub(/\(/, "Raw(", call)
	raws[$2] = raws[$2] "\tcase " $4 ":\n\t\tc, ok := " call "\n\t\tif word {\n\t\t\tpair(Itob(CellUint(c)), ok)\n\t\t} else {\n\t\t\tpair(CellBytes(c), ok)\n\t\t}\n"
}
function method(called, sig, body) {
	print "\n//tealgo:readonly" called "\nfunc " sig " {\n\tswitch f {\n" body "\tdefault:\n\t\tTrap()\n\t}\n}"
}
END {
	for (i = 1; i in ops; i++) {
		op = ops[i]
		# gawk 5.2.1 can crash when a missing array element is passed to method.
		title = op in named ? named[op] : ""
		method(title, head[op], rows[op])
		if (op in raws) {
			sig = head[op]
			sub(/_?\(/, "Raw(word bool, ", sig)
			method(title ? title "Raw" : "", sig, raws[op])
		}
	}
}
