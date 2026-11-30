package guilds_test

import (
	"bytes"
	"context"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	"github.com/libre-bots/hub/internal/hub/guilds"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/testkit"
)

func TestWatchDeliversOwnShardsOnly(t *testing.T) {
	env := testkit.New(t)
	c := client(t, env, "alpha")
	join(t, c, gid(2), "en-US", 1)
	join(t, c, gid(3), "en-US", 1)
	stream, _ := watch(t, c, shards(2, 0))

	_, err := c.UpdateGuildSettings(context.Background(), &hubv1.UpdateGuildSettingsRequest{GuildId: gid(3), Locale: "fr"})
	require.NoError(t, err)
	_, err = c.UpdateGuildSettings(context.Background(), &hubv1.UpdateGuildSettingsRequest{GuildId: gid(2), Locale: "de"})
	require.NoError(t, err)

	select {
	case resp := <-recv(stream):
		require.Equal(t, gid(2), resp.Settings.GuildId)
		require.Equal(t, "de", resp.Settings.Locale)
	case <-time.After(5 * time.Second):
		require.FailNow(t, "no message")
	}
}

func TestWatchDoesNotDeliverOtherBots(t *testing.T) {
	env := testkit.New(t)
	stream, _ := watch(t, client(t, env, "alpha"), shards(1, 0))
	beta := client(t, env, "beta")
	join(t, beta, gid(2), "en-US", 1)
	_, err := beta.UpdateGuildSettings(context.Background(), &hubv1.UpdateGuildSettingsRequest{GuildId: gid(2), Locale: "de"})
	require.NoError(t, err)

	msgs := recv(stream)
	select {
	case <-msgs:
		require.FailNow(t, "alpha received an event of beta")
	case <-time.After(200 * time.Millisecond):
	}

	alpha := client(t, env, "alpha")
	join(t, alpha, gid(4), "en-US", 1)
	_, err = alpha.UpdateGuildSettings(context.Background(), &hubv1.UpdateGuildSettingsRequest{GuildId: gid(4), Locale: "fr"})
	require.NoError(t, err)
	select {
	case resp := <-msgs:
		require.Equal(t, gid(4), resp.Settings.GuildId)
	case <-time.After(5 * time.Second):
		require.FailNow(t, "no message")
	}
}

func TestWatchSkipsGuildThatLeft(t *testing.T) {
	n := server.NewLocalNotifier(8)
	env := testkit.New(t, testkit.WithNotifier(n))
	c := client(t, env, "alpha")
	join(t, c, gid(2), "en-US", 1)
	join(t, c, gid(4), "en-US", 1)
	stream, _ := watch(t, c, shards(2, 0))

	ctx := context.Background()
	_, err := c.GuildLeft(ctx, &hubv1.GuildLeftRequest{GuildId: gid(2)})
	require.NoError(t, err)
	require.NoError(t, n.Publish(ctx, server.Event{Topic: guilds.TopicSettings, Bot: "alpha", GuildID: gid(2)}))
	_, err = c.UpdateGuildSettings(ctx, &hubv1.UpdateGuildSettingsRequest{GuildId: gid(4), Locale: "fr"})
	require.NoError(t, err)

	select {
	case resp := <-recv(stream):
		require.Equal(t, gid(4), resp.Settings.GuildId)
	case <-time.After(5 * time.Second):
		require.FailNow(t, "no message")
	}
}

func TestWatchEndsWhenSubscriptionCloses(t *testing.T) {
	n := &closingNotifier{ch: make(chan server.Event)}
	env := testkit.New(t, testkit.WithNotifier(n))
	stream, _ := watch(t, client(t, env, "alpha"), shards(1, 0))
	close(n.ch)

	_, err := stream.Recv()
	require.Equal(t, codes.Unavailable, status.Code(err))
}

func TestWatchEndsOnShutdown(t *testing.T) {
	env := testkit.New(t)
	stream, _ := watch(t, client(t, env, "alpha"), shards(1, 0))

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	go env.Server.Shutdown(ctx)

	_, err := stream.Recv()
	require.Equal(t, codes.Unavailable, status.Code(err))
}

func TestWatchSubscriptionEndsWhenClientCancels(t *testing.T) {
	n := &recordingNotifier{Notifier: server.NewLocalNotifier(1), ctxs: make(chan context.Context, 1)}
	env := testkit.New(t, testkit.WithNotifier(n))
	_, cancel := watch(t, client(t, env, "alpha"), shards(1, 0))
	subCtx := <-n.ctxs
	require.NoError(t, subCtx.Err())

	cancel()
	select {
	case <-subCtx.Done():
	case <-time.After(time.Second):
		require.FailNow(t, "subscription context not done")
	}
}

func TestWatchCancelledByClientIsNotLogged(t *testing.T) {
	var buf lockedBuffer
	n := &recordingNotifier{Notifier: server.NewLocalNotifier(1), ctxs: make(chan context.Context, 1)}
	env := testkit.New(t, testkit.WithNotifier(n), testkit.WithLogger(slog.New(slog.NewTextHandler(&buf, nil))))
	stream, cancel := watch(t, client(t, env, "alpha"), shards(1, 0))
	subCtx := <-n.ctxs

	cancel()
	_, err := stream.Recv()
	require.Equal(t, codes.Canceled, status.Code(err))
	select {
	case <-subCtx.Done():
	case <-time.After(2 * time.Second):
		require.FailNow(t, "subscription not cancelled")
	}
	require.Never(t, func() bool { return buf.Len() > 0 }, 300*time.Millisecond, 10*time.Millisecond)
}

func watch(t *testing.T, c hubv1.GuildServiceClient, set *hubv1.ShardSet) (hubv1.GuildService_WatchGuildSettingsClient, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	stream, err := c.WatchGuildSettings(ctx, &hubv1.WatchGuildSettingsRequest{Shards: set})
	require.NoError(t, err)
	_, err = stream.Header()
	require.NoError(t, err)
	return stream, cancel
}

func recv(stream hubv1.GuildService_WatchGuildSettingsClient) <-chan *hubv1.WatchGuildSettingsResponse {
	ch := make(chan *hubv1.WatchGuildSettingsResponse, 1)
	go func() {
		resp, err := stream.Recv()
		if err == nil {
			ch <- resp
		}
	}()
	return ch
}

type closingNotifier struct{ ch chan server.Event }

func (n *closingNotifier) Publish(context.Context, server.Event) error { return nil }

func (n *closingNotifier) Subscribe(context.Context, string, string) <-chan server.Event { return n.ch }

type recordingNotifier struct {
	server.Notifier
	ctxs chan context.Context
}

func (n *recordingNotifier) Subscribe(ctx context.Context, topic, bot string) <-chan server.Event {
	n.ctxs <- ctx
	return n.Notifier.Subscribe(ctx, topic, bot)
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) Len() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Len()
}
