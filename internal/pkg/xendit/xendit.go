// Package xendit talks to the Xendit Payments API v3 (payment requests) for
// one-time payments where the user picks the method in the app.
// Docs: https://docs.xendit.co/apidocs/create-payment-request
package xendit

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const apiVersion = "2024-11-11"

// Payment request statuses.
const (
	StatusAcceptingPayments = "ACCEPTING_PAYMENTS"
	StatusRequiresAction    = "REQUIRES_ACTION"
	StatusSucceeded         = "SUCCEEDED"
	StatusFailed            = "FAILED"
	StatusExpired           = "EXPIRED"
	StatusCanceled          = "CANCELED"
)

// Kind says how the user pays with a channel.
type Kind string

const (
	KindQR      Kind = "QR"
	KindVA      Kind = "VA"
	KindEWallet Kind = "EWALLET"
)

// Channel is a payment method offered in the app.
type Channel struct {
	Code  string
	Name  string
	Group string
	Kind  Kind
	Min   int64
	Max   int64
}

// Channels offered in the app. Limits from
// docs.xendit.co/docs/available-payment-methods.
var Channels = []Channel{
	{"QRIS", "QRIS", "QRIS", KindQR, 1, 10_000_000},
	{"BRI_VIRTUAL_ACCOUNT", "BRI Virtual Account", "Virtual Account", KindVA, 1, 50_000_000},
	{"BNI_VIRTUAL_ACCOUNT", "BNI Virtual Account", "Virtual Account", KindVA, 1, 50_000_000},
	{"MANDIRI_VIRTUAL_ACCOUNT", "Mandiri Virtual Account", "Virtual Account", KindVA, 1, 50_000_000},
	{"PERMATA_VIRTUAL_ACCOUNT", "Permata Virtual Account", "Virtual Account", KindVA, 1, 50_000_000},
	{"BCA_VIRTUAL_ACCOUNT", "BCA Virtual Account", "Virtual Account", KindVA, 10_000, 50_000_000},
	{"BSI_VIRTUAL_ACCOUNT", "BSI Virtual Account", "Virtual Account", KindVA, 1, 50_000_000},
	{"CIMB_VIRTUAL_ACCOUNT", "CIMB Niaga Virtual Account", "Virtual Account", KindVA, 1, 50_000_000},
	{"DANA", "DANA", "E-Wallet", KindEWallet, 100, 20_000_000},
	{"SHOPEEPAY", "ShopeePay", "E-Wallet", KindEWallet, 1, 20_000_000},
	{"OVO", "OVO", "E-Wallet", KindEWallet, 100, 20_000_000},
	{"GOPAY", "GoPay", "E-Wallet", KindEWallet, 1, 20_000_000},
	// LINKAJA is not supported by Payments API v3 for Indonesia.
}

// ChannelName is a method's name as shown to users, or the code itself.
func ChannelName(code string) string {
	for _, ch := range Channels {
		if ch.Code == code {
			return ch.Name
		}
	}
	return code
}

// NeedsPhone: the user approves the bill in the app of this mobile number,
// so the number is required and there is no payment page.
func (c Channel) NeedsPhone() bool { return c.Code == "OVO" }

// ErrInvalidMobileNumber: not an Indonesian mobile number.
var ErrInvalidMobileNumber = errors.New("xendit: not an Indonesian mobile number")

// NormalizeMobileNumber turns 0812..., 62812..., +62 812-... or 812... into
// +62812...; spaces and dashes are ignored.
func NormalizeMobileNumber(s string) (string, error) {
	d := strings.NewReplacer(" ", "", "-", "", ".", "").Replace(strings.TrimSpace(s))
	d = strings.TrimPrefix(d, "+")
	switch {
	case strings.HasPrefix(d, "62"):
		d = d[2:]
	case strings.HasPrefix(d, "0"):
		d = d[1:]
	}
	if !strings.HasPrefix(d, "8") || len(d) < 9 || len(d) > 12 {
		return "", ErrInvalidMobileNumber
	}
	for _, r := range d {
		if r < '0' || r > '9' {
			return "", ErrInvalidMobileNumber
		}
	}
	return "+62" + d, nil
}

