package tealtest_test

import (
	"bytes"
	"crypto/mldsa"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/tealtest"
	"github.com/algorand/go-algorand-sdk/v2/types"
)

// TestMLDSA signs with the standard library of Go and verifies in a contract.
func TestMLDSA(t *testing.T) {
	node := tealtest.Start(t)
	contract := tealtest.Build(t, "testdata/mldsa.go", nil)
	for method, params := range map[string]mldsa.Parameters{"verify44": mldsa.MLDSA44(), "verify65": mldsa.MLDSA65()} {
		user := node.Account(t, 100_000_000)
		app := must[*tealtest.App](t)(node.Create(contract, user, ""))
		node.Pay(t, app.Address(), 10_000_000)
		// Each reference allows to read and write 2,048 bytes.
		s := sender{t: t, app: app, boxes: []types.AppBoxReference{{Name: []byte("sig")}, {Name: []byte("key")}, {}, {}, {}, {}}}
		put := func(name string, value []byte) {
			t.Helper()
			s.call(user, 1000, "room", []byte(name), len(value))
			for at := 0; at < len(value); at += 900 {
				s.call(user, 1000, "put", []byte(name), at, value[at:min(at+900, len(value))])
			}
		}
		// The seed is fixed, so a failure can be repeated.
		secret := must[*mldsa.PrivateKey](t)(mldsa.NewPrivateKey(params, bytes.Repeat([]byte{7}, mldsa.PrivateKeySize)))
		other := must[*mldsa.PrivateKey](t)(mldsa.NewPrivateKey(params, bytes.Repeat([]byte{8}, mldsa.PrivateKeySize)))
		key := secret.PublicKey().Bytes()
		check := func(what, want string, data, context []byte) {
			t.Helper()
			got, err := s.try(user, 20_000, method, data, context)
			switch want {
			case "true", "false":
				if err != nil || got != (want == "true") {
					t.Errorf("%s, %s: %v, want %s: %v", method, what, got, want, err)
				}
			default:
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Errorf("%s, %s: want %q, got %v", method, what, want, err)
				}
			}
		}
		data := bytes.Repeat([]byte("message"), 100)
		put("key", key)
		for _, context := range []string{"", "app", strings.Repeat("c", 255)} {
			sig := must[[]byte](t)(secret.Sign(nil, data, &mldsa.Options{Context: context}))
			put("sig", sig)
			check("right", "true", data, []byte(context))
			check("other data", "false", data[1:], []byte(context))
			check("other context", "false", data, []byte("other"))
		}
		check("long context", "context too long", data, make([]byte, 256))
		sig := must[[]byte](t)(secret.Sign(nil, data, &mldsa.Options{}))
		sig[40] ^= 1
		put("sig", sig)
		check("changed signature", "false", data, nil)
		sig[40] ^= 1
		put("sig", sig[1:])
		check("short signature", "invalid signature size", data, nil)
		put("sig", sig)
		check("right again", "true", data, nil)
		put("key", other.PublicKey().Bytes())
		check("other key", "false", data, nil)
		put("key", key[1:])
		check("short key", "invalid public key size", data, nil)
	}
}
