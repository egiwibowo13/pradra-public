package agenttool

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// Webhook transport (P-206).
//
// Same tool definition, different way of arriving. A product whose service
// already has a public ingress does not want to run a worker process just to
// answer tool calls, so Pradra dials THEM instead. The worker transport stays
// the default because it needs no inbound reachability at all; webhook is the
// option for those who already have one.
//
// Three things make this safe rather than a liability:
//
//  1. THE URL IS VALIDATED AT SAVE, and again at connect. `backing_ref.url` is
//     attacker-controllable by anyone who may create a tool, so without this it
//     is a server-side request forgery primitive pointed at Pradra's own
//     network — `http://169.254.169.254/latest/meta-data/` is the canonical
//     example. Save-time validation alone is not enough: DNS can be re-pointed
//     to a private address after the check, so the dialer re-checks the
//     RESOLVED address at connect time.
//  2. EVERY REQUEST IS SIGNED. Without a signature the developer's endpoint is
//     an open door: anyone who learns the URL can invoke their business code.
//     A signing secret is therefore mandatory, not optional.
//  3. RETRIES FOLLOW THE P-201 RULE UNCHANGED. Only a read_only tool may be
//     re-sent, and it is re-sent with the SAME call id so the developer can
//     dedupe. Pradra cannot know whether a write landed before the connection
//     broke.

const (
	// WebhookSignatureHeader carries the versioned HMAC.
	WebhookSignatureHeader = "X-Pradra-Signature"
	// WebhookTimestampHeader is the Unix-seconds send time, signed. The receiver
	// rejects anything outside its clock tolerance, which is what bounds how long
	// a captured request stays replayable.
	WebhookTimestampHeader = "X-Pradra-Timestamp"
	// WebhookCallIDHeader is the idempotency key. A retried read_only call
	// carries the same value; the developer dedupes on it exactly as they do
	// with a worker job id.
	WebhookCallIDHeader = "X-Pradra-Call-Id"
	// WebhookToolHeader names the tool, so a router can dispatch without parsing
	// the body first.
	WebhookToolHeader = "X-Pradra-Tool"
	// WebhookAttemptHeader is the 1-based attempt number.
	WebhookAttemptHeader = "X-Pradra-Attempt"

	// SignatureVersion prefixes the digest so the scheme can change without
	// breaking every deployed verifier at once.
	SignatureVersion = "v1"

	// WebhookSecretType is the secretstore type a webhook signing secret must
	// carry, and the key its payload stores the value under. Resolving with an
	// expected type is what stops a database credential being fed to a webhook
	// by guessing its id (P-148).
	WebhookSecretType = "opaque"
	WebhookSecretKey  = "value"

	defaultWebhookTimeout = 30 * time.Second
	maxWebhookTimeout     = 120 * time.Second
	// maxWebhookBody bounds what a developer's endpoint can return. A tool
	// result rides into the prompt; an unbounded one is an unbounded bill.
	maxWebhookBody = 1 << 20
	// webhookRetryDelay separates the two attempts a read_only call may get.
	webhookRetryDelay = 250 * time.Millisecond
)

// SecretSource resolves a webhook signing secret. Implemented by
// *secretstore.Service by method shape — only primitives cross, so neither
// module imports the other (the P-148 seam, reused).
type SecretSource interface {
	// Lookup returns a secret's org and type without decrypting it, for
	// save-time reference validation.
	Lookup(ctx context.Context, id uuid.UUID) (uuid.UUID, string, error)
	// Resolve decrypts the payload, refusing a type mismatch.
	Resolve(ctx context.Context, id uuid.UUID, expectedType string) (map[string]string, error)
}

// httpDoer is the transport seam that makes the webhook invoker offline
// testable, the same shape modeladapter uses for providers.
type httpDoer interface {
	Do(*http.Request) (*http.Response, error)
}

