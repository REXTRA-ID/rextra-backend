package gcloud

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

func TestPrivateServiceCall(t *testing.T) {
	var got http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = r.Header }))
	defer srv.Close()

	call := func(c *http.Client) error {
		req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
		req.Header.Set("Authorization", "Bearer user-login")
		res, err := c.Do(req)
		if err == nil {
			res.Body.Close()
		}
		return err
	}

	if err := call(Client(srv.URL, false, time.Second)); err != nil || got.Get("X-Serverless-Authorization") != "" {
		t.Fatalf("a public service gets no Google token: %v %v", err, got)
	}

	fail := true
	c := &http.Client{Transport: &privateTransport{next: http.DefaultTransport, open: func() (oauth2.TokenSource, error) {
		if fail {
			return nil, errors.New("metadata not ready")
		}
		return oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "service-id"}), nil
	}}}
	got = nil
	if err := call(c); err == nil || got != nil {
		t.Fatal("without a token the service must not be called")
	}
	fail = false
	if err := call(c); err != nil {
		t.Fatal(err)
	}
	if got.Get("X-Serverless-Authorization") != "Bearer service-id" || got.Get("Authorization") != "Bearer user-login" {
		t.Fatalf("headers: %v", got)
	}
}
