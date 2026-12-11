// Package aiforge is the official Go SDK for Pradra Studio (internal codename
// aiforge): a thin, typed client over the REST API. It mirrors the cURL and
// JavaScript examples in the docs portal's "Getting Started" — it wraps exactly
// those endpoints.
//
//	client := aiforge.New("https://your-host", aiforge.WithToken(apiToken))
//	res, err := client.Predict(ctx, "CAPABILITY_KEY", map[string]any{"age": 30})
//	if err != nil { /* ... */ }
//	fmt.Println(res.Outputs)
package aiforge

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Version tracks the OpenAPI spec (openapi/aiforge.yaml info.version). Bump both
// together — see sdks/README.md "Versioning".
const Version = "0.1.0"

// apiPrefix is where the API mounts every resource (docs/22-api-design.md). The
// caller passes the host root (e.g. https://your-host); the SDK appends this.
const apiPrefix = "/api/v1"

// User is the authenticated account. Only the stable fields are typed; the full
// object is available in Raw.
type User struct {
	ID    string `json:"id"`
	Email string `json:"email"`
}

// TokenPair is returned by Login and Refresh.
type TokenPair struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	User         User   `json:"user"`
}

// PredictResult is the capability's contract-shaped output.
type PredictResult struct {
	CapabilityID string         `json:"capability_id"`
	Outputs      map[string]any `json:"outputs"`
}

// Client talks to a single Pradra Studio host. Safe for concurrent use.
type Client struct {
	baseURL string
	token   string
	http    *http.Client
}

// Option configures a Client.
type Option func(*Client)

// WithToken authenticates every request with a JWT access token or a long-lived
// API token (aif_<8hex>.<32hex>) — both use the same Authorization: Bearer
// header, so pass either.
func WithToken(token string) Option { return func(c *Client) { c.token = token } }

// WithHTTPClient overrides the underlying *http.Client (timeouts, transport).
func WithHTTPClient(h *http.Client) Option { return func(c *Client) { c.http = h } }

// New returns a Client for baseURL (the host root, e.g. https://your-host).
func New(baseURL string, opts ...Option) *Client {
	c := &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		http:    &http.Client{Timeout: 30 * time.Second},
	}
	for _, o := range opts {
		o(c)
	}
	return c
}

// Login exchanges credentials for a token pair and stores the access token on
// the client for subsequent calls.
func (c *Client) Login(ctx context.Context, email, password string) (*TokenPair, error) {
	var pair TokenPair
	if err := c.do(ctx, http.MethodPost, "/auth/login",
		map[string]string{"email": email, "password": password}, &pair); err != nil {
		return nil, err
	}
	c.token = pair.AccessToken
	return &pair, nil
}

// Refresh rotates a refresh token; stores and returns the new access token.
func (c *Client) Refresh(ctx context.Context, refreshToken string) (*TokenPair, error) {
	var pair TokenPair
	if err := c.do(ctx, http.MethodPost, "/auth/refresh",
		map[string]string{"refresh_token": refreshToken}, &pair); err != nil {
		return nil, err
	}
	c.token = pair.AccessToken
	return &pair, nil
}

// Predict runs a real-time prediction against the capability's deployed model.
// inputs is keyed by the capability's input-contract field names.
func (c *Client) Predict(ctx context.Context, capability string, inputs map[string]any) (*PredictResult, error) {
	var env struct {
		Data PredictResult `json:"data"`
	}
	if err := c.do(ctx, http.MethodPost, "/predict/"+capability,
		map[string]any{"inputs": inputs}, &env); err != nil {
		return nil, err
	}
	return &env.Data, nil
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		buf, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("aiforge: marshal request: %w", err)
		}
		reader = bytes.NewReader(buf)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+apiPrefix+path, reader)
	if err != nil {
		return fmt.Errorf("aiforge: build request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "aiforge-go/"+Version)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("aiforge: %w", err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("aiforge: read response: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return parseAPIError(resp.StatusCode, data)
	}
	if out == nil || len(data) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("aiforge: decode response: %w", err)
	}
	return nil
}
