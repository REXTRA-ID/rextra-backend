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
