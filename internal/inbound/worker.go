package inbound

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/libre-bots/hub/internal/store/sqlc"
	"github.com/libre-bots/hub/internal/tools/relay"
)

const (
	// A claim outlasts the request timeout, so a message is claimed twice only when its worker died.
	claimLease   = 2 * time.Minute
	firstRetry   = 5 * time.Second
	maxRetry     = 15 * time.Minute
	finishWithin = 10 * time.Second
)

// claimTimeout keeps a slow claim from eating the lease that sending needs; a claim that times out after it committed
// is free again once its lease ends.
var claimTimeout = 10 * time.Second

// Run starts the workers and returns once all have stopped after ctx ends; a worker finishes the message it is
// sending first.
func (in *Inbound) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for range in.o.Workers {
		wg.Go(func() { in.work(ctx) })
	}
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
	claimCtx, cancelClaim := context.WithTimeout(ctx, claimTimeout)
	defer cancelClaim()
	row, err := sqlc.New(in.o.Pool).ClaimGitHubMessage(claimCtx, sqlc.ClaimGitHubMessageParams{
		Bot:           relay.Bot,
		Now:           now,
		ExpiredBefore: now.Add(-relay.MaxAge),
		LeaseUntil:    now.Add(claimLease),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("claim a message: %w", err)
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
	if err := in.record(ctx, row, result); err != nil {
		return true, fmt.Errorf("record the outcome of message %d: %w", row.ID, err)
	}
	return true, nil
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
			until := time.Now().Add(result.wait).UnixNano()
			for current := in.pausedUntil.Load(); until > current; current = in.pausedUntil.Load() {
				if in.pausedUntil.CompareAndSwap(current, until) {
					break
				}
			}
		}
		return q.RetryGitHubMessage(ctx, sqlc.RetryGitHubMessageParams{ID: row.ID, NextAttemptAt: now.Add(result.wait)})
	case gone:
		log.Warn("the webhook is gone, pausing the connection")
		guilds, err := q.PauseGitHubConnection(ctx, sqlc.PauseGitHubConnectionParams{
			ConnectionID: row.ConnectionID, WebhookRevision: row.WebhookRevision, Kind: sqlc.ToolsGithubProblemKindWebhookGone, Now: now,
		})
		if err != nil {
			return err
		}
		for _, guild := range guilds {
			in.o.ProblemRecorded(ctx, uint64(guild))
		}
		return q.RetryGitHubMessage(ctx, sqlc.RetryGitHubMessageParams{ID: row.ID, NextAttemptAt: now})
	}
	wait := min(firstRetry<<min(row.Attempts, 20), maxRetry)
	log.Warn("cannot reach discord, retrying later", "attempt", row.Attempts+1, "retry_in", wait.String())
	return q.RetryGitHubMessage(ctx, sqlc.RetryGitHubMessageParams{ID: row.ID, NextAttemptAt: now.Add(wait), Failed: 1})
}

// Sweep deletes the queued messages and the delivery ids older than relay.MaxAge and returns how many messages it
// dropped. The hub runs it every relay.SweepEvery, with or without the HTTP listener.
func Sweep(ctx context.Context, pool *pgxpool.Pool, now time.Time) (int64, error) {
	q, cutoff := sqlc.New(pool), now.Add(-relay.MaxAge)
	dropped, err := q.DeleteExpiredGitHubMessages(ctx, cutoff)
	if err != nil {
		return 0, fmt.Errorf("delete expired messages: %w", err)
	}
	if _, err := q.DeleteOldGitHubDeliveries(ctx, cutoff); err != nil {
		return dropped, fmt.Errorf("delete old deliveries: %w", err)
	}
	return dropped, nil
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
