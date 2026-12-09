// Package client is a thin, Terraform-friendly HTTP client for the SoftIron
// HyperCloud Manifold API. It handles Basic→Bearer login, in-memory token
// caching with proactive refresh, a single 401 re-auth-and-retry, and
// normalisation of API errors into a typed *APIError.
package client

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	// apiPrefix is the fixed Manifold base path (Swagger basePath).
	apiPrefix = "manifold-api"
	// apiV3 is the resource path family the provider standardises on.
	apiV3 = "v3-preview/cloud"

	defaultTimeout = 30 * time.Second
)

// Config holds the inputs required to build a Client.
type Config struct {
	Endpoint           string
	Username           string
	Password           string
	InsecureSkipVerify bool
	Timeout            time.Duration
	// UserAgent is sent on every request.
	UserAgent string
}

// Client is a stateful Manifold API client. It is safe for concurrent use.
type Client struct {
	baseURL    string
	username   string
	password   string
	userAgent  string
	httpClient *http.Client

	mu     sync.Mutex
	token  string
	expiry time.Time

	// now is overridable in tests; defaults to time.Now.
	now func() time.Time
}

// APIError is a normalised non-2xx response from the Manifold API.
type APIError struct {
	StatusCode int
	Method     string
	Path       string
	Message    string // server-provided message when available
	Body       string // raw body (truncated), used when Message is empty
	// Code is Manifold's own error code from the response body, which is
	// independent of the HTTP status and zero when the body carried none.
	Code int
	// Details are the server's supplementary explanation lines. Manifold uses
	// these to say *why* a request was rejected, so they are the most useful
	// part of an error body and are surfaced verbatim in diagnostics.
	Details []string
	// Allow lists the HTTP methods the endpoint does accept, from the response's
	// Allow header. RFC 9110 requires it on a 405, and it is the only thing that
	// makes a 405 actionable: it says what the route supports instead of what
	// was asked for.
	Allow []string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("hypercloud API %s %s: status %d: %s", e.Method, e.Path, e.StatusCode, e.ServerMessage())
}

// ServerMessage returns everything the server said about the failure, with the
// message line first and any detail lines after it. It is empty when the server
// supplied no usable body, which is the signal to callers that the provider
// genuinely does not know why the request failed.
func (e *APIError) ServerMessage() string {
	parts := make([]string, 0, len(e.Details)+1)
	if e.Message != "" {
		parts = append(parts, e.Message)
	} else if e.Body != "" {
		parts = append(parts, e.Body)
	}
	for _, d := range e.Details {
		if d = strings.TrimSpace(d); d != "" {
			parts = append(parts, d)
		}
	}
	return strings.Join(parts, "\n")
}

// APIErrorFrom extracts the *APIError from an error chain, reporting whether
// the failure came from the server at all (as opposed to the transport).
func APIErrorFrom(err error) (*APIError, bool) {
	var apiErr *APIError
	ok := asAPIError(err, &apiErr)
	return apiErr, ok
}

// hasStatus reports whether err is an API error whose status satisfies pred.
func hasStatus(err error, pred func(int) bool) bool {
	var apiErr *APIError
	if asAPIError(err, &apiErr) {
		return pred(apiErr.StatusCode)
	}
	return false
}

// IsNotFound reports whether the error is an API 404.
func IsNotFound(err error) bool {
	return hasStatus(err, func(s int) bool { return s == http.StatusNotFound })
}

// IsUnauthorized reports whether the error is an API 401 — the credentials were
// not accepted. Distinct from IsForbidden, which means they were.
func IsUnauthorized(err error) bool {
	return hasStatus(err, func(s int) bool { return s == http.StatusUnauthorized })
}

// IsForbidden reports whether the error is an API 403 — authentication
// succeeded but the account may not perform the operation.
func IsForbidden(err error) bool {
	return hasStatus(err, func(s int) bool { return s == http.StatusForbidden })
}

