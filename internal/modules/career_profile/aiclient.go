// Package careerprofile forwards the Kenali Diri (Tes Profil Karier) routes
// the app uses to the REXTRA-AI service, with the caller's own Bearer token.
package careerprofile

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"rextra-backend/internal/pkg/gcloud"
)

const (
	DefaultAITimeout = 120 * time.Second
	maxAIResponse    = 10 << 20
)

type AIClient interface {
	Do(ctx context.Context, method, path string, body []byte, authorization string, query url.Values) (status int, respBody []byte, err error)
}

type httpAIClient struct {
	baseURL string
	client  *http.Client
}

// NewHTTPAIClient calls the AI service at baseURL; timeout 0 means DefaultAITimeout.
func NewHTTPAIClient(baseURL string, timeout time.Duration) AIClient {
	if timeout <= 0 {
		timeout = DefaultAITimeout
	}
	return &httpAIClient{baseURL: strings.TrimRight(baseURL, "/"), client: gcloud.Client(strings.TrimRight(baseURL, "/"), os.Getenv("AI_BACKEND_AUTH") == "google", timeout)}
}

// Do sends only the Bearer token and, with a body, Content-Type: no cookies or
// other client headers reach the AI service.
func (c *httpAIClient) Do(ctx context.Context, method, path string, body []byte, authorization string, query url.Values) (int, []byte, error) {
	target := c.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	var reader io.Reader
	if len(body) > 0 {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return 0, nil, err
	}
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, maxAIResponse))
	if err != nil {
		return 0, nil, err
	}
	return resp.StatusCode, respBody, nil
}
