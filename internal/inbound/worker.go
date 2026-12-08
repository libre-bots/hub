package inbound

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/libre-bots/hub/internal/store/sqlc"
	"github.com/libre-bots/hub/internal/tools/relay"
)

const (
	// A claim outlasts the request timeout, so a message is claimed twice only when its worker died.
	claimLease   = 2 * time.Minute
	firstRetry   = 5 * time.Second
	maxRetry     = 15 * time.Minute
	sweepEvery   = time.Minute
	finishWithin = 10 * time.Second
)

// Run starts the workers and the sweep and returns once all have stopped after ctx ends; a worker finishes the
// message it is sending first.
func (in *Inbound) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for range in.o.Workers {
		wg.Go(func() { in.work(ctx) })
	}
	wg.Go(func() { in.sweep(ctx) })
	wg.Wait()
}

func (in *Inbound) work(ctx context.Context) {
	for ctx.Err() == nil {
		if wait := time.Until(time.Unix(0, in.pausedUntil.Load())); wait > 0 {
			sleep(ctx, wait, nil)
			continue
		}
		sent, err := in.deliverNext(ctx)
		if err != nil && ctx.Err() == nil {
			in.o.Logger.Error("cannot deliver a message", "error", err)
		}
		if !sent || err != nil {
			sleep(ctx, in.o.Poll, in.wake)
		}
	}
}

// deliverNext posts the next due message and reports whether there was one.
func (in *Inbound) deliverNext(ctx context.Context) (bool, error) {
	now := in.o.Now()
	row, err := sqlc.New(in.o.Pool).ClaimGitHubMessage(ctx, sqlc.ClaimGitHubMessageParams{
		Bot:           relay.Bot,
		Now:           now,
		ExpiredBefore: now.Add(-relay.MaxAge),
		LeaseUntil:    now.Add(claimLease),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// The message is claimed: send it and record the outcome even when ctx ends meanwhile.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), requestTimeout+finishWithin)
	defer cancel()
	var result outcome
	token, err := in.o.Box.Open(row.WebhookToken, relay.TokenName(row.ConnectionID))
	if err != nil {
		in.o.Logger.Error("cannot open a webhook token", "connection", row.ConnectionID, "error", err)
		result = outcome{kind: failed}
	} else {
		result = in.post(ctx, row.WebhookID, string(token), row.Message)
	}
	return true, in.record(ctx, row, result)
}

func (in *Inbound) record(ctx context.Context, row sqlc.ClaimGitHubMessageRow, result outcome) error {
	q, now := sqlc.New(in.o.Pool), in.o.Now()
	log := in.o.Logger.With("connection", row.ConnectionID, "message", row.ID, "status", result.status)
	switch result.kind {
	case delivered:
		return q.DeleteGitHubMessage(ctx, row.ID)
	case refused:
		log.Warn("discord refused a message, dropping it")
		return q.DeleteGitHubMessage(ctx, row.ID)
	case rateLimited:
		if result.global {
			in.pausedUntil.Store(time.Now().Add(result.wait).UnixNano())
		}
		return q.RetryGitHubMessage(ctx, sqlc.RetryGitHubMessageParams{ID: row.ID, NextAttemptAt: now.Add(result.wait)})
	case gone:
		log.Warn("the webhook is gone, pausing the connection")
		guilds, err := q.PauseGitHubConnection(ctx, sqlc.PauseGitHubConnectionParams{
			ConnectionID: row.ConnectionID, WebhookID: row.WebhookID, Kind: sqlc.ToolsGithubProblemKindWebhookGone, Now: now,
		})
		if err != nil {
			return err
		}
		if err := q.RetryGitHubMessage(ctx, sqlc.RetryGitHubMessageParams{ID: row.ID, NextAttemptAt: now}); err != nil {
			return err
		}
		for _, guild := range guilds {
			in.o.ProblemRecorded(ctx, uint64(guild))
		}
		return nil
	}
	wait := min(firstRetry<<min(row.Attempts, 20), maxRetry)
	log.Warn("cannot reach discord, retrying later", "attempt", row.Attempts+1, "retry_in", wait.String())
	return q.RetryGitHubMessage(ctx, sqlc.RetryGitHubMessageParams{ID: row.ID, NextAttemptAt: now.Add(wait), Failed: 1})
}

func (in *Inbound) sweep(ctx context.Context) {
	for ctx.Err() == nil {
		if err := in.sweepOnce(ctx); err != nil && ctx.Err() == nil {
			in.o.Logger.Error("cannot sweep the queue", "error", err)
		}
		sleep(ctx, sweepEvery, nil)
	}
}

// sweepOnce drops messages that waited longer than relay.MaxAge and forgets deliveries older than that.
func (in *Inbound) sweepOnce(ctx context.Context) error {
	q, cutoff := sqlc.New(in.o.Pool), in.o.Now().Add(-relay.MaxAge)
	dropped, err := q.DeleteExpiredGitHubMessages(ctx, cutoff)
	if err != nil {
		return err
	}
	if dropped > 0 {
		in.o.Logger.Warn("dropped messages that could not be posted within a day", "count", dropped)
	}
	_, err = q.DeleteOldGitHubDeliveries(ctx, cutoff)
	return err
}

func sleep(ctx context.Context, d time.Duration, wake <-chan struct{}) {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	case <-wake:
	}
}