// IsConflict reports whether the error is an API 409 — the operation clashes
// with the object's current state or a dependency on it.
func IsConflict(err error) bool {
	return hasStatus(err, func(s int) bool { return s == http.StatusConflict })
}

// IsRateLimited reports whether the error is an API 429.
func IsRateLimited(err error) bool {
	return hasStatus(err, func(s int) bool { return s == http.StatusTooManyRequests })
}

// IsMethodNotAllowed reports whether the error is an API 405 — the endpoint
// exists but does not accept the method the provider used.
//
// This is deliberately not folded into IsBadRequest. A 405 is not a rejection of
// the request's contents: the address matched a route and the verb did not, so
// nothing in the user's configuration caused it and nothing they change will fix
// it. It means the provider and the deployed HyperCloud release disagree about
// the API.
func IsMethodNotAllowed(err error) bool {
	return hasStatus(err, func(s int) bool { return s == http.StatusMethodNotAllowed })
}

// IsBadRequest reports whether the error is a 4xx that means the request itself
// was malformed or rejected on its contents, rather than one of the specific
// conditions the other predicates name.
func IsBadRequest(err error) bool {
	return hasStatus(err, func(s int) bool {
		switch s {
		case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound,
			http.StatusMethodNotAllowed, http.StatusConflict, http.StatusTooManyRequests:
			return false
		}
		return s >= 400 && s < 500
	})
}

// IsServerError reports whether the error is an API 5xx — a failure on the
// HyperCloud side that the user's configuration did not cause.
func IsServerError(err error) bool {
	return hasStatus(err, func(s int) bool { return s >= 500 })
}

