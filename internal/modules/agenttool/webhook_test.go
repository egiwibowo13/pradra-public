package agenttool

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// fakeSecrets stands in for the central secret store.
type fakeSecrets struct {
	orgID uuid.UUID
	typ   string
	value string
	err   error
}

func (f fakeSecrets) Lookup(context.Context, uuid.UUID) (uuid.UUID, string, error) {
	if f.err != nil {
		return uuid.UUID{}, "", f.err
	}
	return f.orgID, f.typ, nil
}

func (f fakeSecrets) Resolve(_ context.Context, _ uuid.UUID, expected string) (map[string]string, error) {
	if f.err != nil {
		return nil, f.err
	}
	if expected != f.typ {
		return nil, domerr.New(domerr.CodeInvalidInput, "wrong secret type")
	}
	return map[string]string{WebhookSecretKey: f.value}, nil
}

// recordingDoer captures every request and replays scripted responses.
type recordingDoer struct {
	responses []*http.Response
	errs      []error
	requests  []*http.Request
	bodies    []string
	calls     int
}

func (d *recordingDoer) Do(req *http.Request) (*http.Response, error) {
	d.requests = append(d.requests, req)
	if req.Body != nil {
		raw, _ := io.ReadAll(req.Body)
		d.bodies = append(d.bodies, string(raw))
	}
	i := d.calls
	d.calls++
	if i < len(d.errs) && d.errs[i] != nil {
		return nil, d.errs[i]
	}
	if i < len(d.responses) {
		return d.responses[i], nil
	}
	return jsonResponse(200, `{"result":{"ok":true}}`), nil
}

func jsonResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Body:       io.NopCloser(strings.NewReader(body)),
		Header:     make(http.Header),
	}
}

func webhookTool(name string, se SideEffect, secretID uuid.UUID) UpsertInput {
	return UpsertInput{
		Name:       name,
		SideEffect: se,
		Backing:    BackingExternal,
		BackingRef: map[string]any{
			"transport": string(TransportWebhook),
			"url":       "https://tools.example.com/pradra",
			"secret_id": secretID.String(),
		},
	}
}

// The SSRF gate. `backing_ref.url` is attacker-controllable by anyone who may
// create a tool, so an internal address must be refused at save — this is the
// single most consequential check in the whole transport.
func TestWebhookURLRefusesInternalTargets(t *testing.T) {
	blocked := []string{
		"http://tools.example.com/hook",            // not https
		"https://169.254.169.254/latest/meta-data", // cloud metadata
		"https://127.0.0.1/hook",
		"https://localhost/hook",
		"https://10.1.2.3/hook",
		"https://192.168.0.5/hook",
		"https://172.16.9.9/hook",
		"https://[::1]/hook",
		"https://[fd00::1]/hook",
		"https://metadata.google.internal/computeMetadata/v1/",
		"https://api.internal/hook",
		"https://svc.local/hook",
		"https://user:pass@tools.example.com/hook",
		"https://0.0.0.0/hook",
		"https://[::ffff:10.0.0.1]/hook", // IPv4-mapped private address
		"",
	}
	for _, raw := range blocked {
		if details := validateWebhookURL(raw); len(details) == 0 {
			t.Errorf("url %q should have been refused", raw)
		}
	}
	allowed := []string{
		"https://tools.example.com/pradra",
		"https://8.8.8.8/hook",
		"https://api.acme.co.uk:8443/tools",
	}
	for _, raw := range allowed {
		if details := validateWebhookURL(raw); len(details) > 0 {
			t.Errorf("url %q should have been allowed, got %v", raw, details)
		}
	}
}

func TestWebhookToolRefusedWithoutASecret(t *testing.T) {
	svc, _, _, orgID, _ := testService(t)
	svc.SetSecretSource(fakeSecrets{orgID: orgID, typ: WebhookSecretType, value: "s3cr3t"})

	// No secret_id at all: an unsigned webhook is an open door onto the
	// developer's code, so it is not a configuration Pradra will store.
	_, err := svc.Create(context.Background(), UpsertInput{
		OrgID: orgID, Name: "unsigned", SideEffect: ReadOnly, Backing: BackingExternal,
		BackingRef: map[string]any{"transport": "webhook", "url": "https://tools.example.com/x"},
	})
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeInvalidInput {
		t.Fatalf("expected a validation refusal, got %v", err)
	}
}

