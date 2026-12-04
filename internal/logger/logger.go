package logger

import (
	"io"
	"log/slog"
	"os"
)

func New(enabled bool, level slog.Level) *slog.Logger {
	var output io.Writer = os.Stderr
	if !enabled {
		output = io.Discard
	}
	return slog.New(slog.NewTextHandler(output, &slog.HandlerOptions{Level: level})).With("nf", "UDSF")
}
