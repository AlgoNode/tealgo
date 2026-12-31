//tealgo:package
package owner

// OwnerMoved tells who is in control now.
type OwnerMoved struct {
	Old address
	New address
}

func moved(old, to address) { Emit(OwnerMoved{Old: old, New: to}) }
