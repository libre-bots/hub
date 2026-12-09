package inbound

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/libre-bots/hub/internal/store/sqlc"
	"github.com/libre-bots/hub/internal/tools/relay"
)

func (f *fixture) deliverNext(t *testing.T) bool {
	t.Helper()
	sent, err := f.in.deliverNext(context.Background())
	require.NoError(t, err)
	return sent
}

func respondWith(statuses ...int) func(string, int) (int, http.Header, string) {
	return func(_ string, n int) (int, http.Header, string) {
		if n <= len(statuses) {
			return statuses[n-1], nil, ""
		}
		return http.StatusNoContent, nil, ""
	}
}

func TestADeliveredMessageLeavesTheQueue(t *testing.T) {
	f := setup(t)
	f.connect(t, "conn", 1, relay.DefaultFilters())
	f.queue(t, "conn", `{"n": 1}`)

	require.True(t, f.deliverNext(t))
	require.False(t, f.deliverNext(t))
	require.Empty(t, f.queued(t, "conn"))
	sent := f.discord.requests()
	require.Len(t, sent, 1)
	require.Equal(t, "1", sent[0].webhook)
	require.Equal(t, tokenOf(1), sent[0].token)
	require.Equal(t, "with_components=true", sent[0].query)
	require.JSONEq(t, `{"n": 1}`, string(sent[0].body))
}

func TestARateLimitWaitsTheTimeDiscordGives(t *testing.T) {
	f := setup(t)
	f.connect(t, "conn", 1, relay.DefaultFilters())
	f.queue(t, "conn", `{"n": 1}`)
	f.discord.respond = func(string, int) (int, http.Header, string) {
		return http.StatusTooManyRequests, nil, `{"message": "You are being rate limited.", "retry_after": 3.5, "global": false}`
	}

	require.True(t, f.deliverNext(t))
	require.Equal(t, []queued{{Message: `{"n": 1}`, NextAttemptAt: f.clock.Now().Add(3500 * time.Millisecond)}}, f.queued(t, "conn"))
	require.False(t, f.deliverNext(t))
	require.Zero(t, f.in.pausedUntil.Load())

	f.discord.respond = func(string, int) (int, http.Header, string) {
		return http.StatusTooManyRequests, http.Header{"Retry-After": {"2"}, "X-Ratelimit-Global": {"true"}}, ""
	}
	f.clock.Advance(3500 * time.Millisecond)
	start := time.Now()
	require.True(t, f.deliverNext(t))
	require.Equal(t, f.clock.Now().Add(2*time.Second), f.queued(t, "conn")[0].NextAttemptAt)
	require.WithinDuration(t, start.Add(2*time.Second), time.Unix(0, f.in.pausedUntil.Load()), time.Second)
}

func TestWorkersFinishTheMessageTheyAreSending(t *testing.T) {
	f := setup(t)
	f.connect(t, "conn", 1, relay.DefaultFilters())
	f.queue(t, "conn", `{"n": 1}`)
	started, release := make(chan struct{}), make(chan struct{})
	f.discord.respond = func(string, int) (int, http.Header, string) {
		close(started)
		<-release
		return http.StatusNoContent, nil, ""
	}
	ctx, cancel := context.WithCancel(context.Background())
	var releaseOnce sync.Once
	letGo := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(func() {
		cancel()
		letGo()
	})
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.in.Run(ctx)
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the message was not sent")
	}
	cancel()
	select {
	case <-done:
		t.Fatal("Run returned while a message was being sent")
	case <-time.After(100 * time.Millisecond):
	}
	letGo()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return")
	}
	require.Empty(t, f.queued(t, "conn"))
}

func TestAGlobalRateLimitHoldsEveryWorker(t *testing.T) {
	f := setup(t)
	f.connect(t, "a", 1, relay.DefaultFilters())
	f.connect(t, "b", 2, relay.DefaultFilters())
	f.queue(t, "a", `{"n": 1}`)
	f.queue(t, "b", `{"n": 2}`)
	var mu sync.Mutex
	var times []time.Time
	f.discord.respond = func(string, int) (int, http.Header, string) {
		mu.Lock()
		defer mu.Unlock()
		times = append(times, time.Now())
		if len(times) == 1 {
			return http.StatusTooManyRequests, nil, `{"retry_after": 0.4, "global": true}`
		}
		return http.StatusNoContent, nil, ""
	}
	f.in.o.Workers = 1
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.in.Run(ctx)
	}()
	require.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(times) >= 2
	}, 5*time.Second, 10*time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not return")
	}
	require.GreaterOrEqual(t, times[1].Sub(times[0]), 350*time.Millisecond)
}

