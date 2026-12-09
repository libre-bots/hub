package github_test

import (
	"context"
	"testing"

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
