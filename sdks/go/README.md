# aiforge-go — Go SDK

Official Go client for **Pradra Studio** (internal codename `aiforge`). A thin,
typed wrapper over the REST API. Stdlib-only — no third-party dependencies.

## Install

```bash
go get github.com/aiforge/aiforge-go
```

## Use

```go
import "github.com/aiforge/aiforge-go"

// Authenticate with a long-lived API token (aif_<8hex>.<32hex>)...
client := aiforge.New("https://your-host", aiforge.WithToken("aif_ab12cd34.<secret>"))

// ...or exchange credentials (stores the access token on the client):
client := aiforge.New("https://your-host")
client.Login(ctx, "you@example.com", "••••••••")

res, err := client.Predict(ctx, "CAPABILITY_KEY", map[string]any{"age": 30, "income": 50000})
if err != nil {
    // A non-2xx response is an *aiforge.APIError (Status, Code, RequestID, Details).
    var apiErr *aiforge.APIError
    if errors.As(err, &apiErr) { /* branch on apiErr.Code */ }
}
fmt.Println(res.Outputs) // map[prediction:yes]
```

## Develop

```bash
go test ./...            # SDK unit tests (httptest mock)
cd examples && go vet ./...     # verify the example compiles
```

## Versioning

The SDK version tracks the OpenAPI spec (`openapi/aiforge.yaml` `info.version`).
See [`../README.md`](../README.md).
