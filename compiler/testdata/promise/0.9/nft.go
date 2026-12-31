// Package nft has the methods and events of the standards for tokens in a
// contract, with one token. Only the interface is of interest here.
//
//tealgo:app global=0,2 extra=2
//tealgo:implements arc72-metadata,arc72-transfers,arc72-enumeration
package nft

type arc72_Transfer struct {
	From    address
	To      address
	TokenId uint256
}

type arc72_Approval struct {
	Owner    address
	Approved address
	TokenId  uint256
}

type arc72_ApprovalForAll struct {
	Owner    address
	Operator address
	Approved bool
}

var owner = Global[address]("o")
var approved = Global[address]("a")
var operators = BoxMap[[32]byte, bool]("p")

//tealgo:bare create NoOp
func Create() { owner = txn.Sender }

func pair(who, operator address) [32]byte {
	return Decode[[32]byte](Hash(sha256, AddressBytes(who)+AddressBytes(operator)))
}

func only(id uint256) { Assert(id == 1, "one token") }

//tealgo:readonly
func Arc72_ownerOf(tokenId uint256) address {
	if tokenId == 1 {
		return owner
	}
	return Zero()
}

//tealgo:method
func Arc72_transferFrom(from, to address, tokenId uint256) {
	only(tokenId)
	Assert(from == owner && (txn.Sender == from || txn.Sender == approved.GetOr(Zero())), "not allowed")
	owner = to
	approved.Delete()
	Emit(arc72_Transfer{From: from, To: to, TokenId: tokenId})
}

//tealgo:readonly
func Arc72_tokenURI(tokenId uint256) [256]byte {
	text := bytes("https://example.org/1")
	return Decode[[256]byte](text + ZeroBytes(256-len(text)))
}

//tealgo:method
func Arc72_approve(to address, tokenId uint256) {
	only(tokenId)
	Assert(txn.Sender == owner, "not the owner")
	approved = to
	Emit(arc72_Approval{Owner: txn.Sender, Approved: to, TokenId: tokenId})
}

//tealgo:method
func Arc72_setApprovalForAll(operator address, on bool) {
	operators[pair(txn.Sender, operator)] = on
	Emit(arc72_ApprovalForAll{Owner: txn.Sender, Operator: operator, Approved: on})
}

//tealgo:readonly
func Arc72_getApproved(tokenId uint256) address { return approved.GetOr(Zero()) }

//tealgo:readonly
func Arc72_isApprovedForAll(who, operator address) bool {
	return operators.GetOr(pair(who, operator), false)
}

//tealgo:readonly
func Arc72_balanceOf(who address) uint256 {
	if who == owner {
		return 1
	}
	return 0
}

//tealgo:readonly
func Arc72_totalSupply() uint256 { return 1 }

//tealgo:readonly
func Arc72_tokenByIndex(index uint256) uint256 {
	Assert(index == 0, "one token")
	return 1
}

//tealgo:readonly
func SupportsInterface(id [4]byte) bool {
	return id[:] == InterfaceID("arc73") || id[:] == InterfaceID("arc72") || id[:] == InterfaceID("arc72-enumeration")
}

//tealgo:clear
func Clear() bool { return true }
