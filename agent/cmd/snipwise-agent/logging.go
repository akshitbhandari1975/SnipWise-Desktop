package main

// GUI-subsystem builds have no stderr, so every slog record would vanish;
// the diagnostics log in the user's private data directory is where field
// failures (drag-out among them) become analyzable. The multi-handler keeps
// stderr for console runs and appends the same records to the file.

import (
	"context"
	"io"
	"log/slog"
	"os"
)

type multiHandler struct {
	streams []slog.Handler
}

func newMultiHandler(console, logFile io.Writer, level slog.Leveler) *multiHandler {
	return &multiHandler{streams: []slog.Handler{
		slog.NewTextHandler(console, &slog.HandlerOptions{Level: level}),
		slog.NewTextHandler(logFile, &slog.HandlerOptions{Level: level}),
	}}
}

// diagnosticsSink returns the field log's writer when the diagnostics file is
// available, otherwise io.Discard keeps the GUI build from blocking on it.
func diagnosticsSink(diag *os.File, openErr error) io.Writer {
	if openErr != nil || diag == nil {
		return io.Discard
	}
	return diag
}

func (h *multiHandler) Enabled(ctx context.Context, level slog.Level) bool {
	for _, stream := range h.streams {
		if stream.Enabled(ctx, level) {
			return true
		}
	}
	return false
}

func (h *multiHandler) Handle(ctx context.Context, record slog.Record) error {
	var first error
	for _, stream := range h.streams {
		if !stream.Enabled(ctx, record.Level) {
			continue
		}
		if err := stream.Handle(ctx, record.Clone()); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func (h *multiHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	next := &multiHandler{streams: make([]slog.Handler, 0, len(h.streams))}
	for _, stream := range h.streams {
		next.streams = append(next.streams, stream.WithAttrs(attrs))
	}
	return next
}

func (h *multiHandler) WithGroup(name string) slog.Handler {
	next := &multiHandler{streams: make([]slog.Handler, 0, len(h.streams))}
	for _, stream := range h.streams {
		next.streams = append(next.streams, stream.WithGroup(name))
	}
	return next
}