// FindChannel returns the channel with this code.
func FindChannel(code string) (Channel, bool) {
	for _, c := range Channels {
		if c.Code == code {
			return c, true
		}
	}
	return Channel{}, false
}

// CreateRequest is a one-time payment for one channel.
type CreateRequest struct {
	ReferenceID  string
	Amount       int64
	Channel      Channel
	CustomerName string
	Description  string
	ExpiresAt    time.Time
	ReturnURL    string
	// MobileNumber (+62...) for channels that NeedsPhone.
	MobileNumber string
}

// Action tells the app how to pay: a VA number, a QR string or a URL.
type Action struct {
	Type       string `json:"type"`
	Descriptor string `json:"descriptor"`
	Value      string `json:"value"`
}

// PaymentRequest is Xendit's payment request object.
type PaymentRequest struct {
	ID                string         `json:"payment_request_id"`
	ReferenceID       string         `json:"reference_id"`
	Status            string         `json:"status"`
	RequestAmount     float64        `json:"request_amount"`
	Currency          string         `json:"currency"`
	ChannelCode       string         `json:"channel_code"`
	Actions           []Action       `json:"actions"`
	ChannelProperties map[string]any `json:"channel_properties"`
}

func (p PaymentRequest) action(descriptors ...string) string {
	for _, d := range descriptors {
		for _, a := range p.Actions {
			if a.Descriptor == d && a.Value != "" {
				return a.Value
			}
		}
	}
	return ""
}

// VANumber is the virtual account number to transfer to.
func (p PaymentRequest) VANumber() string { return p.action("VIRTUAL_ACCOUNT_NUMBER") }

// QRString is the QRIS payload to render as a QR code.
func (p PaymentRequest) QRString() string { return p.action("QR_STRING") }

// CheckoutURL opens the e-wallet: the web page works on every device.
func (p PaymentRequest) CheckoutURL() string { return p.action("WEB_URL", "DEEPLINK_URL") }

// ExpiresAt is the expiry Xendit reports, if any.
func (p PaymentRequest) ExpiresAt() *time.Time {
	s, _ := p.ChannelProperties["expires_at"].(string)
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return &t
	}
	return nil
}

// Client is what the app needs from Xendit.
type Client interface {
	Configured() bool
	CreatePaymentRequest(ctx context.Context, req CreateRequest) (PaymentRequest, error)
	GetPaymentRequest(ctx context.Context, id string) (PaymentRequest, error)
	CancelPaymentRequest(ctx context.Context, id string) (PaymentRequest, error)
	SimulatePayment(ctx context.Context, id string, amount int64) error
}

// HTTPClient calls the real API.
type HTTPClient struct {
	secret string
	base   string
	http   *http.Client
}

// NewFromEnv reads XENDIT_SECRET_KEY and XENDIT_BASE_URL (default
// https://api.xendit.co).
func NewFromEnv() *HTTPClient {
	base := strings.TrimRight(os.Getenv("XENDIT_BASE_URL"), "/")
	if base == "" {
		base = "https://api.xendit.co"
	}
	return New(strings.TrimSpace(os.Getenv("XENDIT_SECRET_KEY")), base)
}

func New(secret, base string) *HTTPClient {
	return &HTTPClient{secret: secret, base: base, http: &http.Client{Timeout: 30 * time.Second}}
}

func (c *HTTPClient) Configured() bool { return c.secret != "" }

// ErrNotConfigured: no secret key in the environment.
var ErrNotConfigured = errors.New("xendit: XENDIT_SECRET_KEY is not set")

// APIError is an error answer from Xendit.
type APIError struct {
	Status    int
	ErrorCode string `json:"error_code"`
	Message   string `json:"message"`
}

func (e *APIError) Error() string {
	return fmt.Sprintf("xendit %d %s: %s", e.Status, e.ErrorCode, e.Message)
}

