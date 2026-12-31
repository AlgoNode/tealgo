// A signature for every type of transaction. It reads arguments of each kind
// and compares them with the note, so nobody else can choose them.
//
//tealgo:lsig
package sign_any

import "tealgo/tx"

type order struct {
	ID   uint16
	Note string
	On   bool
}

//tealgo:sign any allow=rekey,close,asset-close,fee
func Approve(n uint64, on bool, who address, text string, list []uint16, o order, data, spare bytes) bool {
	flags := 0
	if on && o.On {
		flags = 1
	}
	sum := 0
	for _, x := range list {
		sum += uint64(x)
	}
	Assert(tx.CloseRemainderTo() != who && tx.AssetCloseTo() != who, "nothing for who")
	said := Itob(n) + Itob(flags) + AddressBytes(who) + StringBytes(text) + Itob(sum) + bytes(o.Note) + Encode(o.ID) + data
	return txn.Note == Hash(sha256, said) && len(global.GenesisHash) == 32 && tx.Fee() <= 10_000
}
