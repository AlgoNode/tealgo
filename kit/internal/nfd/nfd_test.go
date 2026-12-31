package nfd

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/algorand/go-algorand-sdk/v2/crypto"
)

func TestResolve(t *testing.T) {
	a, b := crypto.GenerateAccount().Address.String(), crypto.GenerateAccount().Address.String()
	answers := map[string]string{
		"/nfd/bird.algo":           `{"name":"bird.algo","owner":"` + b + `","depositAccount":"` + a + `"}`,
		"/nfd/my.bird.algo":        `{"name":"my.bird.algo","depositAccount":"` + a + `"}`,
		"/nfd/sale.algo":           `{"name":"sale.algo","owner":"` + b + `"}`,
		"/nfd/other.algo":          `{"name":"bird.algo","depositAccount":"` + a + `"}`,
		"/nfd/bad.algo":            `{"name":"bad.algo","depositAccount":"nope"}`,
		"/nfd/text.algo":           `<html>`,
		"/nfd/list.algo":           `[]`,
		"/nfd/lookup?address=" + a: `{"` + a + `":{"name":"bird.algo","depositAccount":"` + a + `"}}`,
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.UserAgent() != "tealgokit" || r.URL.Query().Get("view") != Tiny {
			t.Errorf("%s from %q", r.URL, r.UserAgent())
		}
		key := r.URL.Path
		if key == "/nfd/busy.algo" {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		if address := r.URL.Query().Get("address"); address != "" {
			key += "?address=" + address
		}
		text, ok := answers[key]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
		}
		w.Write([]byte(text))
	}))
	defer server.Close()
	defer func(old string) { API = old }(API)
	API = server.URL
	for _, c := range []struct{ value, want, err string }{
		{"bird.algo", a, ""}, {"my.bird.algo", a, ""}, {a, "bird.algo", ""}, {b, "", "not found"}, {"none.algo", "", "not found"},
		{"sale.algo", "", "no address for deposits"}, {"other.algo", "", "another name"}, {"bad.algo", "", "wrong address"}, {"text.algo", "", "200 OK"},
		{"list.algo", "", "something else"}, {"busy.algo", "", "no more calls"},
		{"BIRD.ALGO", "", "invalid input"}, {"bird", "", "invalid input"}, {"a/../b.algo", "", "invalid input"}, {"a?b.algo", "", "invalid input"},
		{"a.b.c.algo", "", "invalid input"}, {a[:57] + "2", "", "invalid input"}, {"", "", "invalid input"},
	} {
		got, err := Resolve(t.Context(), c.value)
		if got != c.want || (err == nil) != (c.err == "") || err != nil && !strings.Contains(err.Error(), c.err) {
			t.Errorf("%s: %q %v", c.value, got, err)
		}
	}
	if _, err := Resolve(t.Context(), "nope"); !errors.Is(err, ErrInput) {
		t.Error(err)
	}
}
