package config

import (
	"os"
	"testing"
	"time"
)

func TestLoadDefaults(t *testing.T) {
	for _, k := range []string{
		"AIFORGE_HTTP_ADDR", "AIFORGE_LOG_LEVEL", "AIFORGE_SHUTDOWN_TIMEOUT",
		"AIFORGE_DB_DSN", "AIFORGE_REDIS_ADDR",
	} {
		t.Setenv(k, "")
	}

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: unexpected error: %v", err)
	}
	if cfg.HTTPAddr != ":8080" {
		t.Errorf("HTTPAddr = %q, want %q", cfg.HTTPAddr, ":8080")
	}
	if cfg.LogLevel != "info" {
		t.Errorf("LogLevel = %q, want %q", cfg.LogLevel, "info")
	}
	if cfg.ShutdownTimeout != 15*time.Second {
		t.Errorf("ShutdownTimeout = %v, want 15s", cfg.ShutdownTimeout)
	}
}

func TestLoadInvalidLogLevel(t *testing.T) {
	t.Setenv("AIFORGE_LOG_LEVEL", "bogus")
	if _, err := Load(); err == nil {
		t.Fatal("expected error for invalid log level, got nil")
	}
}

func TestLoadOverrides(t *testing.T) {
	t.Setenv("AIFORGE_HTTP_ADDR", "127.0.0.1:9090")
	t.Setenv("AIFORGE_LOG_LEVEL", "DEBUG")
	t.Setenv("AIFORGE_SHUTDOWN_TIMEOUT", "30s")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.HTTPAddr != "127.0.0.1:9090" {
		t.Errorf("HTTPAddr = %q", cfg.HTTPAddr)
	}
	if cfg.LogLevel != "DEBUG" {
		t.Errorf("LogLevel = %q", cfg.LogLevel)
	}
	if cfg.ShutdownTimeout != 30*time.Second {
		t.Errorf("ShutdownTimeout = %v", cfg.ShutdownTimeout)
	}

	// Ensure we did not mutate the process env beyond t.Setenv.
	if os.Getenv("AIFORGE_HTTP_ADDR") != "127.0.0.1:9090" {
		t.Errorf("env not set as expected")
	}
}
