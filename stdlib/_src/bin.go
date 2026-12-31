//tealgo:package
package bin

// ExtractUint functions read big-endian unsigned words at a byte offset.
func ExtractUint16(data bytes, at uint64) uint64 { return avm.ExtractUint16(data, at) }
func ExtractUint32(data bytes, at uint64) uint64 { return avm.ExtractUint32(data, at) }
func ExtractUint64(data bytes, at uint64) uint64 { return avm.ExtractUint64(data, at) }

// Padding to a smaller width traps.
func PadLeft(data bytes, width uint64) bytes  { return ZeroBytes(width-len(data)) + data }
func PadRight(data bytes, width uint64) bytes { return data + ZeroBytes(width-len(data)) }
