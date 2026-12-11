package storage

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"
)

func newTestClient(t *testing.T, endpoint string) *Client {
	t.Helper()
	c, err := New(context.Background(), Config{
		Endpoint:  endpoint,
		AccessKey: "test-access-key",
		SecretKey: "test-secret-key",
		Bucket:    "aiforge",
		Region:    "us-east-1",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return c
}

// Presigning is local computation (SigV4 over the request), so this needs no
// network and no live MinIO.
//
// The invariant under test is the one P-090 depends on: a presigned URL is
// handed to the BROWSER (batch-prediction results, P-081), so its host is
// whatever Endpoint was configured with — and a SigV4 presignature is bound to
// that host. Pointing AIFORGE_STORAGE_ENDPOINT at the compose-internal
// `http://minio:9000` therefore yields URLs the browser can neither resolve nor
// re-sign, while server-side uploads keep working — the failure only surfaces
// on a user's first download. Deployments must set the PUBLIC host
// (https://s3.<domain>); see docs/DEPLOY_VPS.md.
func TestPresignGetUsesConfiguredEndpointHost(t *testing.T) {
	const endpoint = "https://s3.example.com"
	c := newTestClient(t, endpoint)

	raw, err := c.PresignGet(context.Background(), "batch-predictions/ws-1/results/out.csv", 15*time.Minute)
	if err != nil {
		t.Fatalf("PresignGet: %v", err)
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse presigned url %q: %v", raw, err)
	}

	if got, want := u.Host, "s3.example.com"; got != want {
		t.Errorf("presigned host = %q, want %q (the browser must be able to reach this host)", got, want)
	}
	if got := u.Scheme; got != "https" {
		t.Errorf("presigned scheme = %q, want https", got)
	}
	// Path-style addressing: the bucket is in the path, not the hostname. A
	// virtual-host-style URL (aiforge.s3.example.com) would need a wildcard DNS
	// entry and TLS cert the VPS does not have.
	if !strings.HasPrefix(u.Path, "/aiforge/") {
		t.Errorf("presigned path = %q, want path-style /aiforge/... prefix", u.Path)
	}
	if !strings.Contains(u.Path, "batch-predictions/ws-1/results/out.csv") {
		t.Errorf("presigned path = %q, want it to contain the object key", u.Path)
	}
	// Without an expiry it is not actually a presigned URL.
	if q := u.Query(); q.Get("X-Amz-Expires") == "" || q.Get("X-Amz-Signature") == "" {
		t.Errorf("presigned url missing SigV4 query params: %q", u.RawQuery)
	}
}

// The signature is computed over the host, which is why the endpoint cannot be
// swapped by a proxy rewriting Host: two endpoints produce two different
// signatures for the same key.
func TestPresignSignatureIsBoundToHost(t *testing.T) {
	const key = "datasets/ws-1/v1/data.csv"
	ctx := context.Background()

	pub, err := newTestClient(t, "https://s3.example.com").PresignGet(ctx, key, 15*time.Minute)
	if err != nil {
		t.Fatalf("presign public: %v", err)
	}
	internal, err := newTestClient(t, "http://minio:9000").PresignGet(ctx, key, 15*time.Minute)
	if err != nil {
		t.Fatalf("presign internal: %v", err)
	}

	sig := func(raw string) string {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatalf("parse %q: %v", raw, err)
		}
		return u.Query().Get("X-Amz-Signature")
	}
	if sig(pub) == sig(internal) {
		t.Fatal("signature identical across hosts — the host is no longer signed, so the " +
			"public/internal endpoint distinction this deployment relies on would be moot")
	}
}

func TestPresignGetRejectsEmptyKey(t *testing.T) {
	if _, err := newTestClient(t, "https://s3.example.com").PresignGet(context.Background(), "", time.Minute); err == nil {
		t.Fatal("expected an error for an empty key")
	}
}

func TestNewRequiresBucket(t *testing.T) {
	if _, err := New(context.Background(), Config{Endpoint: "https://s3.example.com"}); err == nil {
		t.Fatal("expected an error when bucket is empty")
	}
}
