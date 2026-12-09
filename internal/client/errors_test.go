package client

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Manifold's error schema is {code, error, details[]}. The details array is
// where the server explains *why* it refused, so dropping it — as an earlier
// version did — threw away the most useful part of every rejection.
func TestNewAPIErrorKeepsCodeAndDetails(t *testing.T) {
	err := NewAPIError(http.MethodPost, "v3-preview/cloud/network", 400,
		[]byte(`{"code":2048,"error":"invalid template","details":["VN_MAD is required","BRIDGE is required"]}`))

	apiErr, ok := APIErrorFrom(err)
	if !ok {
		t.Fatalf("expected an *APIError, got %T", err)
	}
	if apiErr.Code != 2048 {
		t.Errorf("Code = %d, want 2048", apiErr.Code)
	}
	if apiErr.Message != "invalid template" {
		t.Errorf("Message = %q", apiErr.Message)
	}
	if len(apiErr.Details) != 2 {
		t.Fatalf("Details = %v, want 2 entries", apiErr.Details)
	}

	msg := apiErr.ServerMessage()
	for _, want := range []string{"invalid template", "VN_MAD is required", "BRIDGE is required"} {
		if !strings.Contains(msg, want) {
			t.Errorf("ServerMessage should contain %q, got:\n%s", want, msg)
		}
	}
}

// A body that is not the documented schema (an HTML error page from a proxy, a
// truncated response) must still yield a usable error rather than an empty one.
func TestNewAPIErrorWithUnparseableBody(t *testing.T) {
	err := NewAPIError(http.MethodGet, "v3-preview/cloud/network/42", 502,
		[]byte("<html><head><title>502 Bad Gateway</title></head></html>"))

	apiErr, _ := APIErrorFrom(err)
	if apiErr.Body == "" {
		t.Error("an unparseable body should be preserved verbatim")
	}
	if !strings.Contains(apiErr.ServerMessage(), "502 Bad Gateway") {
		t.Errorf("ServerMessage = %q", apiErr.ServerMessage())
	}
}

// A body with no usable content must report as empty, so callers can tell the
// difference between "the server explained itself" and "it did not" instead of
// rendering a blank quote block.
func TestNewAPIErrorWithEmptyBody(t *testing.T) {
	err := NewAPIError(http.MethodGet, "v3-preview/cloud/network/42", 500, nil)
	apiErr, _ := APIErrorFrom(err)
	if got := apiErr.ServerMessage(); got != "" {
		t.Errorf("ServerMessage = %q, want empty", got)
	}
}

// An oversized body is truncated by rune, not byte, so a non-ASCII object name
// at the cut point does not become mojibake in the rendered diagnostic.
func TestNewAPIErrorTruncatesOnRuneBoundaries(t *testing.T) {
	body := strings.Repeat("é", maxErrorBodyChars+50)
	err := NewAPIError(http.MethodGet, "v3-preview/cloud/image/1", 500, []byte(body))

	apiErr, _ := APIErrorFrom(err)
	if !strings.HasSuffix(apiErr.Body, "…") {
		t.Errorf("an oversized body should be marked as truncated, got %q", apiErr.Body)
	}
	if !utf8ValidString(apiErr.Body) {
		t.Error("truncation split a multi-byte rune")
	}
	if strings.Contains(apiErr.Body, "\ufffd") {
		t.Error("truncated body contains a replacement character")
	}
}

func utf8ValidString(s string) bool {
	for _, r := range s {
		if r == '\ufffd' {
			return false
		}
	}
	return true
}

// The status predicates are what let diagnostics say different things for
// different failures, so each must be true for exactly its own status.
func TestStatusPredicatesAreMutuallyExclusive(t *testing.T) {
	preds := map[string]func(error) bool{
		"notFound":         IsNotFound,
		"unauthorized":     IsUnauthorized,
		"forbidden":        IsForbidden,
		"conflict":         IsConflict,
		"rateLimited":      IsRateLimited,
		"methodNotAllowed": IsMethodNotAllowed,
		"badRequest":       IsBadRequest,
		"serverError":      IsServerError,
	}
	expected := map[int]string{
		400: "badRequest",
		401: "unauthorized",
		403: "forbidden",
		404: "notFound",
		405: "methodNotAllowed",
		409: "conflict",
		422: "badRequest",
		429: "rateLimited",
		500: "serverError",
		503: "serverError",
	}

	for status, want := range expected {
		err := NewAPIError(http.MethodGet, "p", status, []byte(`{"error":"x"}`))
		for name, pred := range preds {
			got := pred(err)
			if name == want && !got {
				t.Errorf("status %d: %s should be true", status, name)
			}
			if name != want && got {
				t.Errorf("status %d: %s should be false (expected only %s)", status, name, want)
			}
		}
	}
}