func (c *HTTPClient) do(ctx context.Context, method, path string, body any, out any) error {
	if !c.Configured() {
		return ErrNotConfigured
	}
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, r)
	if err != nil {
		return err
	}
	req.SetBasicAuth(c.secret, "")
	req.Header.Set("api-version", apiVersion)
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode >= 300 {
		e := &APIError{Status: res.StatusCode}
		_ = json.Unmarshal(raw, e)
		return e
	}
	if out != nil {
		return json.Unmarshal(raw, out)
	}
	return nil
}

func (c *HTTPClient) CreatePaymentRequest(ctx context.Context, req CreateRequest) (PaymentRequest, error) {
	props := map[string]any{}
	switch req.Channel.Kind {
	case KindVA:
		// The payee name the bank shows. Xendit refuses names that contain a
		// bank or institution, so it is the merchant, not the customer.
		props["display_name"] = "REXTRA"
		props["expires_at"] = req.ExpiresAt.UTC().Format(time.RFC3339)
	case KindQR:
		props["expires_at"] = req.ExpiresAt.UTC().Format(time.RFC3339)
	case KindEWallet:
		if req.Channel.NeedsPhone() {
			props["account_mobile_number"] = req.MobileNumber
			break
		}
		props["success_return_url"] = req.ReturnURL
		props["failure_return_url"] = req.ReturnURL
		if req.Channel.Code == "GOPAY" {
			props["cancel_return_url"] = req.ReturnURL
		}
	}
	body := map[string]any{
		"reference_id":       req.ReferenceID,
		"type":               "PAY",
		"country":            "ID",
		"currency":           "IDR",
		"request_amount":     req.Amount,
		"capture_method":     "AUTOMATIC",
		"channel_code":       req.Channel.Code,
		"channel_properties": props,
		"description":        req.Description,
	}
	var out PaymentRequest
	err := c.do(ctx, http.MethodPost, "/v3/payment_requests", body, &out)
	return out, err
}

func (c *HTTPClient) GetPaymentRequest(ctx context.Context, id string) (PaymentRequest, error) {
	var out PaymentRequest
	err := c.do(ctx, http.MethodGet, "/v3/payment_requests/"+id, nil, &out)
	return out, err
}

func (c *HTTPClient) CancelPaymentRequest(ctx context.Context, id string) (PaymentRequest, error) {
	var out PaymentRequest
	err := c.do(ctx, http.MethodPost, "/v3/payment_requests/"+id+"/cancel", nil, &out)
	return out, err
}

// SimulatePayment pays a request in test mode; the result arrives by webhook.
func (c *HTTPClient) SimulatePayment(ctx context.Context, id string, amount int64) error {
	return c.do(ctx, http.MethodPost, "/v3/payment_requests/"+id+"/simulate", map[string]any{"amount": amount}, nil)
}

// Webhook is a Payments API webhook (payment.capture, payment.failure, ...).
type Webhook struct {
	Event string `json:"event"`
	Data  struct {
		PaymentID        string  `json:"payment_id"`
		PaymentRequestID string  `json:"payment_request_id"`
		ReferenceID      string  `json:"reference_id"`
		Status           string  `json:"status"`
		RequestAmount    float64 `json:"request_amount"`
		Currency         string  `json:"currency"`
		ChannelCode      string  `json:"channel_code"`
		FailureCode      string  `json:"failure_code"`
		Captures         []struct {
			CaptureAmount    float64   `json:"capture_amount"`
			CaptureTimestamp time.Time `json:"capture_timestamp"`
		} `json:"captures"`
	} `json:"data"`
}

// PaidAt is the capture time, or now.
func (w Webhook) PaidAt() time.Time {
	for _, c := range w.Data.Captures {
		if !c.CaptureTimestamp.IsZero() {
			return c.CaptureTimestamp.UTC()
		}
	}
	return time.Now().UTC()
}

// VerifyToken compares the x-callback-token header with
// XENDIT_WEBHOOK_TOKEN. With no token configured every webhook is refused.
func VerifyToken(header string) bool {
	want := strings.TrimSpace(os.Getenv("XENDIT_WEBHOOK_TOKEN"))
	if want == "" || header == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(header), []byte(want)) == 1
}