func TestServerErrorsRetryWithGrowingPausesAndKeepTheOrder(t *testing.T) {
	f := setup(t)
	f.connect(t, "conn", 1, relay.DefaultFilters())
	f.queue(t, "conn", `{"n": 1}`, `{"n": 2}`)
	f.discord.respond = respondWith(http.StatusInternalServerError, http.StatusBadGateway)

	require.True(t, f.deliverNext(t))
	rows := f.queued(t, "conn")
	require.Equal(t, queued{Message: `{"n": 1}`, Attempts: 1, NextAttemptAt: f.clock.Now().Add(5 * time.Second)}, rows[0])
	require.False(t, f.deliverNext(t), "the second message waits for the first")

	f.clock.Advance(5 * time.Second)
	require.True(t, f.deliverNext(t))
	require.Equal(t, queued{Message: `{"n": 1}`, Attempts: 2, NextAttemptAt: f.clock.Now().Add(10 * time.Second)}, f.queued(t, "conn")[0])

	f.clock.Advance(10 * time.Second)
	require.True(t, f.deliverNext(t))
	require.True(t, f.deliverNext(t))
	require.Empty(t, f.queued(t, "conn"))
	var order []string
	for _, s := range f.discord.requests() {
		order = append(order, string(s.body))
	}
	require.Equal(t, []string{`{"n": 1}`, `{"n": 1}`, `{"n": 1}`, `{"n": 2}`}, order)
}

func TestNetworkErrorsRetry(t *testing.T) {
	f := setup(t)
	f.connect(t, "conn", 1, relay.DefaultFilters())
	f.queue(t, "conn", `{"n": 1}`)
	f.discord.server.Close()

	require.True(t, f.deliverNext(t))
	require.Equal(t, 1, f.queued(t, "conn")[0].Attempts)
}

func TestRetriesWaitAtMostFifteenMinutes(t *testing.T) {
	f := setup(t)
	f.connect(t, "conn", 1, relay.DefaultFilters())
	f.queue(t, "conn", `{"n": 1}`)
	_, err := f.pool.Exec(context.Background(), "UPDATE tools_github_queue SET attempts = 40")
	require.NoError(t, err)
	f.discord.respond = respondWith(http.StatusServiceUnavailable)

	require.True(t, f.deliverNext(t))
	require.Equal(t, f.clock.Now().Add(15*time.Minute), f.queued(t, "conn")[0].NextAttemptAt)
}

func TestAGoneWebhookPausesTheConnectionOnce(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusUnauthorized} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			f := setup(t)
			f.connect(t, "conn", 1, relay.DefaultFilters())
			f.connect(t, "other", 2, relay.DefaultFilters())
			f.queue(t, "conn", `{"n": 1}`, `{"n": 2}`)
			f.discord.respond = func(webhook string, _ int) (int, http.Header, string) {
				if webhook == "1" {
					return status, nil, `{"message": "Unknown Webhook", "code": 10015}`
				}
				return http.StatusNoContent, nil, ""
			}

			require.True(t, f.deliverNext(t))
			c := f.connection(t, "conn")
			require.Equal(t, sqlc.ToolsGithubStatusPaused, c.Status)
			require.Equal(t, sqlc.ToolsGithubProblemKindWebhookGone, *c.PauseReason)
			require.Len(t, f.queued(t, "conn"), 2)
			require.Zero(t, f.queued(t, "conn")[0].Attempts)
			var problems int
			require.NoError(t, f.pool.QueryRow(context.Background(),
				"SELECT count(*) FROM tools_github_problems WHERE connection_id = 'conn' AND channel_id = 10").Scan(&problems))
			require.Equal(t, 1, problems)

			f.queue(t, "other", `{"n": 3}`)
			require.True(t, f.deliverNext(t))
			require.False(t, f.deliverNext(t))
			require.Len(t, f.discord.requests(), 2)

			_, err := f.pool.Exec(context.Background(), "UPDATE tools_github_connections SET status = 'active', pause_reason = NULL WHERE id = 'conn'")
			require.NoError(t, err)
			f.discord.respond = nil
			require.True(t, f.deliverNext(t))
			require.True(t, f.deliverNext(t))
			require.Empty(t, f.queued(t, "conn"))
		})
	}
}