// webhookCall is one signed request to a developer's endpoint.
type webhookCall struct {
	URL      string
	Secret   string
	ToolName string
	Args     map[string]any
	// CallID is the idempotency key, stable across retries of the same call.
	CallID uuid.UUID
	// Principal is the P-200 D6 blob. It reaches the handler exactly as it does
	// over the worker transport, and for the same reason: it is the only sound
	// thing to scope a customer's data with.
	Principal map[string]any
	RunID     *uuid.UUID
	Timeout   time.Duration
	// Retryable is true only for read_only tools.
	Retryable bool
}

// webhookBody is the JSON Pradra sends. It mirrors the worker transport's
// claimed-job shape so one handler implementation can serve both.
type webhookBody struct {
	CallID    string         `json:"call_id"`
	Tool      string         `json:"tool"`
	Args      map[string]any `json:"args"`
	Principal map[string]any `json:"principal,omitempty"`
	RunID     string         `json:"run_id,omitempty"`
	Attempt   int            `json:"attempt"`
}

// webhookResponse is what the developer's endpoint must answer: a result or an
// error, never a bare object. The ambiguity of "maybe the whole body is the
// result" would make a handler that returns `{"error":"..."}` on purpose
// indistinguishable from one that succeeded with a field called error.
type webhookResponse struct {
	Result map[string]any `json:"result"`
	Error  string         `json:"error"`
}

// invokeWebhook posts the signed call and returns the tool result. Every
// failure is an error here, which the dispatcher turns into an OutcomeFailed
// observation — a developer's endpoint being down must never crash a run.
func (s *Service) invokeWebhook(ctx context.Context, call webhookCall) (map[string]any, error) {
	attempts := 1
	if call.Retryable {
		attempts = 2
	}
	var lastErr error
	for attempt := 1; attempt <= attempts; attempt++ {
		out, retry, err := s.webhookAttempt(ctx, call, attempt)
		if err == nil {
			return out, nil
		}
		lastErr = err
		if !retry || attempt == attempts || ctx.Err() != nil {
			break
		}
		select {
		case <-ctx.Done():
			return nil, lastErr
		case <-time.After(webhookRetryDelay):
		}
	}
	return nil, lastErr
}

// webhookAttempt performs one signed POST. It reports whether the failure is
// worth retrying: a transport error or a 5xx/429 may be transient, but a 4xx is
// the endpoint saying no — re-sending would just be rejected again.
func (s *Service) webhookAttempt(ctx context.Context, call webhookCall, attempt int) (map[string]any, bool, error) {
	body := webhookBody{
		CallID:    call.CallID.String(),
		Tool:      call.ToolName,
		Args:      call.Args,
		Principal: call.Principal,
		Attempt:   attempt,
	}
	if call.RunID != nil {
		body.RunID = call.RunID.String()
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, false, fmt.Errorf("encode webhook body: %w", err)
	}

	timeout := call.Timeout
	if timeout <= 0 {
		timeout = defaultWebhookTimeout
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, call.URL, bytes.NewReader(raw))
	if err != nil {
		return nil, false, fmt.Errorf("build webhook request: %w", err)
	}
	ts := strconv.FormatInt(s.now().Unix(), 10)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "pradra-webhook/1")
	req.Header.Set(WebhookTimestampHeader, ts)
	req.Header.Set(WebhookCallIDHeader, body.CallID)
	req.Header.Set(WebhookToolHeader, call.ToolName)
	req.Header.Set(WebhookAttemptHeader, strconv.Itoa(attempt))
	req.Header.Set(WebhookSignatureHeader, SignatureVersion+"="+SignPayload(call.Secret, ts, body.CallID, raw))

	resp, err := s.webhooks.Do(req)
	if err != nil {
		return nil, true, fmt.Errorf("webhook request failed: %w", err)
	}
	defer resp.Body.Close()
	payload, _ := io.ReadAll(io.LimitReader(resp.Body, maxWebhookBody))

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		retry := resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests ||
			resp.StatusCode == http.StatusRequestTimeout
		return nil, retry, fmt.Errorf("webhook returned %d: %s", resp.StatusCode, truncate(string(payload), 256))
	}

	var out webhookResponse
	if err := json.Unmarshal(payload, &out); err != nil {
		return nil, false, fmt.Errorf("webhook response is not JSON: %s", truncate(string(payload), 256))
	}
	if out.Error != "" {
		// The handler ran and reported a failure. That is an observation for the
		// model, not a transport problem — re-sending would produce the same
		// answer, and for a write tool it could produce a second side effect.
		return nil, false, fmt.Errorf("%s", out.Error)
	}
	if out.Result == nil {
		out.Result = map[string]any{}
	}
	return out.Result, false, nil
}

