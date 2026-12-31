// Package nfd asks the public API of NFDomains for names and addresses.
package nfd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"time"

	"github.com/algorand/go-algorand-sdk/v2/types"
)

// API is the address of the service. A test sets another one.
var API = "https://api.nf.domains"

// Views of the API.
const (
	Full = "full"
	Tiny = "tiny"
)

var (
	// ErrInput is the error for a text that is neither a name nor an address.
	ErrInput = errors.New("invalid input. Must be either a valid NFD domain or an Algorand address")
	// ErrNotFound is the error for a name or an address that the API does not know.
	ErrNotFound = errors.New("not found")
)

var domain = regexp.MustCompile(`^([a-z0-9]{1,27}\.){1,2}algo$`)

// Lookup returns the answer of the API for a name or an address.
func Lookup(ctx context.Context, value, view string) (json.RawMessage, error) {
	path, query := "", url.Values{"view": {view}}
	if _, err := types.DecodeAddress(value); err == nil {
		path = "/nfd/lookup"
		query.Set("address", value)
	} else if domain.MatchString(value) {
		path = "/nfd/" + value
	} else {
		return nil, ErrInput
	}
	ctx, stop := context.WithTimeout(ctx, 30*time.Second)
	defer stop()
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, API+path+"?"+query.Encode(), nil)
	if err != nil {
		return nil, err
	}
	r.Header.Set("User-Agent", "tealgokit")
	r.Header.Set("Accept", "application/json")
	answer, err := http.DefaultClient.Do(r)
	if err != nil {
		return nil, fmt.Errorf("no answer from the API of NFD: %w", err)
	}
	defer answer.Body.Close()
	text, err := io.ReadAll(io.LimitReader(answer.Body, 4<<20))
	switch {
	case err != nil:
		return nil, err
	case answer.StatusCode == http.StatusNotFound:
		return nil, ErrNotFound
	case answer.StatusCode == http.StatusTooManyRequests:
		return nil, errors.New("the API of NFD takes no more calls for now, try again in a minute")
	case answer.StatusCode != http.StatusOK || !json.Valid(text):
		return nil, fmt.Errorf("the API of NFD answers with %s", answer.Status)
	}
	return text, nil
}

// Resolve returns the address of a name, or the name of an address.
func Resolve(ctx context.Context, value string) (string, error) {
	text, err := Lookup(ctx, value, Tiny)
	if err != nil {
		return "", err
	}
	type record struct{ Name, DepositAccount string }
	var one record
	if _, err := types.DecodeAddress(value); err == nil {
		var all map[string]record
		if err := json.Unmarshal(text, &all); err != nil {
			return "", fmt.Errorf("the API of NFD answers with something else: %w", err)
		}
		if one = all[value]; !domain.MatchString(one.Name) {
			return "", ErrNotFound
		}
		return one.Name, nil
	}
	if err := json.Unmarshal(text, &one); err != nil {
		return "", fmt.Errorf("the API of NFD answers with something else: %w", err)
	}
	if one.Name != value {
		return "", fmt.Errorf("the API of NFD answers for another name than %s", value)
	}
	if one.DepositAccount == "" {
		return "", fmt.Errorf("%s has no address for deposits", value)
	}
	if _, err := types.DecodeAddress(one.DepositAccount); err != nil {
		return "", errors.New("the API of NFD answers with a wrong address")
	}
	return one.DepositAccount, nil
}
