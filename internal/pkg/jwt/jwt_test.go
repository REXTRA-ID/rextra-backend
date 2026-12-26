package myjwt

import (
	"testing"
	"time"
)

func TestGetPayloadForPurpose(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-secret")

	reset, err := GenerateToken(map[string]string{"email": "a@b.c", ClaimPurpose: PurposeResetPassword}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	verify, _ := GenerateToken(map[string]string{"email": "a@b.c", ClaimPurpose: PurposeVerifyEmail}, time.Hour)
	legacy, _ := GenerateToken(map[string]string{"email": "a@b.c"}, time.Hour)

	if _, err := GetPayloadForPurpose(reset, PurposeResetPassword); err != nil {
		t.Errorf("reset token rejected for reset: %v", err)
	}
	for name, tok := range map[string]string{"verify": verify, "no purpose": legacy} {
		if _, err := GetPayloadForPurpose(tok, PurposeResetPassword); err == nil {
			t.Errorf("%s token accepted for password reset", name)
		}
	}
}

func TestMissingSecret(t *testing.T) {
	t.Setenv("JWT_SECRET", "")

	if err := CheckConfig(); err == nil {
		t.Error("CheckConfig passed without JWT_SECRET")
	}
	if _, err := GenerateToken(map[string]string{"a": "b"}, time.Hour); err == nil {
		t.Error("GenerateToken signed a token without JWT_SECRET")
	}
}