// executeWebhook is the dispatch branch for the webhook transport. It runs
// AFTER the four policy steps, exactly like the worker branch: allowlist, arg
// schema, RBAC and the side-effect gate have all already passed by the time a
// request leaves the building.
func (s *Service) executeWebhook(ctx context.Context, tool *Tool, req DispatchRequest) (map[string]any, error) {
	target, _ := tool.BackingRef["url"].(string)
	// Re-validated at dispatch, not only at save: a row edited directly in the
	// database, or written before this validation existed, must not become an
	// outbound request at an internal address.
	if details := validateWebhookURL(target); len(details) > 0 {
		return nil, domerr.New(domerr.CodeInternal, "webhook url is not allowed: "+details[0].Issue)
	}
	secret, err := s.webhookSecret(ctx, tool)
	if err != nil {
		return nil, err
	}
	return s.invokeWebhook(ctx, webhookCall{
		URL:       target,
		Secret:    secret,
		ToolName:  tool.Name,
		Args:      req.Args,
		CallID:    uuid.New(),
		Principal: req.Principal,
		RunID:     req.RunID,
		Timeout:   webhookTimeout(tool.BackingRef),
		// The P-201 rule, unchanged: only a read_only call may be re-sent.
		// Pradra cannot know whether a write landed before the connection broke.
		Retryable: tool.SideEffect == ReadOnly,
	})
}

// SignPayload computes the request signature: HMAC-SHA256 over
// "<timestamp>.<call_id>.<body>". The timestamp and call id are INSIDE the
// signed string, not merely alongside it — a signature over the body alone
// could be replayed forever with a fresh timestamp header.
func SignPayload(secret, timestamp, callID string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp))
	mac.Write([]byte("."))
	mac.Write([]byte(callID))
	mac.Write([]byte("."))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// webhookSecret resolves a tool's signing secret at call time, so a rotated
// secret takes effect with no re-registration (the P-148 rotate rule).
func (s *Service) webhookSecret(ctx context.Context, tool *Tool) (string, error) {
	if s.secrets == nil {
		return "", domerr.New(domerr.CodeInternal, "webhook tools require the secret store to be configured")
	}
	id, err := refUUID(tool.BackingRef, "secret_id")
	if err != nil {
		return "", domerr.New(domerr.CodeInternal, "tool backing_ref has no secret_id")
	}
	payload, err := s.secrets.Resolve(ctx, id, WebhookSecretType)
	if err != nil {
		return "", err
	}
	value := payload[WebhookSecretKey]
	if value == "" {
		// Any single-entry payload is accepted so a secret created through the
		// generic console form still works; an empty one cannot sign.
		for _, v := range payload {
			value = v
			break
		}
	}
	if value == "" {
		return "", domerr.New(domerr.CodeInvalidInput, "webhook signing secret is empty")
	}
	return value, nil
}

// ── URL validation ───────────────────────────────────────────────────────────

