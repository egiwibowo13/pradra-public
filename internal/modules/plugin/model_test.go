package plugin

import "testing"

func TestTypeValid(t *testing.T) {
	for _, ty := range []Type{TypeAlgorithm, TypeConnector, TypeMetric, TypeTransform} {
		if !ty.Valid() {
			t.Errorf("%s should be valid", ty)
		}
	}
	if Type("hologram").Valid() {
		t.Error("unknown type should be invalid")
	}
}

func TestStatusTransitions(t *testing.T) {
	ok := [][2]Status{
		{StatusSubmitted, StatusValidated},
		{StatusValidated, StatusEnabled},
		{StatusEnabled, StatusDeprecated},
		{StatusEnabled, StatusDisabled},
		{StatusDeprecated, StatusEnabled},
		{StatusDisabled, StatusValidated},
	}
	for _, p := range ok {
		if !p[0].CanTransitionTo(p[1]) {
			t.Errorf("%s→%s should be allowed", p[0], p[1])
		}
	}
	bad := [][2]Status{
		{StatusSubmitted, StatusEnabled}, // must validate first
		{StatusDisabled, StatusEnabled},  // must re-validate
		{StatusValidated, StatusDeprecated},
	}
	for _, p := range bad {
		if p[0].CanTransitionTo(p[1]) {
			t.Errorf("%s→%s should be refused", p[0], p[1])
		}
	}
}

func TestValidateVersionRejectsMutableTag(t *testing.T) {
	in := &AddVersionInput{
		ImageRef:         "registry.example.com/algo:latest",
		ImageDigest:      "latest", // not a digest
		InterfaceVersion: "algorithm/v1",
		Manifest:         Manifest{Entrypoint: []string{"/run"}},
	}
	in.Normalize()
	if err := validateVersion(TypeAlgorithm, in); err == nil {
		t.Fatal("a mutable tag must be refused; only a sha256 digest is accepted")
	}
}

func TestValidateVersionAcceptsDigest(t *testing.T) {
	in := &AddVersionInput{
		ImageRef:         "registry.example.com/algo@sha256:" + hex64,
		ImageDigest:      "sha256:" + hex64,
		InterfaceVersion: "algorithm/v1",
		Manifest:         Manifest{Type: TypeAlgorithm, InterfaceVersion: "algorithm/v1", Entrypoint: []string{"/run"}},
	}
	in.Normalize()
	if err := validateVersion(TypeAlgorithm, in); err != nil {
		t.Fatalf("valid digest-pinned version rejected: %v", err)
	}
}

func TestValidateVersionRejectsUnsupportedInterface(t *testing.T) {
	in := &AddVersionInput{
		ImageRef:         "r/a@sha256:" + hex64,
		ImageDigest:      "sha256:" + hex64,
		InterfaceVersion: "algorithm/v9",
		Manifest:         Manifest{Entrypoint: []string{"/run"}},
	}
	in.Normalize()
	if err := validateVersion(TypeAlgorithm, in); err == nil {
		t.Fatal("unsupported interface version must be refused")
	}
}

func TestValidateVersionRejectsTypeMismatch(t *testing.T) {
	in := &AddVersionInput{
		ImageRef:         "r/a@sha256:" + hex64,
		ImageDigest:      "sha256:" + hex64,
		InterfaceVersion: "algorithm/v1",
		Manifest:         Manifest{Type: TypeMetric, Entrypoint: []string{"/run"}}, // claims metric
	}
	in.Normalize()
	if err := validateVersion(TypeAlgorithm, in); err == nil {
		t.Fatal("manifest type mismatch must be refused")
	}
}

func TestValidateVersionRejectsEgressOnNonConnector(t *testing.T) {
	in := &AddVersionInput{
		ImageRef:         "r/a@sha256:" + hex64,
		ImageDigest:      "sha256:" + hex64,
		InterfaceVersion: "algorithm/v1",
		Manifest:         Manifest{Entrypoint: []string{"/run"}, Egress: []string{"db.example.com:5432"}},
	}
	in.Normalize()
	if err := validateVersion(TypeAlgorithm, in); err == nil {
		t.Fatal("egress on a non-connector plugin must be refused")
	}
}

func TestParseRef(t *testing.T) {
	cases := []struct {
		in      string
		name    string
		version int
		wantErr bool
	}{
		{"plugin:xgb-fair", "xgb-fair", 0, false},
		{"plugin:xgb-fair@3", "xgb-fair", 3, false},
		{"xgb-fair", "xgb-fair", 0, false}, // prefix optional after trim
		{"plugin:", "", 0, true},
		{"plugin:x@0", "", 0, true},
		{"plugin:x@abc", "", 0, true},
	}
	for _, c := range cases {
		name, version, err := ParseRef(c.in)
		if c.wantErr {
			if err == nil {
				t.Errorf("ParseRef(%q) expected error", c.in)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseRef(%q) unexpected error: %v", c.in, err)
			continue
		}
		if name != c.name || version != c.version {
			t.Errorf("ParseRef(%q) = (%q,%d), want (%q,%d)", c.in, name, version, c.name, c.version)
		}
	}
}

func TestIsPluginAlgorithm(t *testing.T) {
	if !IsPluginAlgorithm("plugin:foo") {
		t.Error("plugin: prefix should be detected")
	}
	if IsPluginAlgorithm("lightgbm") {
		t.Error("built-in algorithm must not be treated as a plugin")
	}
}

const hex64 = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
