// Command api is Snipwise's control plane.
//
// It answers questions about identity, devices, entitlements and billing. It
// does not proxy clipboard data: ops and blobs move device to object store to
// device, and this process is only ever asked whether a user is allowed to do
// something. See PROJECT.md §4.2 before adding any endpoint that carries user
// content.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/snipwise/api/internal/httpapi"
	"github.com/snipwise/api/internal/identity"
	"github.com/snipwise/api/internal/migrate"
)

// version is stamped by the release pipeline.
var version = "dev"

func main() {
	if err := run(); err != nil {
		slog.Error("api stopped", slog.Any("err", err))
		os.Exit(1)
	}
}

func run() error {
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(log)

	addr := env("SNIPWISE_ADDR", "127.0.0.1:8080")
	// Hosting platforms (Fly.io, Railway, Render) hand the port in PORT and
	// expect the service on all interfaces behind their TLS edge.
	if port := os.Getenv("PORT"); port != "" && os.Getenv("SNIPWISE_ADDR") == "" {
		addr = "0.0.0.0:" + port
	}
	shutdownGrace := 15 * time.Second
	databaseURL := os.Getenv("SNIPWISE_DATABASE_URL")
	if databaseURL == "" {
		return errors.New("SNIPWISE_DATABASE_URL is required")
	}
	config, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return fmt.Errorf("invalid database configuration: %w", err)
	}
	config.MaxConns = 10
	pool, err := pgxpool.NewWithConfig(context.Background(), config)
	if err != nil {
		return fmt.Errorf("database pool unavailable: %w", err)
	}
	defer pool.Close()
	readyCtx, readyCancel := context.WithTimeout(context.Background(), 10*time.Second)
	if err := pool.Ping(readyCtx); err != nil {
		readyCancel()
		return fmt.Errorf("database unavailable: %w", err)
	}
	readyCancel()
	maxDevices := int32(1)
	if raw := os.Getenv("SNIPWISE_BETA_MAX_DEVICES"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 1 && n <= 10 {
			maxDevices = int32(n)
		} else {
			return errors.New("invalid SNIPWISE_BETA_MAX_DEVICES")
		}
	}

	// Bring the schema up to date before serving. SNIPWISE_AUTO_MIGRATE=0
	// turns this off for operators who apply migrations with Atlas directly.
	if os.Getenv("SNIPWISE_AUTO_MIGRATE") != "0" {
		migrateCtx, migrateCancel := context.WithTimeout(context.Background(), 2*time.Minute)
		applied, err := migrate.Apply(migrateCtx, pool)
		migrateCancel()
		if err != nil {
			return fmt.Errorf("database migration failed: %w", err)
		}
		if len(applied) > 0 {
			log.Info("database migrated", slog.Any("applied", applied))
		}
	}

	// Readiness covers the schema too: an empty database must not look healthy.
	readiness := func(ctx context.Context) error {
		if err := pool.Ping(ctx); err != nil {
			return err
		}
		return httpapi.CheckSchema(ctx, pool)
	}
	schemaCtx, schemaCancel := context.WithTimeout(context.Background(), 10*time.Second)
	if err := httpapi.CheckSchema(schemaCtx, pool); err != nil {
		log.Error("database not ready", slog.Any("err", err))
	}
	schemaCancel()
	accounts := httpapi.NewAccounts(pool, maxDevices)
	if header := os.Getenv("SNIPWISE_CLIENT_IP_HEADER"); header != "" {
		accounts.SetClientIPHeader(header)
	}
	if clientID := os.Getenv("SNIPWISE_GOOGLE_CLIENT_ID"); clientID != "" {
		accounts.SetGoogleVerifier(identity.GoogleTokenVerifier{ClientID: clientID})
	}
	srv := &http.Server{
		Addr:              addr,
		Handler:           httpapi.New(httpapi.Deps{Log: log, Version: version, Accounts: accounts, Readiness: readiness}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	serveErr := make(chan error, 1)
	go func() {
		log.Info("api listening", slog.String("addr", addr), slog.String("version", version))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
		}
	}()

	select {
	case <-ctx.Done():
	case err := <-serveErr:
		return fmt.Errorf("api listener failed: %w", err)
	}
	log.Info("api shutting down", slog.Duration("grace", shutdownGrace))

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownGrace)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("graceful shutdown failed: %w", err)
	}
	return nil
}

func env(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}