// IsReauthFailure reports whether the error is the specific case of a request
// that got a 401, triggered a re-login, and had the re-login rejected too. This
// means a session that was working has stopped working, which is a different
// user-facing problem from credentials that were never accepted.
func IsReauthFailure(err error) bool {
	for err != nil {
		if _, ok := err.(*reauthError); ok {
			return true
		}
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}

// reauthError marks a failure to re-authenticate after a mid-session 401.
type reauthError struct{ err error }

func (e *reauthError) Error() string { return "re-authentication after 401 failed: " + e.err.Error() }
func (e *reauthError) Unwrap() error { return e.err }

// IsTLSError reports whether the error is a TLS certificate verification
// failure, which needs a different remedy from every other connection problem.
func IsTLSError(err error) bool {
	var certErr *tls.CertificateVerificationError
	if errors.As(err, &certErr) {
		return true
	}
	var unknownAuthority x509.UnknownAuthorityError
	var hostname x509.HostnameError
	var invalid x509.CertificateInvalidError
	return errors.As(err, &unknownAuthority) || errors.As(err, &hostname) || errors.As(err, &invalid)
}

// IsUnreachable reports whether the error is a transport-level failure to reach
// the API at all: DNS, refused connection, or network timeout. A TLS
// verification failure is deliberately excluded — the host was reached.
func IsUnreachable(err error) bool {
	if err == nil || IsTLSError(err) {
		return false
	}
	if _, ok := APIErrorFrom(err); ok {
		return false
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return true
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr)
}

func asAPIError(err error, target **APIError) bool {
	for err != nil {
		if ae, ok := err.(*APIError); ok {
			*target = ae
			return true
		}
		type unwrapper interface{ Unwrap() error }
		u, ok := err.(unwrapper)
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}

// New builds a Client from a Config. It does not perform a login; the token is
// acquired lazily on the first request (or via Login).
func New(cfg Config) (*Client, error) {
	endpoint := strings.TrimSpace(cfg.Endpoint)
	if endpoint == "" {
		return nil, fmt.Errorf("endpoint must not be empty")
	}
	if strings.Contains(endpoint, "://") && !strings.HasPrefix(endpoint, "http://") && !strings.HasPrefix(endpoint, "https://") {
		return nil, fmt.Errorf("endpoint must use http or https")
	}
	if !strings.HasPrefix(endpoint, "http://") && !strings.HasPrefix(endpoint, "https://") {
		endpoint = "https://" + endpoint
	}
	parsedEndpoint, err := url.Parse(endpoint)
	if err != nil || parsedEndpoint.Scheme == "" || parsedEndpoint.Host == "" {
		return nil, fmt.Errorf("endpoint must be a valid http(s) URL or host")
	}
	if parsedEndpoint.Scheme != "http" && parsedEndpoint.Scheme != "https" {
		return nil, fmt.Errorf("endpoint must use http or https")
	}
	// Credentials in the URL would be carried into the client's baseURL, and
	// from there into debug logs and every request-scoped error message. Reject
	// the endpoint outright rather than trying to scrub it afterwards.
	if parsedEndpoint.User != nil {
		return nil, fmt.Errorf("endpoint must not embed credentials; supply them as the username and password arguments")
	}
	if parsedEndpoint.RawQuery != "" || parsedEndpoint.Fragment != "" {
		return nil, fmt.Errorf("endpoint must not include a query string or fragment")
	}
	endpoint = strings.TrimRight(endpoint, "/")

	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}

	transport := &http.Transport{
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: cfg.InsecureSkipVerify, //nolint:gosec // opt-in, lab/dev only
			MinVersion:         tls.VersionTLS12,
		},
	}

	return &Client{
		baseURL:   endpoint,
		username:  cfg.Username,
		password:  cfg.Password,
		userAgent: cfg.UserAgent,
		httpClient: &http.Client{
			Transport: transport,
			Timeout:   timeout,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		now: time.Now,
	}, nil
}

// url joins the base URL, the fixed prefix and a resource path.
func (c *Client) url(path string) string {
	return c.baseURL + "/" + apiPrefix + "/" + strings.TrimLeft(path, "/")
}

// v3 builds a full v3-preview/cloud path from a relative resource path.
func v3(format string, args ...any) string {
	return apiV3 + "/" + strings.TrimLeft(fmt.Sprintf(format, args...), "/")
}

// do performs an authenticated request, decoding a 2xx JSON body into out (when
// non-nil). It transparently handles token acquisition/refresh and a single
// 401 re-auth-and-retry. query is appended as URL query parameters.
func (c *Client) do(ctx context.Context, method, path string, query map[string]string, body, out any) error {
	if err := c.ensureToken(ctx); err != nil {
		return err
	}

	resp, err := c.send(ctx, method, path, query, body)
	if err != nil {
		return err
	}

	// On 401, re-authenticate once and retry exactly once.
	if resp.StatusCode == http.StatusUnauthorized {
		_ = resp.Body.Close()
		if err := c.Login(ctx); err != nil {
			return &reauthError{err: err}
		}
		resp, err = c.send(ctx, method, path, query, body)
		if err != nil {
			return err
		}
	}
	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if err != nil {
		return fmt.Errorf("reading response body: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return newAPIError(method, path, resp.StatusCode, raw, resp.Header)
	}

	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("decoding %s %s response: %w", method, path, err)
		}
	}
	return nil
}

// send issues a single HTTP request with the current bearer token. It does not
// retry; callers handle 401/refresh logic.
func (c *Client) send(ctx context.Context, method, path string, query map[string]string, body any) (*http.Response, error) {
	var reader io.Reader
	if body != nil {
		buf, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("encoding request body: %w", err)
		}
		reader = bytes.NewReader(buf)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.url(path), reader)
	if err != nil {
		return nil, fmt.Errorf("building request: %w", err)
	}

	if len(query) > 0 {
		q := req.URL.Query()
		for k, v := range query {
			q.Set(k, v)
		}
		req.URL.RawQuery = q.Encode()
	}

	c.mu.Lock()
	token := c.token
	c.mu.Unlock()

	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if c.userAgent != "" {
		req.Header.Set("User-Agent", c.userAgent)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w", method, path, err)
	}
	return resp, nil
}

