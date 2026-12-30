package gcloud

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"

	"golang.org/x/oauth2"
	"google.golang.org/api/idtoken"
)

// Client calls the service at baseURL. With private set, that service is a
// Cloud Run service only this server's own Google account may call. The proof
// goes in X-Serverless-Authorization, because Authorization carries the
// user's login token.
func Client(baseURL string, private bool, timeout time.Duration) *http.Client {
	c := &http.Client{Timeout: timeout}
	if private {
		c.Transport = &privateTransport{next: http.DefaultTransport, open: func() (oauth2.TokenSource, error) {
			return idtoken.NewTokenSource(context.Background(), baseURL)
		}}
	}
	return c
}

type privateTransport struct {
	next http.RoundTripper
	open func() (oauth2.TokenSource, error)

	mu     sync.Mutex
	tokens oauth2.TokenSource
}

func (t *privateTransport) token() (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.tokens == nil {
		// Opened on first use, and again after a failure.
		source, err := t.open()
		if err != nil {
			return "", err
		}
		t.tokens = source
	}
	tok, err := t.tokens.Token()
	if err != nil {
		return "", err
	}
	return tok.AccessToken, nil
}

func (t *privateTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	tok, err := t.token()
	if err != nil {
		if req.Body != nil {
			req.Body.Close()
		}
		return nil, fmt.Errorf("google identity token: %w", err)
	}
	req = req.Clone(req.Context())
	req.Header.Set("X-Serverless-Authorization", "Bearer "+tok)
	return t.next.RoundTrip(req)
}
