// Package ipfs uploads files to IPFS through Pinata and checks what comes back.
package ipfs

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/algorand/go-algorand-sdk/v2/types"
	"github.com/ipfs/go-cid"
	"github.com/multiformats/go-multihash"
)

// API is the address for uploads of Pinata. A test sets another one.
var API = "https://uploads.pinata.cloud"

// MaxSize is the size of the largest file, as in AlgoKit.
const MaxSize = 100_000_000

// block is the size of the largest file that is always a single block.
const block = 256 << 10

// Unchecked is the warning for a CID that nobody compared.
const Unchecked = "Warning: %s is the CID of a tree of blocks, so nobody compared it to the file. Compare what a gateway sends for it before you rely on it"

var (
	ErrSize  = errors.New("the file is larger than 100 MB")
	ErrToken = errors.New("Pinata does not accept the JWT")
)

// File is something to upload.
type File struct {
	Name string // in the list of Pinata
	Open func() (io.ReadCloser, error)
	Size int64
}

// Local is a file of this machine.
func Local(path string) (File, error) {
	info, err := os.Stat(path)
	if err != nil {
		return File{}, err
	}
	if info.Size() > MaxSize {
		return File{}, ErrSize
	}
	return File{filepath.Base(path), func() (io.ReadCloser, error) { return os.Open(path) }, info.Size()}, nil
}

// Stored is a file that everybody can get.
type Stored struct {
	CID    cid.Cid
	Digest [sha256.Size]byte // of the file
	// Checked reports that the CID is that of the file. Only one of a single
	// block can be compared: a larger file has a tree of blocks.
	Checked bool
}

// Upload makes a file public.
func Upload(ctx context.Context, token string, f File) (s Stored, err error) {
	if f.Size > MaxSize {
		return s, ErrSize
	}
	ctx, stop := context.WithTimeout(ctx, 10*time.Minute)
	defer stop()
	in, err := f.Open()
	if err != nil {
		return s, err
	}
	defer in.Close()
	digest := sha256.New()
	body, pipe := io.Pipe()
	form := multipart.NewWriter(pipe)
	go func() { pipe.CloseWithError(write(form, f, in, digest)) }()
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, API+"/v3/files", body)
	if err != nil {
		return s, err
	}
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("Content-Type", form.FormDataContentType())
	r.Header.Set("User-Agent", "tealgokit")
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	answer, err := client.Do(r)
	if err != nil {
		return s, fmt.Errorf("no answer from Pinata: %w", err)
	}
	defer answer.Body.Close()
	text, err := io.ReadAll(io.LimitReader(answer.Body, 1<<20))
	switch {
	case err != nil:
		return s, err
	case answer.StatusCode == http.StatusUnauthorized || answer.StatusCode == http.StatusForbidden:
		return s, ErrToken
	case answer.StatusCode/100 != 2:
		return s, fmt.Errorf("Pinata answers with %s", answer.Status)
	}
	var got struct{ Data struct{ CID string } }
	if err := json.Unmarshal(text, &got); err != nil {
		return s, errors.New("Pinata answers with something else than the CID of the file")
	}
	if s.CID, err = cid.Decode(got.Data.CID); err != nil {
		return s, fmt.Errorf("Pinata answers with a wrong CID: %w", err)
	}
	digest.Sum(s.Digest[:0])
	own, err := cid.V1Builder{Codec: cid.Raw, MhType: multihash.SHA2_256}.Sum(nil)
	if err != nil {
		return s, err
	}
	if s.CID.Prefix() == own.Prefix() {
		if of, err := Digest(s.CID); err != nil || of != types.Address(s.Digest) {
			return s, errors.New("Pinata answers with the CID of another file")
		}
		s.Checked = true
	} else if f.Size <= block {
		return s, fmt.Errorf("Pinata answers with %s, which cannot be the CID of this file: a file up to 256 KiB is a single block", s.CID)
	}
	return s, nil
}

func write(form *multipart.Writer, f File, in io.Reader, digest hash.Hash) error {
	for _, field := range [][2]string{{"network", "public"}, {"name", f.Name}, {"cid_version", "v1"}} {
		if err := form.WriteField(field[0], field[1]); err != nil {
			return err
		}
	}
	part, err := form.CreateFormFile("file", f.Name)
	if err != nil {
		return err
	}
	n, err := io.Copy(io.MultiWriter(part, digest), in)
	if err == nil && n != f.Size {
		err = errors.New("the file changed during the upload")
	}
	return errors.Join(err, form.Close())
}

// Digest is the hash in a CID. ARC-19 stores it as the reserve address.
func Digest(c cid.Cid) (a types.Address, err error) {
	h, err := multihash.Decode(c.Hash())
	if err != nil || h.Code != multihash.SHA2_256 || len(h.Digest) != len(a) {
		return a, fmt.Errorf("%s has no SHA-256 hash", c)
	}
	copy(a[:], h.Digest)
	return a, nil
}

// Template is the URL of ARC-19 for a CID whose hash is the reserve address.
func Template(c cid.Cid) (string, error) {
	codec, ok := map[uint64]string{cid.Raw: "raw", cid.DagProtobuf: "dag-pb"}[c.Type()]
	if !ok {
		return "", fmt.Errorf("ARC-19 has no name for the kind of %s", c)
	}
	return fmt.Sprintf("template-ipfs://{ipfscid:%d:%s:reserve:sha2-256}", c.Version(), codec), nil
}
