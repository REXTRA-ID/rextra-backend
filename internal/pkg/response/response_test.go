package response

import (
	"errors"
	"testing"

	myerror "rextra-backend/internal/pkg/error"
)

func TestDevelopmentKeepsMessageWhenErrorHasNoDetail(t *testing.T) {
	t.Setenv("APP_MODE", "development")
	res := NewFailed("failed to calculate price", myerror.New("sisa nilai paketmu sudah melebihi harga paket ini", myerror.Error_InvalidRequest))
	if res.Error != "sisa nilai paketmu sudah melebihi harga paket ini" {
		t.Fatalf("error = %q", res.Error)
	}
}

func TestUnplannedErrorsStayOutOfTheAnswer(t *testing.T) {
	cause := errors.New(`pq: relation "users" does not exist`)
	for mode, want := range map[string]string{
		"production":  "Terjadi kesalahan di server. Coba lagi sebentar.",
		"":            "Terjadi kesalahan di server. Coba lagi sebentar.",
		"development": cause.Error(),
	} {
		t.Setenv("APP_MODE", mode)
		if res := NewFailed("failed", cause); res.Error != want || res.StatusCode != 500 {
			t.Errorf("mode %q: %d %v", mode, res.StatusCode, res.Error)
		}
	}
}

func TestProductionExplainsWrongInputButHidesTheCause(t *testing.T) {
	t.Setenv("APP_MODE", "production")
	if res := NewFailed("failed", myerror.Invalid("IPK harus antara 0 dan %d", 4)); res.Error != "IPK harus antara 0 dan 4" || res.StatusCode != 400 {
		t.Errorf("%d %v", res.StatusCode, res.Error)
	}
	if res := NewFailed("failed", myerror.InvalidRequest(errors.New("json: cannot unmarshal"))); res.Error != "Invalid request format or parameters" {
		t.Errorf("%v", res.Error)
	}
}
