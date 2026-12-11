package connector

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/google/uuid"
)

type fakeFetcher struct {
	key        string
	err        error
	gotWs      uuid.UUID
	gotName    string
	gotVersion int
	gotParams  map[string]string
	gotSecrets map[string]string
}

func (f *fakeFetcher) FetchPlugin(_ context.Context, ws uuid.UUID, name string, version int, params, secrets map[string]string) (string, error) {
	f.gotWs, f.gotName, f.gotVersion, f.gotParams, f.gotSecrets = ws, name, version, params, secrets
	return f.key, f.err
}

type fakeObjects struct {
	byKey  map[string]string
	gotKey string
}

func (o *fakeObjects) Get(_ context.Context, key string) (io.ReadCloser, error) {
	o.gotKey = key
	csv, ok := o.byKey[key]
	if !ok {
		return nil, errors.New("object not found")
	}
	return io.NopCloser(strings.NewReader(csv)), nil
}

func TestPluginAdapterFetch(t *testing.T) {
	f := &fakeFetcher{key: "plugin-io/ws/out/result.csv"}
	o := &fakeObjects{byKey: map[string]string{"plugin-io/ws/out/result.csv": "a,b\n1,2\n"}}
	a := NewPluginAdapter(f, o)

	ws := uuid.New()
	rc, err := a.Fetch(context.Background(), ws, SourceConfig{
		PluginName:    "my-source",
		PluginVersion: 3,
		PluginParams:  map[string]string{"table": "events"},
	}, Credential{Username: "u", Password: "p"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	defer rc.Close()
	body, _ := io.ReadAll(rc)
	if string(body) != "a,b\n1,2\n" {
		t.Errorf("wrong body: %q", body)
	}
	// Workspace + plugin ref + params + secrets threaded through.
	if f.gotWs != ws || f.gotName != "my-source" || f.gotVersion != 3 {
		t.Errorf("wrong dispatch args: ws=%v name=%q v=%d", f.gotWs, f.gotName, f.gotVersion)
	}
	if f.gotParams["table"] != "events" {
		t.Errorf("params not forwarded: %v", f.gotParams)
	}
	// Credential is forwarded as secret config, not the empty S3 fields.
	if f.gotSecrets["username"] != "u" || f.gotSecrets["password"] != "p" {
		t.Errorf("secrets not forwarded: %v", f.gotSecrets)
	}
	if _, ok := f.gotSecrets["access_key"]; ok {
		t.Error("empty credential fields must not be forwarded")
	}
	if o.gotKey != "plugin-io/ws/out/result.csv" {
		t.Errorf("wrong object key read: %q", o.gotKey)
	}
}

func TestPluginAdapterUnconfigured(t *testing.T) {
	a := NewPluginAdapter(nil, nil)
	if _, err := a.Fetch(context.Background(), uuid.New(), SourceConfig{PluginName: "x"}, Credential{}); err == nil {
		t.Fatal("an unconfigured plugin adapter must error")
	}
}

func TestPluginAdapterEmptyOutput(t *testing.T) {
	f := &fakeFetcher{key: ""} // plugin produced nothing
	o := &fakeObjects{byKey: map[string]string{}}
	a := NewPluginAdapter(f, o)
	if _, err := a.Fetch(context.Background(), uuid.New(), SourceConfig{PluginName: "x"}, Credential{}); err == nil {
		t.Fatal("empty plugin output must error")
	}
}

func TestPluginAdapterMissingName(t *testing.T) {
	a := NewPluginAdapter(&fakeFetcher{}, &fakeObjects{})
	if _, err := a.Fetch(context.Background(), uuid.New(), SourceConfig{}, Credential{}); err == nil {
		t.Fatal("missing plugin_name must error")
	}
}
