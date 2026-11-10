package router_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/labstack/echo/v4"
	"github.com/sirupsen/logrus"

	"github.com/swathikrish753/ecommerce/services/gateway/internal/auth"
	"github.com/swathikrish753/ecommerce/services/gateway/internal/router"
)

const secret = "test-secret"

// echoUpstream replies with the path and identity header it received.
func echoUpstream(t *testing.T) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{
			"path":    r.URL.Path,
			"user":    r.Header.Get(router.UserHeader),
			"reqid":   r.Header.Get(echo.HeaderXRequestID),
			"fwd_for": r.Header.Get("X-Forwarded-For"),
		})
	}))
	t.Cleanup(s.Close)
	return s
}

func newGateway(t *testing.T, rps float64, burst int) *echo.Echo {
	t.Helper()
	up := echoUpstream(t)
	e := echo.New()
	log := logrus.NewEntry(logrus.New())
	err := router.Register(e, router.Config{
		AuthURL: up.URL, CatalogURL: up.URL, CartURL: up.URL,
		JWTSecret: secret, RateLimitRPS: rps, RateLimitBurst: burst,
		CORSOrigins: []string{"http://localhost:3000"},
	}, log)
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	return e
}

func token(t *testing.T, method jwt.SigningMethod, key any, claims jwt.RegisteredClaims) string {
	t.Helper()
	s, err := jwt.NewWithClaims(method, claims).SignedString(key)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	return s
}

func validClaims(sub string) jwt.RegisteredClaims {
	return jwt.RegisteredClaims{
		Subject:   sub,
		Issuer:    auth.Issuer,
		IssuedAt:  jwt.NewNumericDate(time.Now()),
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
	}
}

func do(e *echo.Echo, method, path, bearer string, hdr map[string]string) (*httptest.ResponseRecorder, map[string]string) {
	req := httptest.NewRequest(method, path, nil)
	if bearer != "" {
		req.Header.Set(echo.HeaderAuthorization, "Bearer "+bearer)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	body, _ := io.ReadAll(rec.Body)
	out := map[string]string{}
	_ = json.Unmarshal(body, &out)
	return rec, out
}

func TestCart_RequiresToken(t *testing.T) {
	e := newGateway(t, 100, 100)
	rec, _ := do(e, http.MethodGet, "/cart", "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("want 401, got %d", rec.Code)
	}
}

func TestCart_ValidTokenInjectsUserID(t *testing.T) {
	e := newGateway(t, 100, 100)
	tok := token(t, jwt.SigningMethodHS256, []byte(secret), validClaims("user-42"))
	rec, got := do(e, http.MethodGet, "/cart/items/A-1", tok, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d", rec.Code)
	}
	if got["user"] != "user-42" || got["path"] != "/cart/items/A-1" {
		t.Fatalf("upstream saw %+v", got)
	}
}

func TestSpoofedUserHeaderIsStripped(t *testing.T) {
	e := newGateway(t, 100, 100)
	// Public route: no token, but the client tries to claim an identity.
	_, got := do(e, http.MethodGet, "/products", "", map[string]string{router.UserHeader: "victim"})
	if got["user"] != "" {
		t.Fatalf("spoofed header reached upstream: %q", got["user"])
	}
	// Authenticated route: the token's sub wins over the spoofed header.
	tok := token(t, jwt.SigningMethodHS256, []byte(secret), validClaims("me"))
	_, got = do(e, http.MethodGet, "/cart", tok, map[string]string{router.UserHeader: "victim"})
	if got["user"] != "me" {
		t.Fatalf("want user me, got %q", got["user"])
	}
}

func TestRejectsBadTokens(t *testing.T) {
	e := newGateway(t, 100, 100)

	expired := validClaims("u")
	expired.ExpiresAt = jwt.NewNumericDate(time.Now().Add(-time.Hour))

	wrongIss := validClaims("u")
	wrongIss.Issuer = "someone-else"

	noExp := validClaims("u")
	noExp.ExpiresAt = nil

	cases := map[string]string{
		"garbage":      "not.a.jwt",
		"wrong secret": token(t, jwt.SigningMethodHS256, []byte("other"), validClaims("u")),
		"expired":      token(t, jwt.SigningMethodHS256, []byte(secret), expired),
		"wrong issuer": token(t, jwt.SigningMethodHS256, []byte(secret), wrongIss),
		"no exp":       token(t, jwt.SigningMethodHS256, []byte(secret), noExp),
		"alg none":     token(t, jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, validClaims("u")),
		"empty sub":    token(t, jwt.SigningMethodHS256, []byte(secret), validClaims("")),
	}
	for name, tok := range cases {
		t.Run(name, func(t *testing.T) {
			rec, _ := do(e, http.MethodGet, "/cart", tok, nil)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("want 401, got %d", rec.Code)
			}
		})
	}
}

func TestPublicAndProtectedCatalogRoutes(t *testing.T) {
	e := newGateway(t, 100, 100)
	if rec, _ := do(e, http.MethodGet, "/products/abc", "", nil); rec.Code != http.StatusOK {
		t.Fatalf("GET product should be public, got %d", rec.Code)
	}
	if rec, _ := do(e, http.MethodPost, "/products", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("POST product should need a token, got %d", rec.Code)
	}
}

func TestAuthPrefixIsStripped(t *testing.T) {
	e := newGateway(t, 100, 100)
	rec, got := do(e, http.MethodPost, "/auth/login", "", nil)
	if rec.Code != http.StatusOK || got["path"] != "/login" {
		t.Fatalf("want /login upstream, got %d %+v", rec.Code, got)
	}
}

func TestRateLimit(t *testing.T) {
	e := newGateway(t, 1, 3) // bucket of 3, refills 1/s
	codes := []int{}
	for i := 0; i < 5; i++ {
		// A fresh fake X-Forwarded-For each time must not buy a fresh bucket.
		rec, _ := do(e, http.MethodGet, "/products", "", map[string]string{"X-Forwarded-For": fmt.Sprintf("10.0.0.%d", i)})
		codes = append(codes, rec.Code)
	}
	if codes[0] != 200 || codes[2] != 200 || codes[3] != http.StatusTooManyRequests {
		t.Fatalf("unexpected codes %v", codes)
	}
}

func TestUpstreamDownReturns502(t *testing.T) {
	e := echo.New()
	err := router.Register(e, router.Config{
		AuthURL: "http://127.0.0.1:1", CatalogURL: "http://127.0.0.1:1", CartURL: "http://127.0.0.1:1",
		JWTSecret: secret, RateLimitRPS: 100, RateLimitBurst: 100,
	}, logrus.NewEntry(logrus.New()))
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if rec, _ := do(e, http.MethodGet, "/products", "", nil); rec.Code != http.StatusBadGateway {
		t.Fatalf("want 502, got %d", rec.Code)
	}
}

func TestCORSPreflight(t *testing.T) {
	e := newGateway(t, 100, 100)
	rec, _ := do(e, http.MethodOptions, "/cart", "", map[string]string{
		"Origin":                        "http://localhost:3000",
		"Access-Control-Request-Method": "POST",
	})
	if rec.Code != http.StatusNoContent || rec.Header().Get("Access-Control-Allow-Origin") != "http://localhost:3000" {
		t.Fatalf("preflight failed: %d %v", rec.Code, rec.Header())
	}
}
