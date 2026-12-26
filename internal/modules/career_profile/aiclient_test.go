package careerprofile

import (
	"encoding/json"
	"testing"
)

func TestNormalizeAIError(t *testing.T) {
	got := NormalizeAIError(404, []byte(`{"detail":"Sesi tidak ditemukan"}`))
	if got["message"] != "Sesi tidak ditemukan" || got["error_code"] != "AI404" || got["success"] != false || got["error"] != "" || got["data"] != nil {
		t.Fatalf("string detail: %v", got)
	}

	got = NormalizeAIError(402, []byte(`{"detail":{"error":"insufficient_tokens","message":"Token belum cukup","balance":2,"required":3}}`))
	data, _ := got["data"].(map[string]any)
	if got["error"] != "insufficient_tokens" || got["message"] != "Token belum cukup" || data["balance"] != json.Number("2") {
		t.Fatalf("object detail: %v", got)
	}

	got = NormalizeAIError(422, []byte(`{"detail":[{"msg":"field required"},{"msg":"x"}]}`))
	if got["message"] != "field required; x" || got["error_code"] != "AI422" {
		t.Fatalf("list detail: %v", got)
	}

	got = NormalizeAIError(500, []byte(`Internal Server Error`))
	if got["message"] != "Layanan Kenali Diri mengalami gangguan. Coba lagi sebentar." || got["error_code"] != "AI500" {
		t.Fatalf("non-JSON body: %v", got)
	}
}
