package service

import (
	"context"
	"errors"
	"testing"
	"time"

	myerror "rextra-backend/internal/pkg/error"
	myjwt "rextra-backend/internal/pkg/jwt"
)

// A link that can never work must not look like a server failure: the page and
// the app then offer a new link instead of "try again".
func TestVerifyRefusesLinksThatCannotWork(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-secret")
	sign := func(purpose string, life time.Duration) string {
		token, err := myjwt.GenerateToken(map[string]string{"email": "gone@example.com", myjwt.ClaimPurpose: purpose}, life)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	svc := &authService{userRepository: fakeUsers{}}
	for name, token := range map[string]string{
		"empty":           "",
		"cut off":         "rusak",
		"changed":         sign(myjwt.PurposeVerifyEmail, time.Hour) + "x",
		"expired":         sign(myjwt.PurposeVerifyEmail, -time.Hour),
		"login token":     sign(myjwt.PurposeAccess, time.Hour),
		"deleted account": sign(myjwt.PurposeVerifyEmail, time.Hour),
	} {
		var e myerror.Error
		if err := svc.Verify(context.Background(), token); !errors.As(err, &e) || e.StatusCode != 401 {
			t.Errorf("%s: got %v, want 401", name, err)
		}
	}
}