// NewAPIError builds an APIError from a raw non-2xx response. The client uses
// it internally; it is exported so that tests elsewhere in the provider can
// construct API errors through the same parsing and redaction path real
// responses take, rather than hand-building APIError values that would skip it.
func NewAPIError(method, path string, status int, body []byte) error {
	return newAPIError(method, path, status, body, nil)
}

// maxErrorBodyChars caps an unparseable error body echoed into a diagnostic.
// Past this the body stops informing the reader and starts burying the rest of
// the message.
const maxErrorBodyChars = 512

// newAPIError extracts a server message from a JSON error body when possible.
// Manifold's error schema (manifold.ResponseError) is {code, error, details[]};
// `details` carries the server's own explanation of why the request was
// rejected, so it is kept rather than discarded in favour of the terser
// `error` line.
func newAPIError(method, path string, status int, raw []byte, header http.Header) error {
	ae := &APIError{StatusCode: status, Method: method, Path: path}
	ae.Allow = parseAllowHeader(header)
	var parsed struct {
		Message string   `json:"message"`
		Error   string   `json:"error"`
		Code    int      `json:"code"`
		Details []string `json:"details"`
	}
	if err := json.Unmarshal(raw, &parsed); err == nil {
		if parsed.Message != "" {
			ae.Message = sanitizeErrorText(parsed.Message)
		} else if parsed.Error != "" {
			ae.Message = sanitizeErrorText(parsed.Error)
		}
		ae.Code = parsed.Code
		for _, d := range parsed.Details {
			if d = strings.TrimSpace(d); d != "" {
				ae.Details = append(ae.Details, sanitizeErrorText(d))
			}
		}
	}
	if ae.Message == "" {
		ae.Body = truncateRunes(sanitizeErrorText(strings.TrimSpace(string(raw))), maxErrorBodyChars)
	}
	return ae
}

// parseAllowHeader splits an Allow header into its methods. A 405 without one
// is a server that is not telling us what it does support, which the diagnostic
// has to be able to say rather than inventing a list.
func parseAllowHeader(header http.Header) []string {
	raw := header.Get("Allow")
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var methods []string
	for _, m := range strings.Split(raw, ",") {
		if m = strings.TrimSpace(m); m != "" {
			methods = append(methods, strings.ToUpper(m))
		}
	}
	return methods
}

// truncateRunes shortens s to at most n runes. It counts runes rather than
// bytes so a non-ASCII object name in an error body is not cut mid-character
// into mojibake in the rendered diagnostic.
func truncateRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	count := 0
	for i := range s {
		if count == n {
			return s[:i] + "…"
		}
		count++
	}
	return s
}

// secretErrorPatterns strip anything credential-shaped from text that will be
// shown to a user. Each keeps its leading label (the first capture group) so the
// reader can see that something was withheld and what kind of thing it was.
//
// The scheme patterns deliberately do not require an "Authorization:" prefix: a
// server that reflects a rejected request back in its error body yields a bare
// "Basic <blob>", and that blob decodes straight back to the username and
// password.
var secretErrorPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\b(basic\s+)[A-Za-z0-9+/=._-]{4,}`),
	regexp.MustCompile(`(?i)\b(bearer\s+)[A-Za-z0-9+/=._-]{4,}`),
	regexp.MustCompile(`(?i)("?(?:password|passwd|token|access_token|refresh_token|api_key|apikey|secret)"?\s*[:=]\s*"?)[^",\s}]+`),
	// A bare JWT, which is recognisable on sight and never safe to echo.
	regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{4,}\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+`),
}

// jwtPatternIndex is the pattern above that has no label capture group, so
// sanitizeErrorText knows to replace it whole rather than keeping a prefix.
const jwtPatternIndex = 3

func sanitizeErrorText(in string) string {
	out := in
	for i, re := range secretErrorPatterns {
		if i == jwtPatternIndex {
			out = re.ReplaceAllString(out, "<redacted>")
			continue
		}
		out = re.ReplaceAllString(out, "${1}<redacted>")
	}
	return out
}

