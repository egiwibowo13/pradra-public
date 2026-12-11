// Separate module so the example doesn't pull into the SDK's own `go test ./...`.
// The replace points at the local SDK; drop it and pin a version once published.
module github.com/aiforge/aiforge-go/examples

go 1.21

require github.com/aiforge/aiforge-go v0.1.0

replace github.com/aiforge/aiforge-go => ../
