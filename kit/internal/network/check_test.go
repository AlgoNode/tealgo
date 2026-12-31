package network

import (
	"net"
	"strings"
	"testing"

	"github.com/algorand/go-algorand-sdk/v2/types"
)

func TestNear(t *testing.T) {
	for address, want := range map[string]bool{
		"http://localhost:4001": true, "http://127.0.0.1": true, "http://127.8.8.8:1": true, "http://[::1]:4001": true, "http://0.0.0.0:4001": true,
		"http://169.254.3.4": true, "http://[fd00::1]": true, "http://[fe80::1]": true,
		"http://algod:8080": true, "http://host": true, "http://node.localhost": true, "https://name-4001.app.github.dev": true, "http://no-such-name.invalid": true,
		"http://8.8.8.8": false, "http://[2001:db8::1]": false, "https://1.1.1.1": false, "http://[::ffff:8.8.8.8]": false,
	} {
		if err := near(t.Context(), address); (err == nil) != want {
			t.Errorf("%s: %v", address, err)
		}
	}
	// The borders of the private networks and of the one that providers share.
	for _, c := range []struct {
		ip   net.IP
		want bool
	}{
		{net.IPv4(9, 255, 255, 255), false}, {net.IPv4(10, 0, 0, 0), true}, {net.IPv4(10, 255, 255, 255), true}, {net.IPv4(11, 0, 0, 0), false},
		{net.IPv4(172, 15, 255, 255), false}, {net.IPv4(172, 16, 0, 0), true}, {net.IPv4(172, 31, 255, 255), true}, {net.IPv4(172, 32, 0, 0), false},
		{net.IPv4(192, 167, 255, 255), false}, {net.IPv4(192, 168, 0, 0), true}, {net.IPv4(192, 168, 255, 255), true}, {net.IPv4(192, 169, 0, 0), false},
		{net.IPv4(100, 63, 255, 255), false}, {net.IPv4(100, 64, 0, 0), true}, {net.IPv4(100, 127, 255, 255), true}, {net.IPv4(100, 128, 0, 0), false},
	} {
		if err := near(t.Context(), "http://"+c.ip.String()+":4001"); (err == nil) != c.want {
			t.Errorf("%s: %v", c.ip, err)
		}
	}
}

func TestCheck(t *testing.T) {
	n := &Network{Name: "mine", Genesis: types.Digest{1}}
	tx := func(genesis byte, fee uint64) types.Transaction {
		return types.Transaction{Header: types.Header{GenesisHash: types.Digest{genesis}, Fee: types.MicroAlgos(fee)}}
	}
	for _, c := range []struct {
		all  []types.Transaction
		want string
	}{
		{[]types.Transaction{tx(1, MaxFee), tx(1, 0)}, ""}, {[]types.Transaction{tx(1, 0), tx(1, MaxFee+1)}, "the network is busy"},
		{[]types.Transaction{tx(1, 0), tx(2, 0)}, "another network"}, {[]types.Transaction{tx(0, 0)}, "another network"},
	} {
		if err := n.Check(MaxFee, c.all...); (err == nil) != (c.want == "") || err != nil && !strings.Contains(err.Error(), c.want) {
			t.Error(c.all, err)
		}
	}
}