// validateWebhookURL is the save-time SSRF gate. HTTPS only (the signature
// protects integrity, TLS protects the principal blob and the args in transit),
// no credentials in the URL, and no address that resolves inside the platform's
// own network.
func validateWebhookURL(raw string) []domerr.Detail {
	field := "backing_ref.url"
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return []domerr.Detail{{Field: field, Issue: "is required for the webhook transport"}}
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return []domerr.Detail{{Field: field, Issue: "is not a valid URL"}}
	}
	if u.Scheme != "https" {
		return []domerr.Detail{{Field: field, Issue: "must use https"}}
	}
	if u.User != nil {
		return []domerr.Detail{{Field: field, Issue: "must not embed credentials"}}
	}
	host := u.Hostname()
	if host == "" {
		return []domerr.Detail{{Field: field, Issue: "must include a host"}}
	}
	if isBlockedHostname(host) {
		return []domerr.Detail{{Field: field, Issue: "must not point at a loopback, link-local or internal host"}}
	}
	if ip := net.ParseIP(host); ip != nil && !isPublicIP(ip) {
		return []domerr.Detail{{Field: field,
			Issue: "must not point at a private, loopback, link-local or unspecified address"}}
	}
	return nil
}

// blockedHostSuffixes are names that resolve inside a private network by
// convention. A literal-IP check alone would miss every one of them.
var blockedHostSuffixes = []string{
	"localhost", ".localhost", ".local", ".internal", ".localdomain",
}

// blockedHostExact are the well-known cloud metadata names. They resolve to
// link-local addresses, which the IP check would also catch — listing them makes
// the refusal message land at save time rather than at first call.
var blockedHostExact = []string{
	"metadata.google.internal", "metadata.goog", "instance-data",
}

func isBlockedHostname(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(host, "."))
	for _, exact := range blockedHostExact {
		if h == exact {
			return true
		}
	}
	for _, suffix := range blockedHostSuffixes {
		if h == strings.TrimPrefix(suffix, ".") || strings.HasSuffix(h, suffix) {
			return true
		}
	}
	return false
}

// isPublicIP reports whether ip is routable on the public internet. Everything
// else — loopback, private ranges, link-local (169.254.0.0/16 and fe80::/10,
// which is where cloud metadata lives), unique-local, multicast, unspecified —
// is refused.
func isPublicIP(ip net.IP) bool {
	if ip == nil || ip.IsUnspecified() || ip.IsLoopback() || ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() || ip.IsMulticast() {
		return false
	}
	// IPv4-mapped IPv6 (::ffff:10.0.0.1) would otherwise slip past the checks
	// above, which only inspect the 16-byte form.
	if v4 := ip.To4(); v4 != nil {
		return !(v4[0] == 0 || v4[0] == 127 || v4.IsPrivate() || v4.IsLinkLocalUnicast())
	}
	// IPv6 unique-local (fc00::/7): private space that IsPrivate covers, kept
	// explicit so a future Go version's definition change cannot silently open it.
	if len(ip) == net.IPv6len && ip[0]&0xfe == 0xfc {
		return false
	}
	return true
}

// NewWebhookClient builds the HTTP client used for webhook calls. Its dialer
// re-checks every RESOLVED address, which is what closes the DNS-rebinding hole
// save-time validation cannot: a hostname that passed validation can be
// re-pointed at 169.254.169.254 a second later, and only the connect-time check
// sees that.
func NewWebhookClient() *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	return &http.Client{
		// Redirects are refused outright: a 302 to a private address would
		// bypass every check above, and a tool endpoint has no business
		// redirecting.
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return fmt.Errorf("webhook endpoints must not redirect")
		},
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				host, _, err := net.SplitHostPort(addr)
				if err != nil {
					return nil, err
				}
				ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
				if err != nil {
					return nil, err
				}
				for _, ip := range ips {
					if !isPublicIP(ip.IP) {
						return nil, fmt.Errorf("webhook host %s resolves to a non-public address", host)
					}
				}
				return dialer.DialContext(ctx, network, addr)
			},
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: maxWebhookTimeout,
			MaxIdleConnsPerHost:   4,
		},
		Timeout: maxWebhookTimeout,
	}
}

// webhookTimeout reads the per-tool timeout from the backing ref, clamped.
func webhookTimeout(ref map[string]any) time.Duration {
	v, ok := ref["timeout_seconds"].(float64)
	if !ok || v <= 0 {
		return defaultWebhookTimeout
	}
	d := time.Duration(v) * time.Second
	if d > maxWebhookTimeout {
		return maxWebhookTimeout
	}
	return d
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
