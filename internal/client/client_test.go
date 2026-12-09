package client

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// newTestClient returns a client wired to srv with a pre-seeded valid token so
// individual handlers do not need to implement /login (unless the test wants
// to exercise auth).
func newTestClient(t *testing.T, srv *httptest.Server) *Client {
	t.Helper()
	c, err := New(Config{Endpoint: srv.URL, Username: "u", Password: "p"})
	if err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	c.token = "seed-token"
	c.expiry = time.Now().Add(time.Hour)
	c.mu.Unlock()
	return c
}

func TestErrorNormalisationRawBodyFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("plain text boom"))
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	_, err := c.SystemVersion(context.Background())
	var apiErr *APIError
	if !asAPIError(err, &apiErr) {
		t.Fatalf("expected *APIError, got %T", err)
	}
	if apiErr.StatusCode != 500 || !strings.Contains(apiErr.Body, "plain text boom") {
		t.Errorf("unexpected error: %+v", apiErr)
	}
}

func TestErrorNormalisationRedactsSecrets(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"failed with Authorization: Bearer abc123 and password=secret"}`))
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	_, err := c.SystemVersion(context.Background())
	if err == nil {
		t.Fatal("expected API error")
	}
	if strings.Contains(err.Error(), "abc123") || strings.Contains(err.Error(), "secret") {
		t.Fatalf("error leaked secret material: %v", err)
	}
	if !strings.Contains(err.Error(), "<redacted>") {
		t.Fatalf("error did not include redaction marker: %v", err)
	}
}

func TestNewRejectsInvalidEndpoint(t *testing.T) {
	if _, err := New(Config{Endpoint: "https://"}); err == nil {
		t.Fatal("expected invalid endpoint error")
	}
	if _, err := New(Config{Endpoint: "ftp://example.com"}); err == nil {
		t.Fatal("expected unsupported scheme error")
	}
}

func TestClientDoesNotFollowRedirects(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	_, err := c.SystemVersion(context.Background())
	var apiErr *APIError
	if !asAPIError(err, &apiErr) {
		t.Fatalf("expected redirect response to surface as *APIError, got %T: %v", err, err)
	}
	if apiErr.StatusCode != http.StatusFound {
		t.Fatalf("status = %d, want 302", apiErr.StatusCode)
	}
}

func TestIsNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	_, err := c.GetInstance(context.Background(), 123)
	if !IsNotFound(err) {
		t.Fatalf("expected IsNotFound, got %v", err)
	}
}

func TestMalformedJSONResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("{not valid json"))
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	_, err := c.SystemVersion(context.Background())
	if err == nil || !strings.Contains(err.Error(), "decoding") {
		t.Fatalf("expected decode error, got %v", err)
	}
}

func TestInstantiateTemplateBodyAndPath(t *testing.T) {
	var gotPath, gotMethod string
	var gotBody InstantiateTemplateRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotMethod = r.Method
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &gotBody)
		_ = json.NewEncoder(w).Encode(InstantiateTemplateResponse{Instance: 4242})
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	id, err := c.InstantiateTemplate(context.Background(), 4321, InstantiateTemplateRequest{
		Name: "demo", Data: "CPU = \"2\"\n", DiskCopy: true, Hold: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	if id != 4242 {
		t.Errorf("instance id = %d, want 4242", id)
	}
	if gotMethod != http.MethodPatch {
		t.Errorf("method = %s, want PATCH", gotMethod)
	}
	if gotPath != "/manifold-api/v3-preview/cloud/template/4321/instantiate" {
		t.Errorf("unexpected path %q", gotPath)
	}
	if gotBody.Name != "demo" || !gotBody.DiskCopy || gotBody.Hold {
		t.Errorf("unexpected body %+v", gotBody)
	}
}

// A misrouted list request must not read as an empty collection: on 2.6.16 the
// slashed security-group path answers 200 with the product banner, so it has to
// fail loudly instead of reporting "there are no security groups".
func TestListSecurityGroupsBannerIsError(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = w.Write([]byte(`{"product_name":"HyperCloud","product_release":"2.6.16-HyperCloud"}`))
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	_, err := c.ListSecurityGroups(context.Background())
	if err == nil {
		t.Fatal("expected an error from a banner body, got nil")
	}
	if !strings.Contains(err.Error(), "security_group") {
		t.Errorf("error = %q, want it to mention the security_group collection", err)
	}
	if gotPath != "/manifold-api/v3-preview/cloud/security-group" {
		t.Errorf("path = %q, want no trailing slash", gotPath)
	}
}

func TestWaitForInstanceStablePollsToActive(t *testing.T) {
	pollInterval = time.Millisecond
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		state := StatePending
		if n >= 3 {
			state = StateActive
		}
		_ = json.NewEncoder(w).Encode(InstanceResponse{Instance: Instance{ID: 7, Name: "vm", State: newVMState(state)}})
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	inst, err := c.WaitForInstanceStable(context.Background(), 7)
	if err != nil {
		t.Fatal(err)
	}
	if inst.State.Code() != StateActive {
		t.Errorf("final state = %d, want ACTIVE", inst.State.Code())
	}
	if atomic.LoadInt32(&calls) < 3 {
		t.Errorf("expected at least 3 polls, got %d", calls)
	}
}

func TestWaitForInstanceStableFailsOnTerminalState(t *testing.T) {
	pollInterval = time.Millisecond
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(InstanceResponse{Instance: Instance{ID: 7, State: newVMState(StateCloningFailure)}})
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	_, err := c.WaitForInstanceStable(context.Background(), 7)
	if err == nil || !strings.Contains(err.Error(), "terminal state") {
		t.Fatalf("expected terminal-state error, got %v", err)
	}
}

func TestWaitForInstanceGoneOn404(t *testing.T) {
	pollInterval = time.Millisecond
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&calls, 1) >= 2 {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(InstanceResponse{Instance: Instance{ID: 7, State: newVMState(StateActive)}})
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	if err := c.WaitForInstanceGone(context.Background(), 7); err != nil {
		t.Fatalf("WaitForInstanceGone: %v", err)
	}
}

func TestInstanceActionPathAndBody(t *testing.T) {
	var gotPath, gotAction string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		var body SetInstanceActionRequest
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		gotAction = body.Action
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	if err := c.InstanceAction(context.Background(), 7, "terminate"); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/manifold-api/v3-preview/cloud/instance/7/action" {
		t.Errorf("unexpected path %q", gotPath)
	}
	if gotAction != "terminate" {
		t.Errorf("action = %q, want terminate", gotAction)
	}
}

func TestListHostsViaClusters(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/cluster"):
			_ = json.NewEncoder(w).Encode(map[string]any{"cluster": []Cluster{{ID: 0, Name: "default", Hosts: flexInts{1, 2}}}})
		case strings.HasSuffix(r.URL.Path, "/host/1"):
			_ = json.NewEncoder(w).Encode(HostResponse{Host: Host{ID: 1, Name: "h1"}})
		case strings.HasSuffix(r.URL.Path, "/host/2"):
			_ = json.NewEncoder(w).Encode(HostResponse{Host: Host{ID: 2, Name: "h2"}})
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	hosts, err := c.ListHosts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(hosts) != 2 || hosts[0].Name != "h1" || hosts[1].Name != "h2" {
		t.Fatalf("unexpected hosts %+v", hosts)
	}
}

func TestIPAddressesExtraction(t *testing.T) {
	inst := &Instance{Template: Template{
		"NIC": []any{
			map[string]any{"NETWORK_ID": "3", "IP": "10.0.0.5"},
			map[string]any{"IP": "10.0.0.6", "IP6": "2001:db8::1"},
		},
	}}
	got := inst.IPAddresses()
	want := map[string]bool{"10.0.0.5": true, "10.0.0.6": true, "2001:db8::1": true}
	if len(got) != 3 {
		t.Fatalf("got %v", got)
	}
	for _, ip := range got {
		if !want[ip] {
			t.Errorf("unexpected ip %q", ip)
		}
	}

	// Single-object NIC form.
	inst2 := &Instance{Template: Template{"NIC": map[string]any{"IP": "192.168.1.1"}}}
	if ips := inst2.IPAddresses(); len(ips) != 1 || ips[0] != "192.168.1.1" {
		t.Errorf("single NIC extraction failed: %v", ips)
	}
}
