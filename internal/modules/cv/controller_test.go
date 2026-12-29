package cv

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func router(svc *Service, userID uuid.UUID) *gin.Engine {
	gin.SetMode(gin.TestMode)
	app := gin.New()
	Register(app, NewController(svc), func(ctx *gin.Context) { ctx.Set("user_id", userID.String()) })
	return app
}

func call(app *gin.Engine, method, path string, body any) (*httptest.ResponseRecorder, map[string]any) {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(method, path, &buf))
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

func TestLinkSignatureAndExpiry(t *testing.T) {
	t.Setenv("JWT_SECRET", "secret")
	doc, usr := uuid.New(), uuid.New()
	now := time.Now()
	token := SignLink(doc, usr, VariantATS, now.Add(time.Minute))
	if d, u, _, ok := parseLink(token, now); !ok || d != doc || u != usr {
		t.Fatal("valid link refused")
	}
	if _, _, _, ok := parseLink(token, now.Add(2*time.Minute)); ok {
		t.Fatal("expired link accepted")
	}
	other := SignLink(uuid.New(), usr, VariantATS, now.Add(time.Minute))
	forged := strings.SplitN(other, ".", 2)[0] + "." + strings.SplitN(token, ".", 2)[1]
	if _, _, _, ok := parseLink(forged, now); ok {
		t.Fatal("forged link accepted")
	}
	if FileName("Sari Uji-Pratama ", VariantATS) != "CV_Sari_Uji_Pratama_ATS.pdf" || FileName("日本", VariantATS) != "CV_ATS.pdf" {
		t.Fatal("file name")
	}
}

func TestHTTPFlow(t *testing.T) {
	t.Setenv("JWT_SECRET", "secret")
	t.Setenv("APP_URL", "http://api.test/api/v1")
	db := testDB(t)
	f := newAchiever(t, db, 4, 7)
	app := router(NewService(db, &fakeAI{}), f.user)

	req := createReq()
	rec, body := call(app, http.MethodPost, "/api/v1/cv-documents", req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %v", rec.Code, body)
	}
	data := body["data"].(map[string]any)
	id := data["id"].(string)
	layout := data["layout"].(map[string]any)
	if layout["pages_allowed"].(float64) != 1 || data["content"].(map[string]any)["contact"].(map[string]any)["city"] != "Bandung" {
		t.Fatalf("data = %v", data)
	}
	if rec, _ := call(app, http.MethodPost, "/api/v1/cv-documents", req); rec.Code != http.StatusOK {
		t.Fatalf("repeat = %d", rec.Code)
	}

	req.RequestID = uuid.NewString()
	rec, body = call(app, http.MethodPost, "/api/v1/cv-documents", req)
	if rec.Code != http.StatusPaymentRequired || body["error"] != "insufficient_tokens" || !strings.Contains(body["message"].(string), "saldomu 2") {
		t.Fatalf("second draft = %d %v", rec.Code, body)
	}

	rec, body = call(app, http.MethodPost, "/api/v1/cv-documents/"+id+"/pdf-link", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("link = %d %v", rec.Code, body)
	}
	link, _ := url.Parse(body["data"].(map[string]any)["url"].(string))
	if !strings.HasPrefix(link.String(), "http://api.test/api/v1/cv-documents/pdf?token=") {
		t.Fatalf("link = %s", link)
	}
	rec, _ = call(app, http.MethodGet, "/api/v1/cv-documents/pdf?"+link.RawQuery, nil)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/pdf" || !bytes.HasPrefix(rec.Body.Bytes(), []byte("%PDF")) ||
		!strings.Contains(rec.Header().Get("Content-Disposition"), "CV_Sari_Uji_ATS.pdf") {
		t.Fatalf("download = %d %s", rec.Code, rec.Header())
	}
	if rec, body := call(app, http.MethodGet, "/api/v1/cv-documents/pdf?token=x.y", nil); rec.Code != http.StatusBadRequest || body["error"] != "invalid_link" {
		t.Fatalf("bad token = %d", rec.Code)
	}

	if rec, _ := call(app, http.MethodGet, "/api/v1/cv-documents/not-a-uuid", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("bad id = %d", rec.Code)
	}
	if rec, body := call(app, http.MethodGet, "/api/v1/cv-documents", nil); rec.Code != http.StatusOK || len(body["data"].([]any)) != 1 {
		t.Fatalf("list = %d %v", rec.Code, body)
	}
	if rec, _ := call(app, http.MethodDelete, "/api/v1/cv-documents/"+id, nil); rec.Code != http.StatusOK {
		t.Fatalf("delete = %d", rec.Code)
	}
}
