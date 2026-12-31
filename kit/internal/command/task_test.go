package command

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/algorand/go-algorand-sdk/v2/client/v2/algod"
	"github.com/algorand/go-algorand-sdk/v2/types"

	"github.com/AlgoNode/tealgo/kit/internal/network"
)

// TestAssetDecimals has a node whose asset would need a line of 4 GB for each
// amount.
func TestAssetDecimals(t *testing.T) {
	for decimals, want := range map[int]bool{19: true, 20: false, 4_294_967_295: false} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, `{"index":9,"params":{"creator":%q,"decimals":%d,"total":1}}`, types.ZeroAddress, decimals)
		}))
		client, err := algod.MakeClient(server.URL, "")
		if err != nil {
			t.Fatal(err)
		}
		d := &desk{net: &network.Network{Algod: client}, assets: map[uint64]*asset{}}
		if _, err := d.asset(t.Context(), 9); (err == nil) != want || err != nil && !strings.Contains(err.Error(), "the ledger takes 19 at most") {
			t.Errorf("%d: %v", decimals, err)
		}
		server.Close()
	}
}