func TestAPauseForAReplacedWebhookIsIgnored(t *testing.T) {
	f := setup(t)
	f.connect(t, "conn", 1, relay.DefaultFilters())
	f.queue(t, "conn", `{"n": 1}`)
	f.discord.respond = func(string, int) (int, http.Header, string) {
		_, err := f.pool.Exec(context.Background(), "UPDATE tools_github_connections SET webhook_id = 9, webhook_revision = webhook_revision + 1 WHERE id = 'conn'")
		require.NoError(t, err)
		return http.StatusNotFound, nil, ""
	}

	require.True(t, f.deliverNext(t))
	require.Equal(t, sqlc.ToolsGithubStatusWaitingForPing, f.connection(t, "conn").Status)
	require.Len(t, f.queued(t, "conn"), 1)
}

func TestAMessageDiscordRefusesIsDropped(t *testing.T) {
	f := setup(t)
	f.connect(t, "conn", 1, relay.DefaultFilters())
	f.queue(t, "conn", `{"n": 1}`, `{"n": 2}`)
	f.discord.respond = respondWith(http.StatusBadRequest)

	require.True(t, f.deliverNext(t))
	require.Equal(t, []queued{{Message: `{"n": 2}`, NextAttemptAt: f.clock.Now()}}, f.queued(t, "conn"))
}

func TestMessagesOlderThanTheMaxAgeAreDropped(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	f.connect(t, "conn", 1, relay.DefaultFilters())
	f.queue(t, "conn", `{"n": 1}`)
	_, err := sqlc.New(f.pool).InsertGitHubDelivery(ctx, sqlc.InsertGitHubDeliveryParams{ConnectionID: "conn", DeliveryID: "old", Now: f.clock.Now()})
	require.NoError(t, err)
	f.clock.Advance(time.Hour)
	f.queue(t, "conn", `{"n": 2}`)
	_, err = sqlc.New(f.pool).InsertGitHubDelivery(ctx, sqlc.InsertGitHubDeliveryParams{ConnectionID: "conn", DeliveryID: "new", Now: f.clock.Now()})
	require.NoError(t, err)
	f.clock.Advance(relay.MaxAge - time.Hour)

	require.False(t, f.deliverNext(t), "an expired message holds the connection until the sweep")
	dropped, err := Sweep(ctx, f.pool, f.clock.Now())
	require.NoError(t, err)
	require.EqualValues(t, 1, dropped)
	require.Equal(t, []queued{{Message: `{"n": 2}`, NextAttemptAt: f.clock.Now().Add(time.Hour - relay.MaxAge)}}, f.queued(t, "conn"))
	var deliveries []string
	rows, err := f.pool.Query(ctx, "SELECT delivery_id FROM tools_github_deliveries")
	require.NoError(t, err)
	for rows.Next() {
		var id string
		require.NoError(t, rows.Scan(&id))
		deliveries = append(deliveries, id)
	}
	require.Equal(t, []string{"new"}, deliveries)

	require.True(t, f.deliverNext(t))
	require.Len(t, f.discord.requests(), 1)
}

func TestMessagesOfALeftGuildWait(t *testing.T) {
	f := setup(t)
	f.connect(t, "conn", 1, relay.DefaultFilters())
	f.queue(t, "conn", `{"n": 1}`)
	_, err := f.pool.Exec(context.Background(), "UPDATE guilds SET left_at = $1", f.clock.Now())
	require.NoError(t, err)

	require.False(t, f.deliverNext(t))
	f.join(t, testGuild)
	require.True(t, f.deliverNext(t))
}

func TestSeveralWorkersSendEachMessageOnceAndInOrder(t *testing.T) {
	f := setup(t)
	// Claims run on the real clock here, so a lease cannot run out while its message is being sent.
	f.clock.Advance(time.Since(f.clock.Now()))
	f.in.o.Now = func() time.Time { return time.Now().UTC() }
	const connections, messages = 4, 25
	for c := range connections {
		id := fmt.Sprintf("conn-%d", c)
		f.connect(t, id, int64(c+1), relay.DefaultFilters())
		for n := range messages {
			f.queue(t, id, fmt.Sprintf(`{"n": %d}`, n))
		}
	}
	f.discord.respond = func(string, int) (int, http.Header, string) {
		time.Sleep(time.Duration(rand.IntN(3)) * time.Millisecond)
		return http.StatusNoContent, nil, ""
	}

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.in.Run(ctx)
	}()
	require.Eventually(t, func() bool {
		var left int
		require.NoError(t, f.pool.QueryRow(context.Background(), "SELECT count(*) FROM tools_github_queue").Scan(&left))
		return left == 0
	}, 20*time.Second, 20*time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not return")
	}

	got := map[string][]int{}
	for _, s := range f.discord.requests() {
		var m struct{ N int }
		require.NoError(t, json.Unmarshal(s.body, &m))
		got[s.webhook] = append(got[s.webhook], m.N)
	}
	require.Len(t, got, connections)
	for webhook, ns := range got {
		require.Len(t, ns, messages, webhook)
		for i, n := range ns {
			require.Equal(t, i, n, webhook)
		}
	}
}

