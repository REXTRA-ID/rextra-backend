package myjwt

import (
	"context"
	"errors"
	myerror "rextra-backend/internal/pkg/error"

	"os"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Token purposes, stored in the "purpose" claim. Every endpoint that accepts a
// token must check it, so an email link token can't be used as a login token or
// to reset a password, and the other way round.
const (
	ClaimPurpose         = "purpose"
	PurposeAccess        = "access"
	PurposeVerifyEmail   = "verify_email"
	PurposeResetPassword = "reset_password"
)

// ClaimSession holds the id of the login session an access token belongs to;
// the token stops working when that session ends.
const ClaimSession = "sid"

var errMissingSecret = errors.New("JWT_SECRET is not set")

// CheckConfig reports whether the signing secret is configured. Call it at startup.
func CheckConfig() error {
	if getSecretKey() == "" {
		return errMissingSecret
	}
	return nil
}

func GenerateToken(payload map[string]string, ExpiredAt time.Duration) (string, error) {
	if getSecretKey() == "" {
		return "", errMissingSecret
	}

	expiredAt := time.Now().Add(ExpiredAt).Unix()

	claims := jwt.MapClaims{}
	claims["exp"] = expiredAt
	claims["iss"] = getIssuer()
	claims["version"] = os.Getenv("APP_VERSION")

	for i, v := range payload {
		claims[i] = v
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	accessToken, err := token.SignedString([]byte(getSecretKey()))
	if err != nil {
		return accessToken, err
	}

	return accessToken, nil
}

func GetPayloadInsideToken(tokenString string) (map[string]string, error) {
	if getSecretKey() == "" {
		return nil, errMissingSecret
	}

	token, err := jwt.Parse(tokenString, func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, jwt.ErrSignatureInvalid
		}
		return []byte(getSecretKey()), nil
	})

	if err != nil {
		if errors.Is(err, jwt.ErrTokenExpired) {
			return nil, myerror.New("token expired", myerror.Error_InvalidToken)
		}
		return nil, err
	}

	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok || !token.Valid {
		return nil, jwt.ErrInvalidKey
	}

	payload := make(map[string]string)
	for key, value := range claims {
		if strValue, ok := value.(string); ok {
			payload[key] = strValue
		}
	}

	return payload, nil
}

func IsValid(tokenString string) (bool, error) {
	token, err := jwt.Parse(tokenString, func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, jwt.ErrSignatureInvalid
		}

		return []byte(getSecretKey()), nil
	})

	if err != nil {
		if errors.Is(err, jwt.ErrTokenExpired) {
			return false, myerror.New("token expired", myerror.Error_InvalidToken)
		}
		return false, err
	}

	if !token.Valid {
		return false, jwt.ErrInvalidKey
	}

	return true, nil
}

// GetPayloadForPurpose parses the token and also requires its "purpose" claim to match.
func GetPayloadForPurpose(tokenString, purpose string) (map[string]string, error) {
	payload, err := GetPayloadInsideToken(tokenString)
	if err != nil {
		return nil, err
	}
	if payload[ClaimPurpose] != purpose {
		return nil, myerror.InvalidToken()
	}
	return payload, nil
}

func getSecretKey() string {
	return os.Getenv("JWT_SECRET")
}

func getIssuer() string {
	return os.Getenv("APP_NAME")
}

type tokenCtxKey struct{}

// ContextWithToken stores the caller's raw access token, so services can pass
// it on to other REXTRA services (such as REXTRA-AI) that verify it themselves.
func ContextWithToken(ctx context.Context, token string) context.Context {
	return context.WithValue(ctx, tokenCtxKey{}, token)
}

// TokenFromContext returns the token stored by ContextWithToken, or "".
func TokenFromContext(ctx context.Context) string {
	token, _ := ctx.Value(tokenCtxKey{}).(string)
	return token
}
