package connector

import "testing"

func TestUpsertInputNormalizeDefaults(t *testing.T) {
	in := UpsertInput{Name: "  Sales  ", Type: TypePostgres, Config: SourceConfig{Host: "h", Database: "d", Table: "t"}}
	in.Normalize()
	if in.Name != "Sales" {
		t.Fatalf("name not trimmed: %q", in.Name)
	}
	if in.DatasetName != "Sales" {
		t.Fatalf("dataset_name should default to name, got %q", in.DatasetName)
	}
	if in.Config.Port != 5432 {
		t.Fatalf("postgres default port: got %d", in.Config.Port)
	}
	if in.Config.SSLMode != "disable" {
		t.Fatalf("postgres default sslmode: got %q", in.Config.SSLMode)
	}
	if in.SchemaMapping == nil {
		t.Fatal("schema_mapping should default to empty map")
	}

	my := UpsertInput{Name: "x", Type: TypeMySQL, Config: SourceConfig{Host: "h", Database: "d", Table: "t"}}
	my.Normalize()
	if my.Config.Port != 3306 {
		t.Fatalf("mysql default port: got %d", my.Config.Port)
	}
}

func TestUpsertInputValidate(t *testing.T) {
	cases := []struct {
		name    string
		in      UpsertInput
		wantErr bool
	}{
		{"ok postgres", UpsertInput{Name: "a", Type: TypePostgres, Config: SourceConfig{Host: "h", Database: "d", Table: "t"}}, false},
		{"ok s3", UpsertInput{Name: "a", Type: TypeS3, Config: SourceConfig{Bucket: "b", ObjectKey: "k.csv"}}, false},
		{"missing name", UpsertInput{Type: TypeS3, Config: SourceConfig{Bucket: "b", ObjectKey: "k"}}, true},
		{"bad type", UpsertInput{Name: "a", Type: Type("mongo")}, true},
		{"sql missing host", UpsertInput{Name: "a", Type: TypePostgres, Config: SourceConfig{Database: "d", Table: "t"}}, true},
		{"sql missing table and query", UpsertInput{Name: "a", Type: TypePostgres, Config: SourceConfig{Host: "h", Database: "d"}}, true},
		{"sql bad identifier", UpsertInput{Name: "a", Type: TypePostgres, Config: SourceConfig{Host: "h", Database: "d", Table: "users; drop"}}, true},
		{"s3 missing key", UpsertInput{Name: "a", Type: TypeS3, Config: SourceConfig{Bucket: "b"}}, true},
		{"enabled without schedule", UpsertInput{Name: "a", Type: TypeS3, Config: SourceConfig{Bucket: "b", ObjectKey: "k"}, Enabled: true}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.in.Normalize()
			err := c.in.Validate()
			if (err != nil) != c.wantErr {
				t.Fatalf("Validate() err=%v wantErr=%v", err, c.wantErr)
			}
		})
	}
}

func TestQuerySafeIdentifierAllowsQuery(t *testing.T) {
	// A custom query bypasses the identifier check on table/schema.
	in := UpsertInput{Name: "a", Type: TypePostgres, Config: SourceConfig{Host: "h", Database: "d", Query: "SELECT 1"}}
	in.Normalize()
	if err := in.Validate(); err != nil {
		t.Fatalf("custom query should validate: %v", err)
	}
}

func TestIsSafeIdentifier(t *testing.T) {
	ok := []string{"users", "sales_2024", "T"}
	bad := []string{"", "a b", "a;b", "a-b", `a"b`, "a.b"}
	for _, s := range ok {
		if !isSafeIdentifier(s) {
			t.Errorf("isSafeIdentifier(%q) = false, want true", s)
		}
	}
	for _, s := range bad {
		if isSafeIdentifier(s) {
			t.Errorf("isSafeIdentifier(%q) = true, want false", s)
		}
	}
}
