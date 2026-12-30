package cv

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"rextra-backend/internal/modules/photo"
)

func upload(t *testing.T, app http.Handler, data []byte, fields map[string]string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	if data != nil {
		part, _ := w.CreateFormFile("photo", "foto.png")
		part.Write(data)
	}
	for k, v := range fields {
		w.WriteField(k, v)
	}
	w.Close()
	req := httptest.NewRequest(http.MethodPut, "/api/v1/cv-photo", &body)
	req.Header.Set("Content-Type", w.FormDataContentType())
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

func TestPhotoHTTP(t *testing.T) { inBothStores(t, testPhotoHTTP) }

func testPhotoHTTP(t *testing.T, store photo.Store) {
	db := testDB(t)
	f := newAchiever(t, db, 0, 0)
	svc := NewService(db, nil)
	svc.photos.Objects = store
	app := router(svc, f.user)

	rec, body := call(app, http.MethodGet, "/api/v1/cv-photo", nil)
	if rec.Code != 200 || body["data"].(map[string]any)["has_photo"] != false {
		t.Fatalf("empty info: %d %v", rec.Code, body)
	}
	if rec, _ = call(app, http.MethodGet, "/api/v1/cv-photo/image", nil); rec.Code != 404 {
		t.Fatalf("image before upload: %d", rec.Code)
	}
	if rec, body = upload(t, app, nil, nil); rec.Code != 400 || body["error"] != "photo_missing" {
		t.Fatalf("no file: %d %v", rec.Code, body)
	}
	if rec, body = upload(t, app, make([]byte, 6<<20), nil); rec.Code != 413 || body["error"] != "photo_too_large" {
		t.Fatalf("6 MB: %d %v", rec.Code, body)
	}
	if rec, body = upload(t, app, pngBytes(t, 800, 800), nil); rec.Code != 422 || body["error"] != "photo_ratio" {
		t.Fatalf("square: %d %v", rec.Code, body)
	}
	rec, body = upload(t, app, pngBytes(t, 600, 800), map[string]string{"formal": "true", "plain_background": "false", "not_selfie": "true"})
	data, _ := body["data"].(map[string]any)
	checks, _ := data["checks"].(map[string]any)
	if rec.Code != 200 || data["has_photo"] != true || checks["formal"] != true || checks["plain_background"] != false || checks["not_selfie"] != true {
		t.Fatalf("upload: %d %v", rec.Code, body)
	}
	img := httptest.NewRecorder()
	app.ServeHTTP(img, httptest.NewRequest(http.MethodGet, "/api/v1/cv-photo/image", nil))
	if img.Code != 200 || img.Header().Get("Content-Type") != "image/jpeg" || img.Header().Get("Cache-Control") != "no-store" || img.Body.Len() == 0 {
		t.Fatalf("image: %d %v", img.Code, img.Header())
	}
	if rec, _ = call(app, http.MethodDelete, "/api/v1/cv-photo", nil); rec.Code != 200 {
		t.Fatalf("delete: %d", rec.Code)
	}
	if rec, _ = call(app, http.MethodGet, "/api/v1/cv-photo/image", nil); rec.Code != 404 {
		t.Fatalf("after delete: %d", rec.Code)
	}
}
