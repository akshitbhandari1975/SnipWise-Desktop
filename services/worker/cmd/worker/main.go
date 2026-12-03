// Command worker runs Snipwise's background jobs.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/snipwise/worker/internal/worker"
)

var version = "dev"

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(log)

	log.Info("worker starting", slog.String("version", version))

	// Phase 0 runs no jobs. Adding the first one means giving it an Interval
	// appropriate to how stale its data may get: Stripe reconciliation is
	// event-driven and rare, retention sweeps should run at least daily, and
	// token cleanup is a good fit for a slow hourly tick.
	runner := worker.NewRunner(log)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	runner.Start(ctx)
	<-ctx.Done()
	log.Info("worker shutting down")

	stopCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	<-stopCtx.Done()
	runner.Stop()
}
