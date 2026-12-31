package ipfs

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/algorand/go-algorand-sdk/v2/types"
	"github.com/ipfs/go-cid"
)

// These CIDs are of kubo: ipfs add --cid-version=1 for the text hello and a
// line feed, and the example of ARC-19 with its reserve address.
const (
	hello       = "bafkreicysg23kiwv34eg2d7qweipxwosdo2py4ldv42nbauguluen5v6am"
	arc19       = "QmQZyq4b89RfaUw8GESPd2re4hJqB8bnm4kVHNtyQrHnnK"
	arc19Holder = "EEQYWGGBHRDAMTEVDPVOSDVX3HJQIG6K6IVNR3RXHYOHV64ZWAEISS4CTI"
)

func TestTemplate(t *testing.T) {
	for text, want := range map[string]string{
		arc19: "template-ipfs://{ipfscid:0:dag-pb:reserve:sha2-256}",
		hello: "template-ipfs://{ipfscid:1:raw:reserve:sha2-256}",
		"bafybeib7pcuusxw7atqqc4apxvkezssdjbqkkhymjpo5x7bsj5sytn2ph4": "template-ipfs://{ipfscid:1:dag-pb:reserve:sha2-256}",
	} {
		if got, err := Template(cid.MustParse(text)); got != want || err != nil {
			t.Errorf("%s: %s %v", text, got, err)
		}
	}
	if a, err := Digest(cid.MustParse(arc19)); err != nil || a.String() != arc19Holder {
		t.Error(a, err)
	}
	if a, err := Digest(cid.MustParse(hello)); err != nil || a != types.Address(sha256.Sum256([]byte("hello\n"))) {
		t.Error(a, err)
	}
	dagJSON, _ := cid.V1Builder{Codec: cid.DagJSON, MhType: 0x12}.Sum([]byte("{}"))
	if _, err := Template(dagJSON); err == nil {
		t.Error("a codec that ARC-19 does not name")
	}
	sha512, _ := cid.V1Builder{Codec: cid.Raw, MhType: 0x13}.Sum([]byte("x"))
	if _, err := Digest(sha512); err == nil {
		t.Error("a hash of 64 bytes")
	}
}

func text(s string) File {
	return File{"name of it", func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(s)), nil }, int64(len(s))}
}

func TestUpload(t *testing.T) {
	status, answer, calls := 200, "", 0
	body := "hello\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/v3/files" || r.Header.Get("Authorization") != "Bearer JWT" || r.UserAgent() != "tealgokit" {
			t.Errorf("%s %s %q", r.Method, r.URL, r.UserAgent())
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			w.WriteHeader(400)
			return
		}
		if got := fmt.Sprint(r.MultipartForm.Value); got != "map[cid_version:[v1] name:[name of it] network:[public]]" {
			t.Error(got)
		}
		f, _ := r.MultipartForm.File["file"][0].Open()
		if data, _ := io.ReadAll(f); string(data) != body {
			t.Errorf("%.20q", data)
		}
		if status == 302 {
			w.Header().Set("Location", "/elsewhere")
		}
		w.WriteHeader(status)
		io.WriteString(w, answer)
	}))
	defer server.Close()
	defer func(old string) { API = old }(API)
	API = server.URL
	data := func(c string) string { return `{"data":{"cid":"` + c + `","size":6}}` }

	answer = data(hello)
	s, err := Upload(t.Context(), "JWT", text("hello\n"))
	if err != nil || s.CID.String() != hello || !s.Checked || s.Digest != sha256.Sum256([]byte("hello\n")) {
		t.Error(s, err)
	}
	answer = data("bafybeib7pcuusxw7atqqc4apxvkezssdjbqkkhymjpo5x7bsj5sytn2ph4")
	if s, err := Upload(t.Context(), "JWT", text("hello\n")); err == nil || !strings.Contains(err.Error(), "which cannot be the CID of this file") {
		t.Error("a small file is no tree of blocks", s, err)
	}
	for size, want := range map[int]bool{256 << 10: false, 256<<10 + 1: true} {
		body = strings.Repeat("a", size)
		if s, err := Upload(t.Context(), "JWT", text(body)); (err == nil) != want || s.Checked {
			t.Error("a tree of blocks cannot be compared", size, s.CID, err)
		}
	}
	body = "hello\n"
	other, _ := cid.V1Builder{Codec: cid.Raw, MhType: 0x12}.Sum([]byte("other"))
	for _, c := range []struct {
		status       int
		answer, want string
	}{
		{200, data(other.String()), "CID of another file"}, {200, data("nope"), "wrong CID"}, {200, data(""), "wrong CID"}, {200, "<html>", "something else"},
		{401, "{}", "does not accept the JWT"}, {403, "{}", "does not accept the JWT"}, {500, "secret JWT", "500"}, {302, "", "302"},
	} {
		status, answer = c.status, c.answer
		_, err := Upload(t.Context(), "JWT", text("hello\n"))
		if err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "secret") {
			t.Errorf("%d %s: %v", c.status, c.answer, err)
		}
	}
	calls = 0
	if _, err := Upload(t.Context(), "JWT", File{Name: "big", Size: MaxSize + 1}); !errors.Is(err, ErrSize) || calls != 0 {
		t.Error(err, calls)
	}
	grown := text("hello\n")
	grown.Size--
	if _, err := Upload(t.Context(), "JWT", grown); err == nil || !strings.Contains(err.Error(), "changed during the upload") {
		t.Error(err)
	}
}

func TestLocal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.png")
	if err := os.WriteFile(path, bytes.Repeat([]byte("a"), 10), 0o644); err != nil {
		t.Fatal(err)
	}
	if f, err := Local(path); err != nil || f.Name != "a.png" || f.Size != 10 {
		t.Error(f, err)
	}
	if err := os.Truncate(path, MaxSize+1); err != nil {
		t.Fatal(err)
	}
	if _, err := Local(path); !errors.Is(err, ErrSize) {
		t.Error(err)
	}
}
