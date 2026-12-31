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

type fakeVerify struct {
	service.AuthService
	err error
}

func (f fakeVerify) Verify(context.Context, string) error { return f.err }

func openLink(t *testing.T, accept, token string, err error) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/verify", NewAuth(fakeVerify{err: err}).Verify)
	req := httptest.NewRequest(http.MethodGet, "/verify?token="+token, nil)
	req.Header.Set("Accept", accept)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

const browser = "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8"

func TestVerifyShowsBrowsersAPageThatOpensTheApp(t *testing.T) {
	w := openLink(t, browser, "aa.bb-_.cc", nil)
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("got %d %s", w.Code, w.Header().Get("Content-Type"))
	}
	for _, want := range []string{"Verifikasi berhasil", `href="rextra://app/verifikasi-akun?token=aa.bb-_.cc"`} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("page misses %q", want)
		}
	}
	if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Error("the address holds a token: it must not be cached or sent along")
	}
}

func TestVerifyPageForABrokenLink(t *testing.T) {
	w := openLink(t, browser, `x%22%3E%3Cscript%3Ealert(1)%3C/script%3E`, myerror.New("token expired", myerror.Error_InvalidToken))
	body := w.Body.String()
	if w.Code != http.StatusUnauthorized || !strings.Contains(body, "tidak berlaku") {
		t.Fatalf("got %d", w.Code)
	}
	if strings.Contains(body, "Verifikasi berhasil") || strings.Contains(body, "expired") || strings.Contains(body, "<script>alert") {
		t.Error("the page shows success, the raw error, or the token as HTML")
	}
}

func TestVerifyPageWhenTheServerFails(t *testing.T) {
	w := openLink(t, browser, "aa", myerror.DatabaseError(context.DeadlineExceeded))
	if w.Code < 500 || strings.Contains(w.Body.String(), "tidak berlaku") {
		t.Errorf("got %d: a server failure must not be blamed on the link", w.Code)
	}
}

func TestVerifyStillAnswersTheAppWithJSON(t *testing.T) {
	for _, accept := range []string{"", "*/*", "application/json", "application/json, text/plain, */*"} {
		if w := openLink(t, accept, "aa", nil); w.Code != 200 || !strings.Contains(w.Body.String(), `"success":true`) {
			t.Errorf("Accept %q: %d %s", accept, w.Code, w.Body.String())
		}
	}
}
