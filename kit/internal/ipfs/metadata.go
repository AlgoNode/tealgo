package ipfs

import (
	"bytes"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// Metadata is the JSON file of ARC-3 for an asset.
type Metadata struct {
	JSON []byte
	Hash [32]byte // for the asset
	// Notes say what the file of the user had otherwise.
	Notes []string
}

// Describe completes the file of the user, or makes one. The image is the one
// that was uploaded, with the hash in the form of ARC-3.
func Describe(given []byte, name string, decimals uint32, image Stored, mime string) (m Metadata, err error) {
	all := map[string]json.RawMessage{}
	if given != nil {
		d := json.NewDecoder(bytes.NewReader(given))
		if err := d.Decode(&all); err != nil || all == nil {
			return m, errors.New("the metadata is no JSON object")
		}
		if _, err := d.Token(); err != io.EOF {
			return m, errors.New("the metadata has more than one JSON object")
		}
	}
	if own, ok := all["name"]; ok {
		var text string
		if json.Unmarshal(own, &text) != nil {
			return m, errors.New("the name in the metadata is no text")
		}
		if text != name {
			m.Notes = append(m.Notes, fmt.Sprintf("The metadata names it %q, the asset is %q", text, name))
		}
	}
	if own, ok := all["decimals"]; ok && string(own) != fmt.Sprint(decimals) {
		return m, fmt.Errorf("the metadata has %s decimals and the asset %d. ARC-3 wants the same", own, decimals)
	}
	if own, ok := all["image"]; ok {
		m.Notes = append(m.Notes, fmt.Sprintf("The image %s in the metadata is replaced by the uploaded one", own))
	}
	file := map[string]any{"name": name}
	for key, value := range all {
		file[key] = value
	}
	file["decimals"] = decimals
	file["image"] = "ipfs://" + image.CID.String()
	file["image_integrity"] = "sha256-" + base64.StdEncoding.EncodeToString(image.Digest[:])
	file["image_mimetype"] = mime
	var out bytes.Buffer
	e := json.NewEncoder(&out)
	e.SetEscapeHTML(false)
	if err := e.Encode(file); err != nil {
		return m, err
	}
	m.JSON = bytes.TrimSpace(out.Bytes())
	m.Hash = sha256.Sum256(m.JSON)
	if extra, ok := all["extra_metadata"]; ok {
		var text string
		if json.Unmarshal(extra, &text) != nil {
			return m, errors.New("extra_metadata is no text")
		}
		data, err := base64.StdEncoding.DecodeString(text)
		if err != nil {
			return m, errors.New("extra_metadata is not in base64")
		}
		inner := sha512.Sum512_256(append([]byte("arc0003/amj"), m.JSON...))
		m.Hash = sha512.Sum512_256(append(append([]byte("arc0003/am"), inner[:]...), data...))
	}
	return m, nil
}

// Whole reports whether a supply is that of an NFT of ARC-3: one unit, or a
// power of ten with as many decimals.
func Whole(total uint64, decimals uint32) bool {
	return fmt.Sprint(total) == "1"+strings.Repeat("0", int(decimals))
}
