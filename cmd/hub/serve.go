package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"os"
	"runtime/debug"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"

	"github.com/libre-bots/hub/internal/hub"
	"github.com/libre-bots/hub/internal/hub/privacy"
	"github.com/libre-bots/hub/internal/hub/stats"
	"github.com/libre-bots/hub/internal/inbound"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/starboard"
	"github.com/libre-bots/hub/internal/starboard/entries"
	"github.com/libre-bots/hub/internal/store"
	"github.com/libre-bots/hub/internal/tools"
	"github.com/libre-bots/hub/internal/tools/github"
	"github.com/libre-bots/hub/internal/tools/relay"
)

var (
	listen             = net.Listen
	openAttemptTimeout = 5 * time.Second
	openDeadline       = 30 * time.Second
)

func serve(ctx context.Context, getenv func(string) string, stderr io.Writer) error {
	cfg, err := loadConfig(getenv, os.ReadFile)
	if err != nil {
		return err
	}
	logger := slog.New(slog.NewJSONHandler(stderr, nil))

	var creds credentials.TransportCredentials
	if cfg.TLSCertFile != "" && cfg.TLSKeyFile != "" {
		creds, err = credentials.NewServerTLSFromFile(cfg.TLSCertFile, cfg.TLSKeyFile)
		if err != nil {
			return fmt.Errorf("load tls certificate: %w", err)
		}
	}

	var box *relay.Box
	if cfg.Key != nil {
		if box, err = relay.NewBox(cfg.Key); err != nil {
			return fmt.Errorf("HUB_ENCRYPTION_KEY_FILE: %w", err)
		}
	}

	if _, err := pgxpool.ParseConfig(cfg.DatabaseURL); err != nil {
		return errors.New("DATABASE_URL: cannot be parsed")
	}
	pool, err := openWithRetry(ctx, cfg.DatabaseURL)
	if err != nil {
		return cancelledIsClean(ctx, err)
	}
	defer pool.Close()
	if err := store.Migrate(ctx, pool); err != nil {
		return cancelledIsClean(ctx, fmt.Errorf("migrate: %w", err))
	}

	now := func() time.Time { return time.Now().UTC() }
	bots := slices.Sorted(maps.Keys(cfg.Bots))
	srv := server.New(server.Options{
		Pool:       pool,
		Bots:       cfg.Bots,
		Reflection: cfg.Reflection,
		TLS:        creds,
		Now:        now,
		Logger:     logger,
		Version:    version,
	})

	hub.Register(srv)
	starboard.Register(srv)
	tools.Register(srv, github.Options{PublicURL: cfg.PublicURL, Box: box})

	lis, err := listen("tcp", cfg.ListenAddr)
	if err != nil {
		return err
	}
	var relayServer *http.Server
	var relayLis net.Listener
	var in *inbound.Inbound
	if cfg.HTTPAddr != "" {
		if relayLis, err = listen("tcp", cfg.HTTPAddr); err != nil {
			_ = lis.Close()
			return err
		}
		relayPool, err := openRelayPool(ctx, cfg)
		if err != nil {
			_ = lis.Close()
			_ = relayLis.Close()
			return err
		}
		defer relayPool.Close()
		in = inbound.New(inbound.Options{
			Pool:       relayPool,
			Box:        box,
			Now:        now,
			Logger:     logger,
			DiscordURL: cfg.DiscordURL,
			Workers:    cfg.Workers,
			UserAgent:  "DiscordBot (https://github.com/libre-bots/hub, " + version + ")",
			ProblemRecorded: func(ctx context.Context, guildID uint64) {
				event := server.Event{Topic: github.TopicProblems, Bot: tools.Bot, GuildID: guildID}
				if err := srv.Notifier().Publish(ctx, event); err != nil {
					logger.Error("cannot announce a connection problem", "guild", guildID, "error", err)
				}
			},
		})
		relayServer = &http.Server{
			Handler:           in.Handler(),
			ReadHeaderTimeout: 10 * time.Second,
			ReadTimeout:       time.Minute,
			WriteTimeout:      time.Minute,
			IdleTimeout:       2 * time.Minute,
			MaxHeaderBytes:    64 << 10,
			ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
		}
	}
	logger.Info("listening", "addr", lis.Addr().String(), "version", version, "bots", bots)
	if relayLis != nil {
		logger.Info("relay listening", "addr", relayLis.Addr().String(), "workers", cfg.Workers)
	}
	if len(bots) == 0 {
		logger.Warn("no bot is configured, every call will be rejected")
	}

	jobCtx, stopJobs := context.WithCancel(ctx)
	defer stopJobs()
	jobsDone := make(chan struct{})
	go func() {
		defer close(jobsDone)
		var wg sync.WaitGroup
		wg.Go(func() { runJobs(jobCtx, logger, pool, srv, bots, now) })
		wg.Go(func() { runRelaySweep(jobCtx, logger, pool, now) })
		wg.Wait()
	}()

	relayCtx, stopRelay := context.WithCancel(ctx)
	defer stopRelay()
	relayDone := make(chan struct{})
	serveErr := make(chan error, 2)
	if in != nil {
		go func() {
			defer close(relayDone)
			in.Run(relayCtx)
		}()
		go func() { serveErr <- relayServer.Serve(relayLis) }()
	} else {
		close(relayDone)
	}
	go func() { serveErr <- srv.Serve(lis) }()

	var result error
	select {
	case err := <-serveErr:
		if !errors.Is(err, grpc.ErrServerStopped) && !errors.Is(err, http.ErrServerClosed) {
			result = err
		}
	case <-ctx.Done():
	}
	stopJobs()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if relayServer != nil {
		if err := relayServer.Shutdown(shutdownCtx); err != nil {
			_ = relayServer.Close()
		}
	}
	stopRelay()
	srv.Shutdown(shutdownCtx)
	<-relayDone
	<-jobsDone
	return result
}

