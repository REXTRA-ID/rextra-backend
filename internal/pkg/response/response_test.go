package response

import (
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
