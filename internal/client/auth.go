package client

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	// tokenRefreshWindow is how long before expiry we proactively re-login.
	tokenRefreshWindow = 60 * time.Second
	// defaultTokenTTL is used when the token carries no parseable expiry.
	defaultTokenTTL = 30 * time.Minute
)

// Login authenticates with HTTP Basic against /manifold-api/login and caches the
// returned bearer token (and its expiry) in memory. The password is never
// logged or persisted.
func (c *Client) Login(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url("login"), nil)
	if err != nil {
		return fmt.Errorf("building login request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", basicAuthHeader(c.username, c.password))
	if c.userAgent != "" {
		req.Header.Set("User-Agent", c.userAgent)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("login request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("reading login response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return newAPIError(http.MethodGet, "login", resp.StatusCode, raw, resp.Header)
	}

	var lr LoginResponse
	if err := json.Unmarshal(raw, &lr); err != nil {
		return fmt.Errorf("decoding login response: %w", err)
	}
	if lr.Token == "" {
		return fmt.Errorf("login succeeded but no token was returned")
	}

	expiry := jwtExpiry(lr.Token)
	if expiry.IsZero() {
		expiry = c.now().Add(defaultTokenTTL)
	}

	c.mu.Lock()
	c.token = lr.Token
	c.expiry = expiry
	c.mu.Unlock()
	return nil
}

// ensureToken logs in if there is no cached token or it is within the refresh
// window of expiry.
func (c *Client) ensureToken(ctx context.Context) error {
	c.mu.Lock()
	valid := c.token != "" && c.now().Add(tokenRefreshWindow).Before(c.expiry)
	c.mu.Unlock()
	if valid {
		return nil
	}
	return c.Login(ctx)
}

// basicAuthHeader builds an HTTP Basic Authorization header value.
func basicAuthHeader(user, pass string) string {
	creds := user + ":" + pass
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(creds))
}

// jwtExpiry returns the expiry time embedded in a JWT's `exp` claim, or the zero
// time if the token is not a parseable JWT or carries no exp.
func jwtExpiry(token string) time.Time {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return time.Time{}
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		// Some encoders include padding; try standard URL encoding.
		payload, err = base64.URLEncoding.DecodeString(parts[1])
		if err != nil {
			return time.Time{}
		}
	}
	var claims struct {
		Exp int64 `json:"exp"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil || claims.Exp == 0 {
		return time.Time{}
	}
	return time.Unix(claims.Exp, 0)
}
