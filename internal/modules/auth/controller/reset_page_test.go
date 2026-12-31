package controller

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"rextra-backend/internal/modules/auth/service"
	myerror "rextra-backend/internal/pkg/error"
	"rextra-backend/internal/pkg/response"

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

// Users on a laptop continue in the phone app's web version, never in the
// admin website.
func TestPagesOpenTheUserWeb(t *testing.T) {
	t.Setenv("FE_URL", "https://admin.example")
	t.Setenv("USER_WEB_URL", "https://app.example/")
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/reset", NewAuth(fakeReset{}).ResetPage)
	r.GET("/verify", func(ctx *gin.Context) { sendVerifyPage(ctx, "aa.bb", response.NewSuccess("ok", nil)) })
	for path, has := range map[string][]string{
		"/reset?token=aa.bb": {`href="https://app.example/forgot/new?token=aa.bb"`,
			`S.browser_fallback_url=https%3A%2F%2Fapp.example%2Fforgot%2Fnew%3Ftoken%3Daa.bb;end"`, "Lanjut di browser"},
		"/verify": {`href="https://app.example/login"`, "Lanjut di browser"},
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		for _, s := range has {
			if !strings.Contains(w.Body.String(), s) {
				t.Errorf("%s misses %q", path, s)
			}
		}
		if strings.Contains(w.Body.String(), "admin.example") {
			t.Errorf("%s sends the user to the admin website", path)
		}
	}
}
