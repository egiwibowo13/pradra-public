package connector

import (
	"strings"
	"testing"
)

func TestBuildQuery(t *testing.T) {
	cases := []struct {
		name string
		typ  Type
		cfg  SourceConfig
		want string
	}{
		{"pg table", TypePostgres, SourceConfig{Table: "sales"}, `SELECT * FROM "sales"`},
		{"pg schema.table", TypePostgres, SourceConfig{Schema: "public", Table: "sales"}, `SELECT * FROM "public"."sales"`},
		{"mysql table", TypeMySQL, SourceConfig{Table: "sales"}, "SELECT * FROM `sales`"},
		{"custom query wins", TypePostgres, SourceConfig{Table: "sales", Query: "SELECT a FROM b"}, "SELECT a FROM b"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := buildQuery(c.typ, c.cfg); got != c.want {
				t.Fatalf("buildQuery = %q, want %q", got, c.want)
			}
		})
	}
}

func TestSQLAdapterDSN(t *testing.T) {
	pg := NewSQLAdapter(TypePostgres)
	driver, dsn, err := pg.dsn(SourceConfig{Host: "db", Port: 5432, Database: "app", SSLMode: "require"},
		Credential{Username: "u", Password: "p@ss"})
	if err != nil {
		t.Fatalf("pg dsn: %v", err)
	}
	if driver != "pgx" {
		t.Fatalf("pg driver = %q", driver)
	}
	if !strings.Contains(dsn, "db:5432") || !strings.Contains(dsn, "sslmode=require") {
		t.Fatalf("pg dsn missing host/sslmode: %q", dsn)
	}
	// The password must be URL-escaped, not raw.
	if strings.Contains(dsn, "p@ss") {
		t.Fatalf("pg dsn leaks unescaped password: %q", dsn)
	}

	my := NewSQLAdapter(TypeMySQL)
	driver, dsn, err = my.dsn(SourceConfig{Host: "db", Port: 3306, Database: "app"},
		Credential{Username: "u", Password: "pw"})
	if err != nil {
		t.Fatalf("mysql dsn: %v", err)
	}
	if driver != "mysql" {
		t.Fatalf("mysql driver = %q", driver)
	}
	if !strings.Contains(dsn, "tcp(db:3306)") || !strings.Contains(dsn, "/app") {
		t.Fatalf("mysql dsn wrong shape: %q", dsn)
	}
}
