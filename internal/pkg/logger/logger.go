// Package logger provides a thin wrapper around the standard library's
// structured logger (log/slog) so that all modules emit JSON logs with a
// consistent level and format. Replace the handler here to integrate with
// OpenTelemetry or Loki later without touching call sites.
package logger

import (
	"io"
	"log/slog"
	"os"
	"strings"
)

// New constructs a *slog.Logger at the given level writing JSON to dest.
// Pass nil for dest to default to os.Stdout.
func New(level string, dest io.Writer) *slog.Logger {
	if dest == nil {
		dest = os.Stdout
	}
	handler := slog.NewJSONHandler(dest, &slog.HandlerOptions{
		Level: parseLevel(level),
	})
	return slog.New(handler)
}

func parseLevel(level string) slog.Level {
	switch strings.ToLower(level) {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