func TestWebhookSecretMustBelongToTheOrg(t *testing.T) {
	svc, _, _, orgID, _ := testService(t)
	// The secret exists — in someone else's org.
	svc.SetSecretSource(fakeSecrets{orgID: uuid.New(), typ: WebhookSecretType, value: "s"})

	_, err := svc.Create(context.Background(), webhookTool("t", ReadOnly, uuid.New()).withOrg(orgID))
	// Not-found, never forbidden: confirming the row exists elsewhere is itself
	// a leak (the P-148 convention).
	if de := domerr.As(err); de == nil || de.Code != domerr.CodeNotFound {
		t.Fatalf("expected not-found, got %v", err)
	}
}

func TestWebhookDispatchSignsAndReturnsTheResult(t *testing.T) {
	svc, _, _, orgID, capID := testService(t)
	secretID := uuid.New()
	svc.SetSecretSource(fakeSecrets{orgID: orgID, typ: WebhookSecretType, value: "s3cr3t"})
	doer := &recordingDoer{responses: []*http.Response{jsonResponse(200, `{"result":{"status":"shipped"}}`)}}
	svc.SetWebhookClient(doer)
	createGranted(t, svc, orgID, capID, webhookTool("get_order", ReadOnly, secretID))

	out, err := svc.Dispatch(context.Background(), DispatchRequest{
		CapabilityID: capID, OrgID: orgID, ToolName: "get_order",
		Args:      map[string]any{"order_id": "12345"},
		Principal: map[string]any{"tenant_id": "store-a"},
	})
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if out.Class != OutcomeOK {
		t.Fatalf("outcome = %s (%s)", out.Class, out.Message)
	}
	if out.Output["status"] != "shipped" {
		t.Errorf("output = %v", out.Output)
	}
	if len(doer.requests) != 1 {
		t.Fatalf("expected one request, got %d", len(doer.requests))
	}
	req := doer.requests[0]

	// The signature covers timestamp AND call id AND body: a signature over the
	// body alone could be replayed forever under a fresh timestamp header.
	ts := req.Header.Get(WebhookTimestampHeader)
	callID := req.Header.Get(WebhookCallIDHeader)
	want := SignatureVersion + "=" + SignPayload("s3cr3t", ts, callID, []byte(doer.bodies[0]))
	if got := req.Header.Get(WebhookSignatureHeader); got != want {
		t.Errorf("signature = %q, want %q", got, want)
	}
	if ts == "" || callID == "" {
		t.Error("timestamp and call id must both be sent; they are the receiver's replay window")
	}

	// The principal rides to the developer's handler exactly as it does over the
	// worker transport — it is the only sound way to scope a customer's data.
	var body webhookBody
	if err := json.Unmarshal([]byte(doer.bodies[0]), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body.Principal["tenant_id"] != "store-a" {
		t.Errorf("principal did not reach the handler: %v", body.Principal)
	}
	if body.Tool != "get_order" || body.Args["order_id"] != "12345" || body.Attempt != 1 {
		t.Errorf("body = %+v", body)
	}
}

// The P-201 retry rule, unchanged by the new transport: only a read_only call
// may be re-sent, and it is re-sent with the SAME call id so the developer can
// dedupe.
func TestWebhookRetriesOnlyReadOnly(t *testing.T) {
	t.Run("read_only retries with the same call id", func(t *testing.T) {
		svc, _, _, orgID, capID := testService(t)
		svc.SetSecretSource(fakeSecrets{orgID: orgID, typ: WebhookSecretType, value: "k"})
		doer := &recordingDoer{responses: []*http.Response{
			jsonResponse(503, `boom`),
			jsonResponse(200, `{"result":{"ok":true}}`),
		}}
		svc.SetWebhookClient(doer)
		createGranted(t, svc, orgID, capID, webhookTool("lookup", ReadOnly, uuid.New()))

		out, err := svc.Dispatch(context.Background(), DispatchRequest{
			CapabilityID: capID, OrgID: orgID, ToolName: "lookup", Args: map[string]any{},
		})
		if err != nil || out.Class != OutcomeOK {
			t.Fatalf("outcome = %s err = %v", out.Class, err)
		}
		if len(doer.requests) != 2 {
			t.Fatalf("expected 2 attempts, got %d", len(doer.requests))
		}
		if a, b := doer.requests[0].Header.Get(WebhookCallIDHeader),
			doer.requests[1].Header.Get(WebhookCallIDHeader); a != b {
			t.Errorf("retry changed the idempotency key: %s vs %s", a, b)
		}
		if doer.requests[1].Header.Get(WebhookAttemptHeader) != "2" {
			t.Error("the retry must announce itself as attempt 2")
		}
	})

	t.Run("a write is never re-sent", func(t *testing.T) {
		svc, _, _, orgID, capID := testService(t)
		svc.SetSecretSource(fakeSecrets{orgID: orgID, typ: WebhookSecretType, value: "k"})
		doer := &recordingDoer{responses: []*http.Response{
			jsonResponse(503, `boom`),
			jsonResponse(200, `{"result":{"ok":true}}`),
		}}
		svc.SetWebhookClient(doer)
		createGranted(t, svc, orgID, capID, webhookTool("refund", ReversibleWrite, uuid.New()))

		out, _ := svc.Dispatch(context.Background(), DispatchRequest{
			CapabilityID: capID, OrgID: orgID, ToolName: "refund",
			Args: map[string]any{}, AllowReversibleWrite: true,
		})
		// Pradra cannot know whether the refund landed before the connection
		// broke, so it fails rather than possibly refunding twice.
		if out.Class != OutcomeFailed {
			t.Fatalf("outcome = %s, want failed", out.Class)
		}
		if len(doer.requests) != 1 {
			t.Fatalf("a write tool was re-sent (%d attempts)", len(doer.requests))
		}
	})
}

// A 4xx is the endpoint saying no. Re-sending would be rejected again, so it is
// not retried even for a read_only tool.
func TestWebhookDoesNotRetryClientErrors(t *testing.T) {
	svc, _, _, orgID, capID := testService(t)
	svc.SetSecretSource(fakeSecrets{orgID: orgID, typ: WebhookSecretType, value: "k"})
	doer := &recordingDoer{responses: []*http.Response{jsonResponse(422, `{"error":"bad args"}`)}}
	svc.SetWebhookClient(doer)
	createGranted(t, svc, orgID, capID, webhookTool("lookup", ReadOnly, uuid.New()))

	out, _ := svc.Dispatch(context.Background(), DispatchRequest{
		CapabilityID: capID, OrgID: orgID, ToolName: "lookup", Args: map[string]any{},
	})
	if out.Class != OutcomeFailed {
		t.Fatalf("outcome = %s", out.Class)
	}
	if len(doer.requests) != 1 {
		t.Errorf("a 4xx was retried (%d attempts)", len(doer.requests))
	}
}

// A handler that reports an error ran: the result is an observation for the
// model, and re-sending could produce a second side effect.
func TestWebhookHandlerErrorIsAnObservation(t *testing.T) {
	svc, _, _, orgID, capID := testService(t)
	svc.SetSecretSource(fakeSecrets{orgID: orgID, typ: WebhookSecretType, value: "k"})
	doer := &recordingDoer{responses: []*http.Response{jsonResponse(200, `{"error":"order not found"}`)}}
	svc.SetWebhookClient(doer)
	createGranted(t, svc, orgID, capID, webhookTool("lookup", ReadOnly, uuid.New()))

	out, err := svc.Dispatch(context.Background(), DispatchRequest{
		CapabilityID: capID, OrgID: orgID, ToolName: "lookup", Args: map[string]any{},
	})
	if err != nil {
		t.Fatalf("a failing handler must not crash the run: %v", err)
	}
	if out.Class != OutcomeFailed || !strings.Contains(out.Message, "order not found") {
		t.Fatalf("outcome = %s (%s)", out.Class, out.Message)
	}
	if len(doer.requests) != 1 {
		t.Errorf("a reported handler failure was retried (%d attempts)", len(doer.requests))
	}
}

// Switching transports is configuration: the same definition, the same gates.
// A consequential webhook tool still parks before a single byte leaves.
func TestWebhookConsequentialStillParks(t *testing.T) {
	svc, _, _, orgID, capID := testService(t)
	svc.SetSecretSource(fakeSecrets{orgID: orgID, typ: WebhookSecretType, value: "k"})
	doer := &recordingDoer{}
	svc.SetWebhookClient(doer)
	createGranted(t, svc, orgID, capID, webhookTool("wire_money", Consequential, uuid.New()))

	out, err := svc.Dispatch(context.Background(), DispatchRequest{
		CapabilityID: capID, OrgID: orgID, ToolName: "wire_money", Args: map[string]any{},
	})
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if out.Class != OutcomeApprovalRequired {
		t.Fatalf("outcome = %s, want approval_required", out.Class)
	}
	if len(doer.requests) != 0 {
		t.Error("a consequential call reached the endpoint before approval")
	}
}

// withOrg is a small test helper so the fixture reads as one expression.
func (in UpsertInput) withOrg(orgID uuid.UUID) UpsertInput {
	in.OrgID = orgID
	return in
}
