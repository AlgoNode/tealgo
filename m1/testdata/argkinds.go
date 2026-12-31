//tealgo:lsig
package argkinds

type order struct {
	id   uint16
	note string
	on   bool
}

// Accepts the arguments only if the note of the transaction repeats their
// decoded values. The last argument is never used.
//
//tealgo:sign any allow=rekey,close,asset-close,fee
func Approve(n uint64, on bool, who address, text string, list []uint16, o order, data, spare bytes) bool {
	flags := 0
	if on {
		flags = 1
	}
	if o.on {
		flags += 2
	}
	sum := 0
	for i := 0; i < 3; i++ {
		if i < len(list) {
			sum += Btoi(Encode(list[i]))
		}
	}
	return txn.Note == Itob(n)+Itob(flags)+AddressBytes(who)+StringBytes(text)+Itob(sum)+StringBytes(o.note)+Encode(o.id)+data
}