// -------- Typed API surface --------

// SystemVersion returns the core system version string.
func (c *Client) SystemVersion(ctx context.Context) (*SystemVersionResponse, error) {
	var out SystemVersionResponse
	if err := c.do(ctx, http.MethodGet, v3("system/version"), nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Info returns product name/release from the v2 info endpoint (auth probe).
func (c *Client) Info(ctx context.Context) (*InfoResponse, error) {
	var out InfoResponse
	if err := c.do(ctx, http.MethodGet, "v2", nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// getList GETs a collection endpoint and returns the array under key. A 2xx
// body without that key is an error: a misrouted request (e.g. a catch-all
// answering 200 with the product banner) must not read as an empty list.
func getList[T any](ctx context.Context, c *Client, path string, query map[string]string, key string) ([]T, error) {
	var body map[string]json.RawMessage
	if err := c.do(ctx, http.MethodGet, path, query, nil, &body); err != nil {
		return nil, err
	}
	raw, ok := body[key]
	if !ok {
		return nil, fmt.Errorf("unexpected GET %s response: no %q collection in body", path, key)
	}
	var items []T
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("decoding GET %s %q collection: %w", path, key, err)
	}
	return items, nil
}

// ListClusters returns all clusters.
func (c *Client) ListClusters(ctx context.Context) ([]Cluster, error) {
	return getList[Cluster](ctx, c, v3("cluster"), nil, "cluster")
}

// GetCluster returns a single cluster by id.
func (c *Client) GetCluster(ctx context.Context, id int) (*Cluster, error) {
	var out ClusterResponse
	if err := c.do(ctx, http.MethodGet, v3("cluster/%d", id), nil, nil, &out); err != nil {
		return nil, err
	}
	return &out.Cluster, nil
}

// GetHost returns a single host by id.
func (c *Client) GetHost(ctx context.Context, id int) (*Host, error) {
	var out HostResponse
	if err := c.do(ctx, http.MethodGet, v3("host/%d", id), nil, nil, &out); err != nil {
		return nil, err
	}
	return &out.Host, nil
}

// ListHosts enumerates hosts across all clusters. The v3 cloud API has no host
// collection endpoint, so we resolve host ids via clusters and fetch each.
func (c *Client) ListHosts(ctx context.Context) ([]Host, error) {
	clusters, err := c.ListClusters(ctx)
	if err != nil {
		return nil, err
	}
	seen := map[int]bool{}
	var hosts []Host
	for _, cl := range clusters {
		for _, hid := range cl.Hosts.Ints() {
			if seen[hid] {
				continue
			}
			seen[hid] = true
			h, err := c.GetHost(ctx, hid)
			if err != nil {
				if IsNotFound(err) {
					continue
				}
				return nil, err
			}
			hosts = append(hosts, *h)
		}
	}
	return hosts, nil
}

// ListDatastores returns all datastores.
func (c *Client) ListDatastores(ctx context.Context) ([]Datastore, error) {
	return getList[Datastore](ctx, c, v3("datastore"), nil, "datastore")
}

// ListImages returns all images.
func (c *Client) ListImages(ctx context.Context) ([]Image, error) {
	return getList[Image](ctx, c, v3("image"), nil, "images")
}

// ListTemplates returns all VM templates.
func (c *Client) ListTemplates(ctx context.Context) ([]InstanceTemplate, error) {
	return getList[InstanceTemplate](ctx, c, v3("template"), nil, "template")
}

// ListNetworks returns all virtual networks.
func (c *Client) ListNetworks(ctx context.Context) ([]Network, error) {
	return getList[Network](ctx, c, v3("network"), nil, "networks")
}

// ListSecurityGroups returns all security groups.
func (c *Client) ListSecurityGroups(ctx context.Context) ([]SecurityGroup, error) {
	return getList[SecurityGroup](ctx, c, v3("security-group"), nil, "security_group")
}

// ListGroups returns all groups visible to the authenticated account. The
// endpoint takes no server-side filter, so callers filter client-side.
func (c *Client) ListGroups(ctx context.Context) ([]Group, error) {
	return getList[Group](ctx, c, v3("group"), nil, "groups")
}

// GetGroup returns a single group by numeric ID.
func (c *Client) GetGroup(ctx context.Context, id int) (*Group, error) {
	var out GroupResponse
	if err := c.do(ctx, http.MethodGet, v3("group/%d", id), nil, nil, &out); err != nil {
		return nil, err
	}
	return &out.Group, nil
}

// InstantiateTemplate creates a VM from a template and returns the new id.
func (c *Client) InstantiateTemplate(ctx context.Context, templateID int, req InstantiateTemplateRequest) (int, error) {
	var out InstantiateTemplateResponse
	if err := c.do(ctx, http.MethodPatch, v3("template/%d/instantiate", templateID), nil, req, &out); err != nil {
		return 0, err
	}
	return out.Instance.Int(), nil
}

// GetInstance returns a single VM by id.
func (c *Client) GetInstance(ctx context.Context, id int) (*Instance, error) {
	var out InstanceResponse
	if err := c.do(ctx, http.MethodGet, v3("instance/%d", id), nil, nil, &out); err != nil {
		return nil, err
	}
	return &out.Instance, nil
}

// ListInstances returns all VMs.
func (c *Client) ListInstances(ctx context.Context) ([]Instance, error) {
	return getList[Instance](ctx, c, v3("instance"), nil, "instances")
}

// SetInstanceName renames a VM in place.
func (c *Client) SetInstanceName(ctx context.Context, id int, name string) error {
	return c.do(ctx, http.MethodPatch, v3("instance/%d/name", id), nil, SetInstanceNameRequest{Name: name}, nil)
}

// InstanceAction performs a lifecycle action (e.g. terminate) on a VM.
func (c *Client) InstanceAction(ctx context.Context, id int, action string) error {
	return c.do(ctx, http.MethodPatch, v3("instance/%d/action", id), nil, SetInstanceActionRequest{Action: action}, nil)
}

// SetInstanceGroup transfers a VM to a different group, leaving the owning user
// untouched.
func (c *Client) SetInstanceGroup(ctx context.Context, id, groupID int) error {
	return c.do(ctx, http.MethodPatch, v3("instance/%d/ownership", id), nil,
		ChangeInstanceOwnershipRequest{Group: &groupID}, nil)
}

// SetInstancePermissions replaces a VM's access bits.
func (c *Client) SetInstancePermissions(ctx context.Context, id int, p Perms) error {
	return c.do(ctx, http.MethodPatch, v3("instance/%d/permissions", id), nil,
		ChangeInstancePermissionsRequest{Permissions: p}, nil)
}

// --- Network CRUD ---

// CreateNetwork creates a virtual network and returns its id.
func (c *Client) CreateNetwork(ctx context.Context, req CreateNetworkRequest) (int, error) {
	var out CreateNetworkResponse
	if err := c.do(ctx, http.MethodPost, v3("network"), nil, req, &out); err != nil {
		return 0, err
	}
	return out.Network.Int(), nil
}

// GetNetwork returns a single virtual network by id.
func (c *Client) GetNetwork(ctx context.Context, id int) (*Network, error) {
	var out NetworkResponse
	if err := c.do(ctx, http.MethodGet, v3("network/%d", id), nil, nil, &out); err != nil {
		return nil, err
	}
	return &out.Network, nil
}

// UpdateNetwork replaces or merges a network's template.
func (c *Client) UpdateNetwork(ctx context.Context, id int, req UpdateNetworkRequest) error {
	return c.do(ctx, http.MethodPatch, v3("network/%d", id), nil, req, nil)
}

// SetNetworkName renames a virtual network.
func (c *Client) SetNetworkName(ctx context.Context, id int, name string) error {
	return c.do(ctx, http.MethodPatch, v3("network/%d/name", id), nil, NameRequest{Name: name}, nil)
}

// DeleteNetwork removes a virtual network.
func (c *Client) DeleteNetwork(ctx context.Context, id int) error {
	return c.do(ctx, http.MethodDelete, v3("network/%d", id), nil, nil, nil)
}

// --- Security group CRUD ---

// CreateSecurityGroup creates a security group and returns its id.
func (c *Client) CreateSecurityGroup(ctx context.Context, req CreateSecurityGroupRequest) (int, error) {
	var out CreateSecurityGroupResponse
	if err := c.do(ctx, http.MethodPost, v3("security-group"), nil, req, &out); err != nil {
		return 0, err
	}
	return out.SecurityGroup.Int(), nil
}

// GetSecurityGroup returns a single security group by id.
func (c *Client) GetSecurityGroup(ctx context.Context, id int) (*SecurityGroup, error) {
	var out SecurityGroupResponse
	if err := c.do(ctx, http.MethodGet, v3("security-group/%d", id), nil, nil, &out); err != nil {
		return nil, err
	}
	return &out.SecurityGroup, nil
}

// UpdateSecurityGroup replaces or merges a security group's template.
func (c *Client) UpdateSecurityGroup(ctx context.Context, id int, req UpdateSecurityGroupRequest) error {
	return c.do(ctx, http.MethodPatch, v3("security-group/%d", id), nil, req, nil)
}

// RenameSecurityGroup renames a security group.
func (c *Client) RenameSecurityGroup(ctx context.Context, id int, name string) error {
	return c.do(ctx, http.MethodPatch, v3("security-group/%d/rename", id), nil, NameRequest{Name: name}, nil)
}

// CommitSecurityGroup propagates security group rule changes to its members.
func (c *Client) CommitSecurityGroup(ctx context.Context, id int) error {
	return c.do(ctx, http.MethodPatch, v3("security-group/%d/commit", id), nil, nil, nil)
}

// DeleteSecurityGroup removes a security group.
func (c *Client) DeleteSecurityGroup(ctx context.Context, id int) error {
	return c.do(ctx, http.MethodDelete, v3("security-group/%d", id), nil, nil, nil)
}

// --- Image CRUD ---

// CreateImage creates an image and returns its id.
func (c *Client) CreateImage(ctx context.Context, req CreateImageRequest) (int, error) {
	var out CreateImageResponse
	if err := c.do(ctx, http.MethodPost, v3("image"), nil, req, &out); err != nil {
		return 0, err
	}
	return out.Image.Int(), nil
}

// GetImage returns a single image by id.
func (c *Client) GetImage(ctx context.Context, id int) (*Image, error) {
	var out ImageResponse
	if err := c.do(ctx, http.MethodGet, v3("image/%d", id), nil, nil, &out); err != nil {
		return nil, err
	}
	return &out.Image, nil
}

// UpdateImage replaces or merges an image's template.
func (c *Client) UpdateImage(ctx context.Context, id int, req UpdateImageRequest) error {
	return c.do(ctx, http.MethodPatch, v3("image/%d", id), nil, req, nil)
}

// SetImageName renames an image.
func (c *Client) SetImageName(ctx context.Context, id int, name string) error {
	return c.do(ctx, http.MethodPatch, v3("image/%d/name", id), nil, NameRequest{Name: name}, nil)
}

// ChangeImageType changes an image's type (e.g. OS, CDROM, DATABLOCK).
func (c *Client) ChangeImageType(ctx context.Context, id int, imageType string) error {
	return c.do(ctx, http.MethodPatch, v3("image/%d/type", id), nil, ChangeImageTypeRequest{Type: imageType}, nil)
}

// DeleteImage removes an image.
func (c *Client) DeleteImage(ctx context.Context, id int) error {
	return c.do(ctx, http.MethodDelete, v3("image/%d", id), nil, nil, nil)
}
