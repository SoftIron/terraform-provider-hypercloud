package client

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func makeJWT(t *testing.T, exp int64) string {
	t.Helper()
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payloadJSON, _ := json.Marshal(map[string]any{"exp": exp})
	payload := base64.RawURLEncoding.EncodeToString(payloadJSON)
	return header + "." + payload + ".signature"
}

func TestJWTExpiry(t *testing.T) {
	want := time.Now().Add(time.Hour).Unix()
	got := jwtExpiry(makeJWT(t, want))
	if got.Unix() != want {
		t.Fatalf("jwtExpiry = %d, want %d", got.Unix(), want)
	}

	if !jwtExpiry("not-a-jwt").IsZero() {
		t.Error("expected zero time for non-JWT token")
	}
	if !jwtExpiry("a.b.c").IsZero() {
		t.Error("expected zero time for undecodable token")
	}
}

func TestBasicAuthHeader(t *testing.T) {
	got := basicAuthHeader("alice", "s3cret")
	const want = "Basic YWxpY2U6czNjcmV0"
	if got != want {
		t.Fatalf("basicAuthHeader = %q, want %q", got, want)
	}
}

func TestLoginSendsBasicAuthAndCachesToken(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/manifold-api/login" {
			t.Errorf("unexpected login path %q", r.URL.Path)
		}
		if r.Method != http.MethodGet {
			t.Errorf("login should be GET, got %s", r.Method)
		}
		gotAuth = r.Header.Get("Authorization")
		_ = json.NewEncoder(w).Encode(LoginResponse{Token: makeJWT(t, time.Now().Add(time.Hour).Unix())})
	}))
	defer srv.Close()

	c, err := New(Config{Endpoint: srv.URL, Username: "bob", Password: "pw"})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Login(context.Background()); err != nil {
		t.Fatalf("Login: %v", err)
	}
	if !strings.HasPrefix(gotAuth, "Basic ") {
		t.Errorf("expected Basic auth header, got %q", gotAuth)
	}
	if c.token == "" {
		t.Error("token was not cached")
	}
	if c.expiry.IsZero() {
		t.Error("expiry was not set")
	}
}

func TestLoginErrorIsNormalised(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]string{"message": "bad credentials"})
	}))
	defer srv.Close()

	c, _ := New(Config{Endpoint: srv.URL, Username: "x", Password: "y"})
	err := c.Login(context.Background())
	if err == nil {
		t.Fatal("expected error")
	}
	var apiErr *APIError
	if !asAPIError(err, &apiErr) {
		t.Fatalf("expected *APIError, got %T", err)
	}
	if apiErr.StatusCode != http.StatusUnauthorized || apiErr.Message != "bad credentials" {
		t.Errorf("unexpected APIError %+v", apiErr)
	}
}

func TestEnsureTokenRefreshesNearExpiry(t *testing.T) {
	var logins int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&logins, 1)
		_ = json.NewEncoder(w).Encode(LoginResponse{Token: makeJWT(t, time.Now().Add(time.Hour).Unix())})
	}))
	defer srv.Close()

	c, _ := New(Config{Endpoint: srv.URL, Username: "x", Password: "y"})

	// First ensureToken logs in.
	if err := c.ensureToken(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Token still valid -> no second login.
	if err := c.ensureToken(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := atomic.LoadInt32(&logins); got != 1 {
		t.Fatalf("expected 1 login while token valid, got %d", got)
	}

	// Force the cached token to appear near-expiry -> re-login.
	c.mu.Lock()
	c.expiry = time.Now().Add(tokenRefreshWindow / 2)
	c.mu.Unlock()
	if err := c.ensureToken(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := atomic.LoadInt32(&logins); got != 2 {
		t.Fatalf("expected re-login near expiry, got %d logins", got)
	}
}

func TestUnauthorizedTriggersReauthAndSingleRetry(t *testing.T) {
	var logins, dataCalls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/login") {
			atomic.AddInt32(&logins, 1)
			_ = json.NewEncoder(w).Encode(LoginResponse{Token: makeJWT(t, time.Now().Add(time.Hour).Unix())})
			return
		}
		// First data call: 401. Second: 200.
		if atomic.AddInt32(&dataCalls, 1) == 1 {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(SystemVersionResponse{Version: "9.9"})
	}))
	defer srv.Close()

	c, _ := New(Config{Endpoint: srv.URL, Username: "x", Password: "y"})
	ver, err := c.SystemVersion(context.Background())
	if err != nil {
		t.Fatalf("SystemVersion: %v", err)
	}
	if ver.Version != "9.9" {
		t.Errorf("version = %q, want 9.9", ver.Version)
	}
	if got := atomic.LoadInt32(&dataCalls); got != 2 {
		t.Errorf("expected exactly one retry (2 data calls), got %d", got)
	}
	// One initial login (ensureToken) + one re-auth on 401.
	if got := atomic.LoadInt32(&logins); got != 2 {
		t.Errorf("expected 2 logins (initial + re-auth), got %d", got)
	}
}
