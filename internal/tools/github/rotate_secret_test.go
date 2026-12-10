package github_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	toolsv1 "github.com/libre-bots/hub/gen/librebots/tools/v1"
	"github.com/libre-bots/hub/internal/tools/relay"
)

func TestRotateSecretReplacesTheSecret(t *testing.T) {
	f := setup(t)
	created := f.create(t, gid(1))

	resp, err := f.c.RotateSecret(context.Background(), &toolsv1.RotateSecretRequest{GuildId: gid(1), ConnectionId: created.Connection.Id})
	require.NoError(t, err)
	require.Len(t, resp.Secret, 64)
	require.NotEqual(t, created.Secret, resp.Secret)
	require.Equal(t, created.Connection.Id, resp.Connection.Id)
	secret, err := f.box.Open(f.stored(t, created.Connection.Id).Secret, relay.SecretName(created.Connection.Id))
	require.NoError(t, err)
	require.Equal(t, resp.Secret, string(secret))

	_, err = f.c.RotateSecret(context.Background(), &toolsv1.RotateSecretRequest{GuildId: gid(2), ConnectionId: created.Connection.Id})
	requireReason(t, err, codes.NotFound, hubv1.Reason_REASON_CONNECTION_NOT_FOUND)
}

func TestRotateSecretChecksTheExpectedChannel(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	conn := f.create(t, gid(1)).Connection
	before := f.rowJSON(t, conn.Id)
	f.env.Clock.Advance(time.Minute)

	_, err := f.c.RotateSecret(ctx, &toolsv1.RotateSecretRequest{GuildId: gid(1), ConnectionId: conn.Id, ExpectedChannelId: conn.ChannelId + 1})
	requireReason(t, err, codes.FailedPrecondition, hubv1.Reason_REASON_CONNECTION_CHANGED)
	require.Equal(t, before, f.rowJSON(t, conn.Id))

	resp, err := f.c.RotateSecret(ctx, &toolsv1.RotateSecretRequest{GuildId: gid(1), ConnectionId: conn.Id, ExpectedChannelId: conn.ChannelId})
	require.NoError(t, err)
	secret, err := f.box.Open(f.stored(t, conn.Id).Secret, relay.SecretName(conn.Id))
	require.NoError(t, err)
	require.Equal(t, resp.Secret, string(secret))

	_, err = f.c.RotateSecret(ctx, &toolsv1.RotateSecretRequest{GuildId: gid(1), ConnectionId: conn.Id})
	require.NoError(t, err)

	for _, ref := range []struct {
		guild uint64
		id    string
	}{{gid(2), conn.Id}, {gid(1), "unknown"}} {
		_, err = f.c.RotateSecret(ctx, &toolsv1.RotateSecretRequest{GuildId: ref.guild, ConnectionId: ref.id, ExpectedChannelId: conn.ChannelId})
		requireReason(t, err, codes.NotFound, hubv1.Reason_REASON_CONNECTION_NOT_FOUND)
	}
}

func TestRotateSecretWaitsForAMoveInProgress(t *testing.T) {
	f := setup(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conn := f.create(t, gid(1)).Connection
	before := f.stored(t, conn.Id)

	move, err := f.env.Pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = move.Rollback(ctx) }()
	_, err = move.Exec(ctx, "UPDATE tools_github_connections SET channel_id = $1 WHERE id = $2", int64(conn.ChannelId+1), conn.Id)
	require.NoError(t, err)

	rotated := make(chan error, 1)
	go func() {
		_, err := f.c.RotateSecret(ctx, &toolsv1.RotateSecretRequest{GuildId: gid(1), ConnectionId: conn.Id, ExpectedChannelId: conn.ChannelId})
		rotated <- err
	}()
	require.Eventually(t, func() bool {
		var waiting bool
		err := f.env.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock' AND pid <> pg_backend_pid())`).Scan(&waiting)
		return err == nil && waiting
	}, 10*time.Second, 10*time.Millisecond)
	require.NoError(t, move.Commit(ctx))

	err = <-rotated
	requireReason(t, err, codes.FailedPrecondition, hubv1.Reason_REASON_CONNECTION_CHANGED)
	require.Equal(t, before.Secret, f.stored(t, conn.Id).Secret)
}
