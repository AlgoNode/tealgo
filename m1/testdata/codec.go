// Package codec decodes Base64 and reads JSON objects.
//
//tealgo:app
package codec

//tealgo:bare create NoOp
//tealgo:bare call NoOp,OptIn
func Idle() {}

//tealgo:readonly
func Decode(standard bool, data bytes) bytes {
	if standard {
		return Base64Decode(StdEncoding, data)
	}
	return Base64Decode(URLEncoding, data)
}

//tealgo:readonly
func Text(source, key bytes) string { return JSONString(source, key) }

//tealgo:readonly
func Number(source, key bytes) uint64 { return JSONUint64(source, key) }

//tealgo:readonly
func Object(source, key bytes) bytes { return JSONObject(source, key) }

// Claim reads one entry of a token such as header.payload.signature and one
// of a nested object.
//
//tealgo:readonly
func Claim(payload bytes) (string, uint64) {
	claims := Base64Decode(URLEncoding, payload)
	return JSONString(claims, "sub"), JSONUint64(JSONObject(claims, "act"), "exp")
}

//tealgo:clear
func Clear() bool { return JSONUint64(Base64Decode(StdEncoding, "eyJhIjo3fQ=="), "a") == 7 }
