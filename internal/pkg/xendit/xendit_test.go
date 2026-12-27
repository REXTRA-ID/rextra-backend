package xendit

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// Xendit refuses a VA name that contains a bank or institution name (a
// customer called "QA Xendit" was refused in the sandbox), so the VA always
// shows the merchant name and never the customer's.
func TestVirtualAccountShowsTheMerchantName(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		_, _ = w.Write([]byte(`{"payment_request_id":"pr-1","status":"REQUIRES_ACTION","actions":[{"type":"PRESENT_TO_CUSTOMER","descriptor":"VIRTUAL_ACCOUNT_NUMBER","value":"920012345678"}]}`))
	}))
	defer srv.Close()
	ch, _ := FindChannel("BRI_VIRTUAL_ACCOUNT")
	_, err := New("xnd_development_test", srv.URL).CreatePaymentRequest(context.Background(), CreateRequest{
		ReferenceID: "TRX-1", Amount: 33500, Channel: ch, CustomerName: "Bank Mandiri Xendit", ExpiresAt: time.Now().Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	props, _ := body["channel_properties"].(map[string]any)
	if props["display_name"] != "REXTRA" {
		t.Errorf("display_name = %v, want REXTRA", props["display_name"])
	}
}

// Payments API v3 refuses LINKAJA for Indonesia ("API endpoint and method is
// not supported for 'LINKAJA' channel code"), so it is not offered.
func TestLinkAjaIsNotOffered(t *testing.T) {
	if _, ok := FindChannel("LINKAJA"); ok {
		t.Error("LINKAJA is offered although Xendit refuses it")
	}
	for _, c := range Channels {
		if c.Code == "LINKAJA" {
			t.Error("LINKAJA is in the channel list")
		}
	}
}

// OVO has no payment page: Xendit pushes the bill to the OVO app of the
// number sent, and refuses the request without one.
func TestOVOSendsTheMobileNumber(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		_, _ = w.Write([]byte(`{"payment_request_id":"pr-1","status":"REQUIRES_ACTION","actions":[]}`))
	}))
	defer srv.Close()
	ch, ok := FindChannel("OVO")
	if !ok || !ch.NeedsPhone() || ch.Kind != KindEWallet {
		t.Fatalf("OVO channel = %+v, offered %v", ch, ok)
	}
	if dana, _ := FindChannel("DANA"); dana.NeedsPhone() {
		t.Error("DANA asks for a phone number")
	}
	_, err := New("xnd_development_test", srv.URL).CreatePaymentRequest(context.Background(), CreateRequest{
		ReferenceID: "TRX-1", Amount: 33500, Channel: ch, MobileNumber: "+628123123123", ExpiresAt: time.Now().Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	props, _ := body["channel_properties"].(map[string]any)
	if props["account_mobile_number"] != "+628123123123" {
		t.Errorf("channel_properties = %v", props)
	}
}

// Users type their number the way they know it; Xendit wants +62.
func TestNormalizeMobileNumber(t *testing.T) {
	ok := map[string]string{
		"081234567890":      "+6281234567890",
		"0812-3456-7890":    "+6281234567890",
		"0812 3456 7890":    "+6281234567890",
		"6281234567890":     "+6281234567890",
		"+62 812 3456 7890": "+6281234567890",
		"81234567890":       "+6281234567890",
	}
	for in, want := range ok {
		if got, err := NormalizeMobileNumber(in); err != nil || got != want {
			t.Errorf("NormalizeMobileNumber(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "0812", "021555666777", "+6581234567", "08123abc4567", "08123456789012345"} {
		if got, err := NormalizeMobileNumber(in); err == nil {
			t.Errorf("NormalizeMobileNumber(%q) = %q, want an error", in, got)
		}
	}
}

// GoPay also needs a cancel_return_url ("channel_properties must have
// required property 'cancel_return_url'" in the sandbox); the user comes back
// to the same finish page.
func TestGoPaySendsACancelReturnURL(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		_, _ = w.Write([]byte(`{"payment_request_id":"pr-1","status":"REQUIRES_ACTION","actions":[{"type":"REDIRECT_CUSTOMER","descriptor":"DEEPLINK_URL","value":"https://gopay.example/pay"}]}`))
	}))
	defer srv.Close()
	ch, ok := FindChannel("GOPAY")
	if !ok || ch.Kind != KindEWallet || ch.NeedsPhone() {
		t.Fatalf("GOPAY channel = %+v, offered %v", ch, ok)
	}
	const back = "https://rextra.example/payment/finish"
	pr, err := New("xnd_development_test", srv.URL).CreatePaymentRequest(context.Background(), CreateRequest{
		ReferenceID: "TRX-1", Amount: 33500, Channel: ch, ReturnURL: back, ExpiresAt: time.Now().Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	props, _ := body["channel_properties"].(map[string]any)
	for _, k := range []string{"success_return_url", "failure_return_url", "cancel_return_url"} {
		if props[k] != back {
			t.Errorf("%s = %v, want %s", k, props[k], back)
		}
	}
	if pr.CheckoutURL() != "https://gopay.example/pay" {
		t.Errorf("checkout url = %q", pr.CheckoutURL())
	}
}
