package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	jwtutil "github.com/logicbuilders/flood-evacuation-backend/pkg/jwt"
)

func init() {
	gin.SetMode(gin.TestMode)
	_ = jwtutil.Init("test-secret-test-secret-test-secret-12345")
}

func serve(h gin.HandlerFunc, mw ...gin.HandlerFunc) *gin.Engine {
	r := gin.New()
	r.Use(mw...)
	r.Any("/x", h)
	return r
}

func ok(c *gin.Context) { c.String(http.StatusOK, "ok") }

func request(r *gin.Engine, method string, headers map[string]string, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/x", strings.NewReader(body))
	req.RemoteAddr = "203.0.113.9:1234"
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestCORSAllowsDeleteAndPreflight(t *testing.T) {
	r := serve(ok, CORS("*"))
	w := request(r, http.MethodOptions, nil, "")
	if w.Code != http.StatusNoContent {
		t.Fatalf("preflight should be 204, got %d", w.Code)
	}
	if !strings.Contains(w.Header().Get("Access-Control-Allow-Methods"), "DELETE") {
		t.Fatalf("DELETE must be allowed, got %q", w.Header().Get("Access-Control-Allow-Methods"))
	}
	if w.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatal("expected wildcard origin")
	}
}

func TestCORSOriginList(t *testing.T) {
	r := serve(ok, CORS("https://a.example, https://b.example"))
	if got := request(r, http.MethodGet, map[string]string{"Origin": "https://b.example"}, "").Header().Get("Access-Control-Allow-Origin"); got != "https://b.example" {
		t.Fatalf("listed origin should be echoed, got %q", got)
	}
	if got := request(r, http.MethodGet, map[string]string{"Origin": "https://evil.example"}, "").Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("unlisted origin must not be allowed, got %q", got)
	}
}

func TestAuthRequiresAValidAdminToken(t *testing.T) {
	r := serve(ok, RequireAuth(), RequireRole("ADMIN"))

	if w := request(r, http.MethodGet, nil, ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("no token: expected 401, got %d", w.Code)
	}
	if w := request(r, http.MethodGet, map[string]string{"Authorization": "Bearer garbage"}, ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("bad token: expected 401, got %d", w.Code)
	}

	admin, _ := jwtutil.GenerateToken("u1", "ADMIN")
	if w := request(r, http.MethodGet, map[string]string{"Authorization": "Bearer " + admin}, ""); w.Code != http.StatusOK {
		t.Fatalf("admin token: expected 200, got %d", w.Code)
	}

	public, _ := jwtutil.GenerateToken("u2", "PUBLIC")
	if w := request(r, http.MethodGet, map[string]string{"Authorization": "Bearer " + public}, ""); w.Code != http.StatusForbidden {
		t.Fatalf("non-admin token: expected 403, got %d", w.Code)
	}
}

func TestRateLimitBlocksTheNthPlusOneRequest(t *testing.T) {
	r := serve(ok, RateLimit(3, time.Minute))
	for i := 1; i <= 3; i++ {
		if w := request(r, http.MethodGet, nil, ""); w.Code != http.StatusOK {
			t.Fatalf("request %d should pass, got %d", i, w.Code)
		}
	}
	w := request(r, http.MethodGet, nil, "")
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" {
		t.Fatalf("expected 429 with Retry-After, got %d", w.Code)
	}
}

func TestMaxBodyRejectsLargeBodies(t *testing.T) {
	r := serve(func(c *gin.Context) {
		var v map[string]string
		if err := c.ShouldBindJSON(&v); err != nil {
			c.String(http.StatusBadRequest, "bad")
			return
		}
		c.String(http.StatusOK, "ok")
	}, MaxBody(32))

	if w := request(r, http.MethodPost, map[string]string{"Content-Type": "application/json"}, `{"a":"b"}`); w.Code != http.StatusOK {
		t.Fatalf("small body should pass, got %d", w.Code)
	}
	big := `{"a":"` + strings.Repeat("x", 200) + `"}`
	if w := request(r, http.MethodPost, map[string]string{"Content-Type": "application/json"}, big); w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("large body should be 413, got %d", w.Code)
	}
}
