package careerprofile

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	dto_response "rextra-backend/internal/dto/response"

	"github.com/gin-gonic/gin"
)

type fakePersonas struct {
	persona *dto_response.GetPersonaResponse
}

func (f fakePersonas) Get(_ context.Context, _ string) (*dto_response.GetPersonaResponse, error) {
	return f.persona, nil
}

func builderWithEducation(done bool) *dto_response.GetPersonaResponse {
	return &dto_response.GetPersonaResponse{
		PersonaType: "builder",
		Missions:    []dto_response.PersonaMission{{Key: "education_saved", IsCompleted: done}},
	}
}

// recordedCall is what the fake AI received.
type recordedCall struct {
	method, path, query, auth, cookie, contentType string
	body                                           []byte
}

func fakeAI(t *testing.T, status int, body string) (*httptest.Server, *[]recordedCall) {
	t.Helper()
	calls := &[]recordedCall{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		*calls = append(*calls, recordedCall{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization"), r.Header.Get("Cookie"), r.Header.Get("Content-Type"), b})
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv, calls
}

// asUser stands in for Authenticate + OnlyAllow("USER").
func asUser(ctx *gin.Context) {
	ctx.Set("user_id", "11111111-1111-1111-1111-111111111111")
	ctx.Next()
}

func newEngine(ai AIClient, personas PersonaReader) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	Register(r, NewController(ai, personas), asUser)
	return r
}

func do(r *gin.Engine, method, target, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer tok123")
	req.Header.Set("Cookie", "session=secret")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func decode(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatalf("body %q: %v", w.Body.String(), err)
	}
	return m
}

func TestProxyForwardsBearerAndQuery(t *testing.T) {
	srv, calls := fakeAI(t, 200, `{}`)
	r := newEngine(NewHTTPAIClient(srv.URL, 0), fakePersonas{builderWithEducation(true)})

	do(r, "GET", "/api/v1/career-profile/ikigai/content/abc?x=1&y=2", "")
	do(r, "GET", "/api/v1/kenali-diri/history", "")

	if len(*calls) != 2 {
		t.Fatalf("calls: %d", len(*calls))
	}
	c := (*calls)[0]
	if c.path != "/api/v1/career-profile/ikigai/content/abc" || c.query != "x=1&y=2" || c.auth != "Bearer tok123" {
		t.Fatalf("call: %+v", c)
	}
	if c.cookie != "" {
		t.Fatalf("cookie forwarded: %q", c.cookie)
	}
	if (*calls)[1].path != "/api/v1/history/" {
		t.Fatalf("history path: %q", (*calls)[1].path)
	}
}

func TestProxyPassesSuccessBodyUnchanged(t *testing.T) {
	body := `{"session_token":"s1","question_ids":[3,1,2],"weird":{"a":[1,"b"]}}`
	srv, calls := fakeAI(t, 200, body)
	r := newEngine(NewHTTPAIClient(srv.URL, 0), fakePersonas{})

	w := do(r, "POST", "/api/v1/career-profile/riasec/submit", `{"session_token":"s1"}`)

	if w.Code != 200 || w.Body.String() != body {
		t.Fatalf("got %d %q", w.Code, w.Body.String())
	}
	if c := (*calls)[0]; string(c.body) != `{"session_token":"s1"}` || c.contentType != "application/json" || c.method != "POST" {
		t.Fatalf("forwarded: %+v", c)
	}
}

func TestProxyNormalizesErrors(t *testing.T) {
	srv, _ := fakeAI(t, 402, `{"detail":{"error":"insufficient_tokens","message":"Token belum cukup","balance":2,"required":3}}`)
	r := newEngine(NewHTTPAIClient(srv.URL, 0), fakePersonas{})

	w := do(r, "POST", "/api/v1/career-profile/ikigai/start", `{"session_token":"s1"}`)

	m := decode(t, w)
	if w.Code != 402 || m["error"] != "insufficient_tokens" || m["error_code"] != "AI402" {
		t.Fatalf("got %d %v", w.Code, m)
	}
}

func TestStartSetsPersonaFromDB(t *testing.T) {
	srv, calls := fakeAI(t, 200, `{"session_token":"s1"}`)
	r := newEngine(NewHTTPAIClient(srv.URL, 0), fakePersonas{builderWithEducation(true)})

	w := do(r, "POST", "/api/v1/career-profile/fit-check/start", `{"persona_type":"ACHIEVER","target_profession_id":7}`)

	if w.Code != 200 {
		t.Fatalf("status %d %s", w.Code, w.Body.String())
	}
	var sent map[string]any
	json.Unmarshal((*calls)[0].body, &sent)
	if sent["persona_type"] != "BUILDER" || sent["target_profession_id"] != float64(7) {
		t.Fatalf("sent %v", sent)
	}
	if (*calls)[0].path != "/api/v1/career-profile/fit-check/start" {
		t.Fatalf("path %q", (*calls)[0].path)
	}
}

func TestStartAcceptsEmptyBody(t *testing.T) {
	srv, calls := fakeAI(t, 200, `{}`)
	r := newEngine(NewHTTPAIClient(srv.URL, 0), fakePersonas{builderWithEducation(true)})

	w := do(r, "POST", "/api/v1/career-profile/recommendation/start", "")

	var sent map[string]any
	json.Unmarshal((*calls)[0].body, &sent)
	if w.Code != 200 || sent["persona_type"] != "BUILDER" {
		t.Fatalf("status %d sent %v", w.Code, sent)
	}
}

func TestStartRequiresPersona(t *testing.T) {
	srv, calls := fakeAI(t, 200, `{}`)
	r := newEngine(NewHTTPAIClient(srv.URL, 0), fakePersonas{nil})

	w := do(r, "POST", "/api/v1/career-profile/recommendation/start", `{}`)

	if m := decode(t, w); w.Code != 403 || m["error"] != "persona_required" {
		t.Fatalf("got %d %v", w.Code, m)
	}
	if len(*calls) != 0 {
		t.Fatal("AI was called")
	}
}

func TestStartRequiresEducationMission(t *testing.T) {
	srv, calls := fakeAI(t, 200, `{}`)
	r := newEngine(NewHTTPAIClient(srv.URL, 0), fakePersonas{builderWithEducation(false)})

	w := do(r, "POST", "/api/v1/career-profile/recommendation/start", `{}`)

	if m := decode(t, w); w.Code != 403 || m["error"] != "education_required" || m["message"] != "Simpan data pendidikanmu di Jejak Studi dulu." {
		t.Fatalf("got %d %v", w.Code, m)
	}
	if len(*calls) != 0 {
		t.Fatal("AI was called")
	}
}

func TestUnlistedPathIs404(t *testing.T) {
	srv, calls := fakeAI(t, 200, `{}`)
	r := newEngine(NewHTTPAIClient(srv.URL, 0), fakePersonas{})

	for _, p := range []string{"/api/v1/career-profile/admin/anything", "/api/v1/career-profile/ikigai/submit-with-clicks"} {
		if w := do(r, "GET", p, ""); w.Code != 404 {
			t.Fatalf("%s: %d", p, w.Code)
		}
	}
	if len(*calls) != 0 {
		t.Fatal("AI was called")
	}
}

func TestAIDownIs502(t *testing.T) {
	srv, _ := fakeAI(t, 200, `{}`)
	url := srv.URL
	srv.Close()
	r := newEngine(NewHTTPAIClient(url, 0), fakePersonas{})

	w := do(r, "GET", "/api/v1/career-profile/riasec/questions", "")

	if m := decode(t, w); w.Code != 502 || m["message"] != "Layanan Kenali Diri sedang tidak bisa dihubungi. Coba lagi sebentar." {
		t.Fatalf("got %d %v", w.Code, m)
	}
}

func TestNoAIURLIs503(t *testing.T) {
	r := newEngine(nil, fakePersonas{builderWithEducation(true)})

	for _, p := range []string{"/api/v1/career-profile/riasec/questions", "/api/v1/kenali-diri/history"} {
		w := do(r, "GET", p, "")
		if m := decode(t, w); w.Code != 503 || m["message"] != "Layanan Kenali Diri belum dikonfigurasi." {
			t.Fatalf("%s: %d %v", p, w.Code, m)
		}
	}
}

func TestRiasecResultIsForwarded(t *testing.T) {
	srv, calls := fakeAI(t, 200, `{"scores":{}}`)
	r := newEngine(NewHTTPAIClient(srv.URL, 0), fakePersonas{})

	w := do(r, "GET", "/api/v1/career-profile/riasec/result/abc", "")

	if w.Code != 200 || len(*calls) != 1 || (*calls)[0].path != "/api/v1/career-profile/riasec/result/abc" {
		t.Fatalf("status %d calls %+v", w.Code, *calls)
	}
}
