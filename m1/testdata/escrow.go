//tealgo:lsig
package escrow

// A contract account that pays a fixed receiver for the secret. After the
// deadline the owner takes back what is left.
const (
	receiver        = Address("OJSWGZLJOZSXEIDPMYQHI2DFEBSXGY3SN53WKZBAOBQXS3LFNZ2DY4HED4")
	owner           = Address("N53W4ZLSEB2GQYLUEBWWC6JAMNWG643FEB2GQZJAMFRWG33VNZ2LHV3DHU")
	lock     bytes  = "\x41\xef\x4b\xb0\xb2\x36\x61\xe6\x63\x01\xaa\xc3\x60\x66\x91\x2d\xac\x03\x78\x27\xb4\xae\x63\xa7\xb1\x16\x5a\x5a\xa9\x3e\xd4\xeb"
	deadline uint64 = 5
)

//tealgo:sign pay
func Approve(secret bytes) bool {
	safe()
	if txn.FirstValid > deadline {
		return txn.CloseRemainderTo == owner && txn.Amount == 0
	}
	Assert(Hash(sha256, secret) == lock, "secret")
	return txn.Receiver == receiver && txn.Amount <= 500_000 && txn.CloseRemainderTo == Zero()
}

func safe() {
	Assert(txn.RekeyTo == Zero(), "rekey")
	Assert(txn.Fee <= 1000, "fee")
}