// openRelayPool opens the relay's own pool, so that GitHub's traffic and the workers cannot use up the hub's
// connections.
func openRelayPool(ctx context.Context, cfg config) (*pgxpool.Pool, error) {
	poolConfig, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		return nil, errors.New("DATABASE_URL: cannot be parsed")
	}
	poolConfig.MaxConns = int32(cfg.Workers + inbound.RequestConnections)
	return pgxpool.NewWithConfig(ctx, poolConfig)
}

func cancelledIsClean(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return nil
	}
	return err
}

func openWithRetry(ctx context.Context, url string) (*pgxpool.Pool, error) {
	deadline := time.Now().Add(openDeadline)
	for {
		attemptCtx, cancel := context.WithTimeout(ctx, openAttemptTimeout)
		pool, err := store.Open(attemptCtx, url)
		cancel()
		if err == nil {
			return pool, nil
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("open database: %w", err)
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("open database: %w", err)
		case <-time.After(time.Second):
		}
	}
}

func guarded(logger *slog.Logger, job string, f func()) {
	defer func() {
		if v := recover(); v != nil {
			logger.Error("job panicked", "job", job, "panic", v, "stack", string(debug.Stack()))
		}
	}()
	f()
}

// runRelaySweep runs even without the HTTP listener, so that queued messages never outlive a day.
func runRelaySweep(ctx context.Context, logger *slog.Logger, pool *pgxpool.Pool, now func() time.Time) {
	ticker := time.NewTicker(relay.SweepEvery)
	defer ticker.Stop()
	for {
		guarded(logger, "relay sweep", func() {
			dropped, err := inbound.Sweep(ctx, pool, now())
			if err != nil && ctx.Err() == nil {
				logger.Error("relay sweep failed", "error", err)
			} else if err == nil && dropped > 0 {
				logger.Warn("dropped relay messages that could not be posted in time", "count", dropped)
			}
		})
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func runJobs(
	ctx context.Context, logger *slog.Logger, pool *pgxpool.Pool, srv *server.Server,
	bots []string, now func() time.Time,
) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		guarded(logger, "retention", func() {
			removed, err := privacy.RemoveLeftGuilds(ctx, pool, srv.Owners(), now())
			if err != nil && ctx.Err() == nil {
				logger.Error("retention job failed", "error", err)
			} else if err == nil && removed > 0 {
				logger.Info("removed guilds", "count", removed)
			}
		})
		guarded(logger, "starboard claims", func() {
			cleared, err := entries.ClearStaleClaims(ctx, pool, now())
			if err != nil && ctx.Err() == nil {
				logger.Error("starboard claims job failed", "error", err)
			} else if err == nil && cleared > 0 {
				logger.Info("cleared starboard claims", "count", cleared)
			}
		})
		guarded(logger, "daily figures", func() {
			if err := stats.WriteDailyFigures(ctx, pool, bots, now()); err != nil && ctx.Err() == nil {
				logger.Error("daily figures job failed", "error", err)
			}
		})
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
