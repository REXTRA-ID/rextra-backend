package controller

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"rextra-backend/internal/modules/auth/service"
	myerror "rextra-backend/internal/pkg/error"

	"github.com/gin-gonic/gin"
)

type fakeReset struct {
	service.AuthService
	err error
}

func (f fakeReset) CheckResetLink(context.Context, string) error { return f.err }

func TestResetPage(t *testing.T) {
	t.Setenv("FE_URL", "https://web.example")
	gin.SetMode(gin.TestMode)
	const token = "aa.bb-_.cc"
	for name, tc := range map[string]struct {
		err        error
		code       int
		has, hasNo []string
	}{
		"works": {code: 200,
			has: []string{"Buat kata sandi baru", `href="rextra://app/forgot/new?token=` + token + `"`,
				`package=id.rextra.student;S.browser_fallback_url=https%3A%2F%2Fweb.example%2Fchange-password%3Ftoken%3D` + token + `;end"`,
				`href="https://web.example/change-password?token=` + token + `"`}},
		"used or expired": {err: myerror.InvalidToken(), code: 401,
			has: []string{"Tautan tidak berlaku", `href="rextra://app/forgot/new"`}, hasNo: []string{token, "web.example"}},
		"server fails": {err: myerror.DatabaseError(context.DeadlineExceeded), code: 500,
			has: []string{"Halaman belum bisa dibuka"}, hasNo: []string{token, "tidak berlaku", `class="open"`}},
	} {
		t.Run(name, func(t *testing.T) {
			r := gin.New()
			r.GET("/reset", NewAuth(fakeReset{err: tc.err}).ResetPage)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/reset?token="+token, nil))
			if w.Code != tc.code || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Referrer-Policy") != "no-referrer" {
				t.Errorf("got %d %v", w.Code, w.Header())
			}
			for _, s := range tc.has {
				if !strings.Contains(w.Body.String(), s) {
					t.Errorf("page misses %q", s)
				}
			}
			for _, s := range tc.hasNo {
				if strings.Contains(w.Body.String(), s) {
					t.Errorf("page shows %q", s)
				}
			}
		})
	}
}
