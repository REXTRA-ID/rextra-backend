package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	myjwt "rextra-backend/internal/pkg/jwt"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// adminServer serves GET /admin behind Authenticate + OnlyAllow(ADMIN), with
// the database role lookup replaced by the given map of user id -> role.
func adminServer(roles map[string]string) *gin.Engine {
	gin.SetMode(gin.TestMode)
	m := Middleware{lookupRole: func(_ context.Context, id string) (string, error) {
		role, ok := roles[id]
		if !ok {
			return "", gorm.ErrRecordNotFound
		}
		return role, nil
	}}

	r := gin.New()
	r.GET("/admin", m.Authenticate(), m.OnlyAllow("ADMIN"), func(c *gin.Context) {
		c.Status(http.StatusOK)
	})
	return r
}

func token(t *testing.T, claims map[string]string) string {
	t.Helper()
	tok, err := myjwt.GenerateToken(claims, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func TestAdminGuard(t *testing.T) {
	// Signed with a different secret: what a forger without JWT_SECRET can make.
	t.Setenv("JWT_SECRET", "attacker-secret")
	forged := token(t, map[string]string{"user_id": "admin-1", "role": "ADMIN", myjwt.ClaimPurpose: myjwt.PurposeAccess})

	t.Setenv("JWT_SECRET", "test-secret")
	srv := adminServer(map[string]string{
		"admin-1":   "ADMIN",
		"user-1":    "USER",
		"demoted-1": "USER", // token still says ADMIN
	})

	access := func(id, role string) string {
		return token(t, map[string]string{"user_id": id, "role": role, myjwt.ClaimPurpose: myjwt.PurposeAccess})
	}

	cases := []struct {
		name string
		auth string
		want int
	}{
		{"no token", "", http.StatusUnauthorized},
		{"malformed token", "Bearer abc.def.ghi", http.StatusUnauthorized},
		{"token signed with another secret", "Bearer " + forged, http.StatusUnauthorized},
		{"admin", "Bearer " + access("admin-1", "ADMIN"), http.StatusOK},
		{"user", "Bearer " + access("user-1", "USER"), http.StatusForbidden},
		{"user claiming ADMIN in token", "Bearer " + access("demoted-1", "ADMIN"), http.StatusForbidden},
		{"deleted user", "Bearer " + access("gone-1", "ADMIN"), http.StatusUnauthorized},
		{"reset-password token", "Bearer " + token(t, map[string]string{"user_id": "admin-1", myjwt.ClaimPurpose: myjwt.PurposeResetPassword}), http.StatusUnauthorized},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/admin", nil)
			if tc.auth != "" {
				req.Header.Set("Authorization", tc.auth)
			}
			rec := httptest.NewRecorder()
			srv.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Errorf("status = %d, want %d (body %s)", rec.Code, tc.want, rec.Body.String())
			}
		})
	}
}

func TestAuthenticateStoresTokenForDownstreamCalls(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-secret")
	gin.SetMode(gin.TestMode)

	tok := token(t, map[string]string{"user_id": "user-1", myjwt.ClaimPurpose: myjwt.PurposeAccess})
	var forwarded string

	r := gin.New()
	r.GET("/x", Middleware{}.Authenticate(), func(c *gin.Context) {
		forwarded = myjwt.TokenFromContext(c.Request.Context())
		c.Status(http.StatusOK)
	})

	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	r.ServeHTTP(httptest.NewRecorder(), req)

	if forwarded != tok {
		t.Errorf("token in request context = %q, want the caller's token", forwarded)
	}
}

func TestDeletedAccountsTokenIsRefused(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-secret")
	gin.SetMode(gin.TestMode)
	for name, tc := range map[string]struct {
		err  error
		want int
	}{
		"exists":        {nil, http.StatusOK},
		"deleted":       {gorm.ErrRecordNotFound, http.StatusUnauthorized},
		"database down": {errors.New("down"), http.StatusInternalServerError},
	} {
		m := Middleware{lookupRole: func(context.Context, string) (string, error) { return "USER", tc.err }}
		r := gin.New()
		r.GET("/x", m.Authenticate(), func(c *gin.Context) { c.Status(http.StatusOK) })
		req := httptest.NewRequest(http.MethodGet, "/x", nil)
		req.Header.Set("Authorization", "Bearer "+token(t, map[string]string{"user_id": "u", myjwt.ClaimPurpose: myjwt.PurposeAccess}))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Errorf("%s: %d, want %d", name, rec.Code, tc.want)
		}
	}
}

func TestAuthenticateChecksTheSession(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-secret")
	gin.SetMode(gin.TestMode)
	for name, tc := range map[string]struct {
		sid    string
		active bool
		err    error
		want   int
	}{
		"active":                       {sid: "s1", active: true, want: 200},
		"signed out":                   {sid: "s1", want: 401},
		"database down":                {sid: "s1", err: errors.New("db down"), want: 500},
		"token from before this check": {want: 200},
	} {
		m := Middleware{lookupSession: func(_ context.Context, sid, user string) (bool, error) {
			if sid != "s1" || user != "u" {
				t.Errorf("%s: asked for %q of %q", name, sid, user)
			}
			return tc.active, tc.err
		}}
		r := gin.New()
		r.GET("/", m.Authenticate(), func(c *gin.Context) { c.Status(http.StatusOK) })
		claims := map[string]string{"user_id": "u", myjwt.ClaimPurpose: myjwt.PurposeAccess}
		if tc.sid != "" {
			claims[myjwt.ClaimSession] = tc.sid
		}
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Authorization", "Bearer "+token(t, claims))
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != tc.want {
			t.Errorf("%s: got %d, want %d", name, w.Code, tc.want)
		}
	}
}
