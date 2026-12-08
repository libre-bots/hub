package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/libre-bots/hub/internal/inbound"
	"github.com/libre-bots/hub/internal/store"
	"github.com/libre-bots/hub/internal/tools/relay"
)

const (
	openAttemptTimeout = 5 * time.Second
	openDeadline       = 30 * time.Second
)

func serve(ctx context.Context, getenv func(string) string, stderr io.Writer) error {
	cfg, err := loadConfig(getenv, os.ReadFile)
	if err != nil {
		return err
	}
	logger := slog.New(slog.NewJSONHandler(stderr, nil))
	box, err := relay.NewBox(cfg.Key)
	if err != nil {
		return fmt.Errorf("INBOUND_KEY_FILE: %w", err)
	}

	if _, err := pgxpool.ParseConfig(cfg.DatabaseURL); err != nil {
		return errors.New("DATABASE_URL: cannot be parsed")
	}
	pool, err := store.OpenRetrying(ctx, cfg.DatabaseURL, openAttemptTimeout, openDeadline)
	if err != nil {
		return cancelledIsClean(ctx, err)
	}
	defer pool.Close()
	if err := store.Migrate(ctx, pool); err != nil {
		return cancelledIsClean(ctx, fmt.Errorf("migrate: %w", err))
	}

	in := inbound.New(inbound.Options{
		Pool:       pool,
		Box:        box,
		Now:        func() time.Time { return time.Now().UTC() },
		Logger:     logger,
		DiscordURL: strings.TrimRight(cfg.DiscordURL, "/"),
		Workers:    cfg.Workers,
		UserAgent:  "DiscordBot (https://github.com/libre-bots/hub, " + version + ")",
	})
	lis, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler:           in.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       time.Minute,
		WriteTimeout:      time.Minute,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}
	logger.Info("listening", "addr", lis.Addr().String(), "version", version, "workers", cfg.Workers)

	workCtx, stopWork := context.WithCancel(ctx)
	defer stopWork()
	workDone := make(chan struct{})
	go func() {
		defer close(workDone)
		in.Run(workCtx)
	}()
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(lis) }()

	var result error
	select {
	case err := <-serveErr:
		if !errors.Is(err, http.ErrServerClosed) {
			result = err
		}
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	stopWork()
	<-workDone
	return result
}

func cancelledIsClean(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return nil
	}
	return err
}
