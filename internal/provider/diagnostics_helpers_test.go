package provider

// Test servers used by the diagnostic tests. They exist to drive the client
// into the specific failure modes the diagnostics are supposed to explain —
// rejected credentials, an untrusted certificate — through the real transport,
// so what is asserted is what a user would actually get.

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/softiron/terraform-provider-hypercloud/internal/client"
)

func newTestClient(t *testing.T, endpoint string) *client.Client {
	t.Helper()
	c, err := client.New(client.Config{
		Endpoint: endpoint,
		Username: "u",
		Password: "p",
		Timeout:  5 * time.Second,
	})
	if err != nil {
		t.Fatalf("building client: %v", err)
	}
	return c
}

// loginServer serves a working login until rejectAll is called, after which
// every request — including login — returns 401. That is the shape of a
// credential rotated mid-run.
type loginServer struct {
	*httptest.Server
	rejecting atomic.Bool
}

func (s *loginServer) rejectAll() { s.rejecting.Store(true) }

func newFailingLoginServer(t *testing.T) *loginServer {
	t.Helper()
	s := &loginServer{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.rejecting.Load() {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"invalid credentials"}`))
			return
		}
		if strings.HasSuffix(r.URL.Path, "/login") {
			_ = json.NewEncoder(w).Encode(client.LoginResponse{Token: "test-token"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{})
	}))
	t.Cleanup(s.Close)
	return s
}

// newSelfSignedTLSServer serves HTTPS with a certificate signed by nobody, so a
// client with verification enabled fails the way it would against a cluster
// using a private CA.
func newSelfSignedTLSServer(t *testing.T) *httptest.Server {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generating key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "hypercloud.test"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		DNSNames:     []string{"hypercloud.test", "localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("creating certificate: %v", err)
	}

	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{}`))
	}))
	srv.TLS = &tls.Config{
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}},
		MinVersion:   tls.VersionTLS12,
	}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv
}

// --- Validator and provider-configuration drivers ----------------------------

// validateString runs a string validator the way the framework does, so what is
// asserted is the diagnostic a user would see at plan time.
func validateString(t *testing.T, v validator.String, value string) diag.Diagnostics {
	t.Helper()
	var resp validator.StringResponse
	v.ValidateString(context.Background(), validator.StringRequest{
		Path:        path.Root("name"),
		ConfigValue: types.StringValue(value),
	}, &resp)
	return resp.Diagnostics
}

func validateFloat64(t *testing.T, v validator.Float64, value float64) diag.Diagnostics {
	t.Helper()
	var resp validator.Float64Response
	v.ValidateFloat64(context.Background(), validator.Float64Request{
		Path:        path.Root("cpu"),
		ConfigValue: types.Float64Value(value),
	}, &resp)
	return resp.Diagnostics
}

// configureProviderForTest drives provider Configure with an explicit
// configuration, isolated from the ambient HYPERCLOUD_* environment so a
// developer's own shell cannot mask a missing-credential test.
func configureProviderForTest(t *testing.T, endpoint, username, password, timeout string) diag.Diagnostics {
	t.Helper()
	for _, env := range []string{envEndpoint, envUsername, envPassword, envInsecure, envTimeout} {
		t.Setenv(env, "")
	}

	p := &hypercloudProvider{version: "test"}

	var schemaResp provider.SchemaResponse
	p.Schema(context.Background(), provider.SchemaRequest{}, &schemaResp)

	// tfsdk.Config is read-only, so the raw value is built directly from the
	// schema's type — the same shape Terraform would hand the provider.
	cfg := tfsdk.Config{
		Schema: schemaResp.Schema,
		Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(context.Background()),
			map[string]tftypes.Value{
				"endpoint":             tfString(endpoint),
				"username":             tfString(username),
				"password":             tfString(password),
				"insecure_skip_verify": tftypes.NewValue(tftypes.Bool, nil),
				"timeout":              tfString(timeout),
			}),
	}

	var resp provider.ConfigureResponse
	p.Configure(context.Background(), provider.ConfigureRequest{Config: cfg}, &resp)
	return resp.Diagnostics
}

// tfString maps an unset test input to a null attribute, which is what an
// omitted provider argument actually is.
func tfString(s string) tftypes.Value {
	if s == "" {
		return tftypes.NewValue(tftypes.String, nil)
	}
	return tftypes.NewValue(tftypes.String, s)
}

// newMethodNotAllowedServer answers every non-login request with a 405 carrying
// the given Allow header, reproducing an endpoint the cluster routes but does
// not offer the requested method on.
func newMethodNotAllowedServer(t *testing.T, allow string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/login") {
			_ = json.NewEncoder(w).Encode(client.LoginResponse{Token: "test-token"})
			return
		}
		if allow != "" {
			w.Header().Set("Allow", allow)
		}
		w.WriteHeader(http.StatusMethodNotAllowed)
		_, _ = w.Write([]byte(`{"error":"Method Not Allowed"}`))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}
