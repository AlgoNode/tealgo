package network

import (
	"encoding/base64"

	"github.com/algorand/go-algorand-sdk/v2/types"
)

// Named returns the public network with a genesis, or an empty text.
func Named(hash types.Digest) string {
	return genesis[base64.StdEncoding.EncodeToString(hash[:])]
}
