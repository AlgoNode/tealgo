package ipfs

import (
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/ipfs/go-cid"
)

func TestDescribe(t *testing.T) {
	image := Stored{CID: cid.MustParse(hello), Digest: sha256.Sum256([]byte("hello\n"))}
	// The hash is that of openssl dgst -sha256 -binary | base64
	const part = `"image":"ipfs://` + hello + `","image_integrity":"sha256-WJG1tSLV3whtD/CxEPvZ0hu0/HFjrzTQgoai6Eb2vgM=","image_mimetype":"image/png"`
	m, err := Describe(nil, "A <b>", 2, image, "image/png")
	if want := `{"decimals":2,` + part + `,"name":"A <b>"}`; err != nil || string(m.JSON) != want || m.Hash != sha256.Sum256(m.JSON) || m.Notes != nil {
		t.Errorf("%s %v, want %s", m.JSON, err, want)
	}
	m, err = Describe([]byte(`{"name":"Other","image":"x","properties":{"n":1.50,"b":"<"}}`), "A", 0, image, "image/png")
	if want := `{"decimals":0,` + part + `,"name":"Other","properties":{"n":1.50,"b":"<"}}`; err != nil || string(m.JSON) != want || len(m.Notes) != 2 {
		t.Errorf("%s %v %q", m.JSON, err, m.Notes)
	}
	for given, want := range map[string]string{
		`{"name":`: "no JSON object", `[]`: "no JSON object", `null`: "no JSON object", `{} {}`: "more than one", `{"name":1}`: "no text",
		`{"decimals":3}`: "3 decimals and the asset 0", `{"extra_metadata":"%"}`: "not in base64", `{"extra_metadata":1}`: "no text",
	} {
		if _, err := Describe([]byte(given), "A", 0, image, "image/png"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", given, err)
		}
	}
}

// TestExtra compares the hash of a file with extra metadata to a value that
// openssl made: sha512-256 of arc0003/am, the inner hash and the data.
const extraHash = "wQ2AdVuP50EwPjNHtl9XCVtjr+mLeS219yuqq+HMzTU="

func TestExtra(t *testing.T) {
	image := Stored{CID: cid.MustParse(hello)}
	m, err := Describe([]byte(`{"extra_metadata":"AQI="}`), "A", 0, image, "image/png")
	if err != nil {
		t.Fatal(err)
	}
	if got := base64.StdEncoding.EncodeToString(m.Hash[:]); got != extraHash {
		t.Errorf("%s for %s", got, m.JSON)
	}
	if m, err = Describe([]byte(`{"extra_metadata":""}`), "A", 0, image, "image/png"); err != nil || m.Hash == sha256.Sum256(m.JSON) {
		t.Error("empty extra metadata has the other hash too", err)
	}
}

func TestWhole(t *testing.T) {
	for _, c := range []struct {
		total    uint64
		decimals uint32
		want     bool
	}{{1, 0, true}, {10, 1, true}, {100, 2, true}, {1e19, 19, true}, {0, 0, false}, {10, 0, false}, {1, 1, false}, {20, 1, false}, {101, 2, false}} {
		if Whole(c.total, c.decimals) != c.want {
			t.Error(c)
		}
	}
}