// Transport failures are not API errors; classifying one as a 4xx would send the
// user looking for a configuration mistake that does not exist.
func TestTransportErrorsAreNotAPIErrors(t *testing.T) {
	c := mustClient(t, "http://127.0.0.1:1")
	_, err := c.GetNetwork(context.Background(), 1)
	if err == nil {
		t.Fatal("expected a connection error")
	}
	if _, ok := APIErrorFrom(err); ok {
		t.Error("a refused connection is not an API error")
	}
	if !IsUnreachable(err) {
		t.Errorf("a refused connection should classify as unreachable: %v", err)
	}
	if IsBadRequest(err) || IsServerError(err) {
		t.Error("a transport failure must not classify as an HTTP status")
	}
}

// A 401 mid-session triggers one re-login. If that re-login is also rejected the
// error must be distinguishable from a plain 401, because the user-facing
// explanation differs: credentials that stopped working, not credentials that
// were never right.
func TestReauthFailureIsMarked(t *testing.T) {
	var rejecting bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rejecting {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/login") {
			_, _ = w.Write([]byte(`{"token":"t"}`))
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	c := mustClient(t, srv.URL)
	if err := c.Login(context.Background()); err != nil {
		t.Fatalf("initial login: %v", err)
	}
	rejecting = true

	_, err := c.GetNetwork(context.Background(), 1)
	if err == nil {
		t.Fatal("expected an error")
	}
	if !IsReauthFailure(err) {
		t.Errorf("a failed re-login should be marked as such, got %v", err)
	}

	// The underlying 401 must remain reachable for callers that want the body.
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusUnauthorized {
		t.Errorf("the underlying 401 should still be unwrappable, got %v", err)
	}
}

// --- Secret handling ---------------------------------------------------------

// Error text is printed to terminals and pasted into tickets. Whatever the
// server echoes back, nothing that could authenticate to the cluster may
// survive into an error message.
func TestErrorTextRedactsCredentials(t *testing.T) {
	const secret = "s3cr3t-value-abc123"

	bodies := []string{
		`{"error":"Authorization: Basic ` + secret + `"}`,
		`{"error":"Authorization: Bearer ` + secret + `"}`,
		`{"error":"bad request","details":["password: ` + secret + `"]}`,
		`{"error":"bad request","details":["\"access_token\": \"` + secret + `\""]}`,
		`{"error":"bad request","details":["refresh_token=` + secret + `"]}`,
		`plain text body with password=` + secret,
		`{"error":"rejected token eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJhZG1pbiJ9.` + secret + `"}`,
	}

	for _, body := range bodies {
		err := NewAPIError(http.MethodPost, "login", 401, []byte(body))
		if strings.Contains(err.Error(), secret) {
			t.Errorf("secret leaked from body %q:\n%s", body, err.Error())
		}
		apiErr, _ := APIErrorFrom(err)
		if strings.Contains(apiErr.ServerMessage(), secret) {
			t.Errorf("secret leaked via ServerMessage for body %q", body)
		}
	}
}

// The configured password must never reach an error message by any path, so a
// login rejection is checked end to end rather than only at the parsing layer.
func TestLoginFailureDoesNotEchoThePassword(t *testing.T) {
	const password = "fake-password-not-a-real-credential"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A server that unhelpfully reflects the request back at the client.
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"rejected ` + r.Header.Get("Authorization") + `"}`))
	}))
	defer srv.Close()

	c, err := New(Config{Endpoint: srv.URL, Username: "admin", Password: password})
	if err != nil {
		t.Fatalf("building client: %v", err)
	}

	loginErr := c.Login(context.Background())
	if loginErr == nil {
		t.Fatal("expected a login failure")
	}
	if strings.Contains(loginErr.Error(), password) {
		t.Errorf("password leaked into the login error:\n%s", loginErr.Error())
	}
	// The base64 Basic blob is just as sensitive as the password itself.
	if strings.Contains(loginErr.Error(), "Basic YWRtaW46") {
		t.Errorf("Basic auth header leaked into the login error:\n%s", loginErr.Error())
	}
}

// Credentials in the endpoint URL would be copied into the client's base URL and
// from there into debug logs and every request-scoped error, so they are
// refused at construction.
func TestEndpointRejectsEmbeddedCredentials(t *testing.T) {
	cases := []string{
		"https://admin:hunter2@hypercloud.example.com",
		"https://admin@hypercloud.example.com",
		"http://user:tr0ub4dor@10.0.0.1:8443",
	}
	for _, endpoint := range cases {
		_, err := New(Config{Endpoint: endpoint, Username: "u", Password: "p"})
		if err == nil {
			t.Errorf("endpoint %q should be rejected", endpoint)
			continue
		}
		for _, secret := range []string{"hunter2", "tr0ub4dor"} {
			if strings.Contains(err.Error(), secret) {
				t.Errorf("rejection of %q echoed a credential: %v", endpoint, err)
			}
		}
	}
}

func TestEndpointRejectsQueryAndFragment(t *testing.T) {
	for _, endpoint := range []string{
		"https://hypercloud.example.com?token=abc",
		"https://hypercloud.example.com#section",
	} {
		if _, err := New(Config{Endpoint: endpoint, Username: "u", Password: "p"}); err == nil {
			t.Errorf("endpoint %q should be rejected", endpoint)
		}
	}
}

// Endpoints users legitimately write must keep working; the tightened
// validation above must not reject a valid address.
func TestEndpointAcceptsUsualForms(t *testing.T) {
	for _, endpoint := range []string{
		"https://hypercloud.example.com",
		"hypercloud.example.com",
		"https://hypercloud.example.com:8443",
		"https://hypercloud.example.com/prefix",
		"http://10.0.0.1",
	} {
		if _, err := New(Config{Endpoint: endpoint, Username: "u", Password: "p"}); err != nil {
			t.Errorf("endpoint %q should be accepted: %v", endpoint, err)
		}
	}
}

func mustClient(t *testing.T, endpoint string) *Client {
	t.Helper()
	c, err := New(Config{Endpoint: endpoint, Username: "u", Password: "p"})
	if err != nil {
		t.Fatalf("building client: %v", err)
	}
	return c
}

// A 405 carries the one fact that makes it actionable in its Allow header, and
// the client threw every response header away until this was fixed. The test
// goes through a real response rather than constructing an APIError, because the
// plumbing from http.Response to APIError is the part that was missing.
func TestAllowHeaderIsCapturedOn405(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/login") {
			_, _ = w.Write([]byte(`{"token":"t"}`))
			return
		}
		w.Header().Set("Allow", "GET, PATCH")
		w.WriteHeader(http.StatusMethodNotAllowed)
		_, _ = w.Write([]byte(`{"error":"Method Not Allowed"}`))
	}))
	defer srv.Close()

	err := mustClient(t, srv.URL).DeleteSecurityGroup(context.Background(), 251)
	if err == nil {
		t.Fatal("expected a 405")
	}
	if !IsMethodNotAllowed(err) {
		t.Errorf("405 should classify as method-not-allowed, got %v", err)
	}
	// A 405 is not a rejection of the request contents, and must not be treated
	// as one — that is what sends a user to their configuration for a problem
	// that is not there.
	if IsBadRequest(err) {
		t.Error("a 405 must not classify as a bad request")
	}

	apiErr, _ := APIErrorFrom(err)
	if len(apiErr.Allow) != 2 || apiErr.Allow[0] != "GET" || apiErr.Allow[1] != "PATCH" {
		t.Errorf("Allow = %v, want [GET PATCH]", apiErr.Allow)
	}
}

// Not every server sends Allow, and an absent header must read as absent rather
// than as an empty list of accepted methods.
func TestAllowHeaderAbsentIsEmpty(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/login") {
			_, _ = w.Write([]byte(`{"token":"t"}`))
			return
		}
		w.WriteHeader(http.StatusMethodNotAllowed)
	}))
	defer srv.Close()

	err := mustClient(t, srv.URL).DeleteSecurityGroup(context.Background(), 251)
	apiErr, _ := APIErrorFrom(err)
	if len(apiErr.Allow) != 0 {
		t.Errorf("Allow = %v, want empty", apiErr.Allow)
	}
}

func TestParseAllowHeaderNormalises(t *testing.T) {
	h := http.Header{}
	h.Set("Allow", " get ,patch,  DELETE ")
	got := parseAllowHeader(h)
	want := []string{"GET", "PATCH", "DELETE"}
	if len(got) != len(want) {
		t.Fatalf("parseAllowHeader = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("parseAllowHeader = %v, want %v", got, want)
		}
	}
}