func TestAPauseIsReportedWithItsGuild(t *testing.T) {
	f := setup(t)
	var guilds []uint64
	f.in.o.ProblemRecorded = func(_ context.Context, guild uint64) { guilds = append(guilds, guild) }
	f.connect(t, "conn", 1, relay.DefaultFilters())
	f.queue(t, "conn", `{"n": 1}`)
	f.discord.respond = respondWith(http.StatusNotFound, http.StatusNotFound)

	require.True(t, f.deliverNext(t))
	require.Equal(t, []uint64{testGuild}, guilds)
	_, err := f.pool.Exec(context.Background(), "UPDATE tools_github_connections SET status = 'active', pause_reason = NULL WHERE id = 'conn'")
	require.NoError(t, err)
	_, err = f.pool.Exec(context.Background(), "UPDATE tools_github_connections SET webhook_id = 2, webhook_revision = webhook_revision + 1 WHERE id = 'conn'")
	require.NoError(t, err)
	f.discord.respond = func(string, int) (int, http.Header, string) {
		_, err := f.pool.Exec(context.Background(), "UPDATE tools_github_connections SET webhook_id = 3, webhook_revision = webhook_revision + 1 WHERE id = 'conn'")
		require.NoError(t, err)
		return http.StatusNotFound, nil, ""
	}
	require.True(t, f.deliverNext(t))
	require.Equal(t, []uint64{testGuild}, guilds, "a replaced webhook is not reported")
}

func TestAClaimOfAStoppedWorkerIsTakenOverAfterItsLease(t *testing.T) {
	f := setup(t)
	f.connect(t, "conn", 1, relay.DefaultFilters())
	f.queue(t, "conn", `{"n": 1}`, `{"n": 2}`)
	now := f.clock.Now()
	_, err := sqlc.New(f.pool).ClaimGitHubMessage(context.Background(), sqlc.ClaimGitHubMessageParams{
		Bot: relay.Bot, Now: now, ExpiredBefore: now.Add(-relay.MaxAge), LeaseUntil: now.Add(claimLease),
	})
	require.NoError(t, err)

	require.False(t, f.deliverNext(t))
	f.clock.Advance(claimLease)
	require.True(t, f.deliverNext(t))
	require.True(t, f.deliverNext(t))
	require.Empty(t, f.queued(t, "conn"))
}

func TestAShorterGlobalRateLimitKeepsTheLongerPause(t *testing.T) {
	f := setup(t)
	f.connect(t, "conn", 1, relay.DefaultFilters())
	f.queue(t, "conn", `{"n": 1}`)
	later := time.Now().Add(time.Hour).UnixNano()
	f.in.pausedUntil.Store(later)
	f.discord.respond = func(string, int) (int, http.Header, string) {
		return http.StatusTooManyRequests, nil, `{"retry_after": 0.1, "global": true}`
	}

	require.True(t, f.deliverNext(t))
	require.Equal(t, later, f.in.pausedUntil.Load())
}

func TestASlowClaimGivesUpAndLeavesTheMessage(t *testing.T) {
	f := setup(t)
	f.connect(t, "conn", 1, relay.DefaultFilters())
	f.queue(t, "conn", `{"n": 1}`)
	config := f.pool.Config()
	config.MaxConns = 1
	small, err := pgxpool.NewWithConfig(context.Background(), config)
	require.NoError(t, err)
	t.Cleanup(small.Close)
	f.in.o.Pool = small
	saved := claimTimeout
	claimTimeout = 100 * time.Millisecond
	t.Cleanup(func() { claimTimeout = saved })
	held, err := small.Acquire(context.Background())
	require.NoError(t, err)
	t.Cleanup(held.Release)

	start := time.Now()
	sent, err := f.in.deliverNext(context.Background())
	require.False(t, sent)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Less(t, time.Since(start), 5*time.Second)
	var claimed *time.Time
	require.NoError(t, f.pool.QueryRow(context.Background(), "SELECT claimed_until FROM tools_github_queue").Scan(&claimed))
	require.Nil(t, claimed)

	held.Release()
	require.True(t, f.deliverNext(t))
	require.Empty(t, f.queued(t, "conn"))
}
