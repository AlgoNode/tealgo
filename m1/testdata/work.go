//tealgo:lsig
package work

// Spends as much budget as the argument asks for.
//
//tealgo:sign pay allow=rekey,close,fee
func Approve(rounds uint8) bool {
	digest := ZeroBytes(64)
	for i := 0; i < 256; i++ {
		if i == Btoi(Encode(rounds)) {
			break
		}
		digest = Hash(sumhash512, digest)
	}
	return len(digest) > 0
}
