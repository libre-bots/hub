package github_test

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	toolsv1 "github.com/libre-bots/hub/gen/librebots/tools/v1"
	"github.com/libre-bots/hub/internal/store/sqlc"
	"github.com/libre-bots/hub/internal/tools/relay"
)

func defaultFilters() *toolsv1.Filters {
	return &toolsv1.Filters{Events: []*toolsv1.EventFilter{
		{Event: "push"},
		{Event: "pull_request", Actions: []string{"opened", "closed"}},
		{Event: "issues", Actions: []string{"opened", "closed"}},
		{Event: "release", Actions: []string{"published"}},
		{Event: "workflow_run", Actions: []string{"completed"}, Conclusions: []string{"failure"}},
	}}
}

func TestCreateConnectionWaitsForThePingWithTheDefaults(t *testing.T) {
	f := setup(t)
	resp := f.create(t, gid(1))
	conn := resp.Connection

	require.Len(t, conn.Id, 43)
	require.Equal(t, publicURL+"/github/"+conn.Id, conn.Url)
	require.Equal(t, gid(1), conn.GuildId)
	require.EqualValues(t, 101, conn.ChannelId)
	require.EqualValues(t, 201, conn.WebhookId)
	require.Equal(t, toolsv1.ConnectionStatus_CONNECTION_STATUS_WAITING_FOR_PING, conn.Status)
	require.Equal(t, toolsv1.TargetKind_TARGET_KIND_UNSPECIFIED, conn.TargetKind)
	require.Empty(t, conn.Target)
	require.Equal(t, toolsv1.ProblemKind_PROBLEM_KIND_UNSPECIFIED, conn.PauseReason)
	require.True(t, proto.Equal(defaultFilters(), conn.Filters), conn.Filters)
	require.Equal(t, f.env.Clock.Now(), conn.CreatedAt.AsTime())
	require.Nil(t, conn.LastDeliveryAt)

	secret, err := hex.DecodeString(resp.Secret)
	require.NoError(t, err)
	require.Len(t, secret, 32)

	other := f.create(t, gid(1))
	require.NotEqual(t, conn.Id, other.Connection.Id)
	require.NotEqual(t, resp.Secret, other.Secret)
}

func TestCreateConnectionStoresTheTokenAndSecretEncrypted(t *testing.T) {
	f := setup(t)
	resp := f.create(t, gid(1))
	row := f.stored(t, resp.Connection.Id)

	require.NotContains(t, string(row.WebhookToken), webhook(1).Token)
	require.NotContains(t, string(row.Secret), resp.Secret)
	token, err := f.box.Open(row.WebhookToken, relay.TokenName(row.ID))
	require.NoError(t, err)
	require.Equal(t, webhook(1).Token, string(token))
	secret, err := f.box.Open(row.Secret, relay.SecretName(row.ID))
	require.NoError(t, err)
	require.Equal(t, resp.Secret, string(secret))

	var filters relay.Filters
	require.NoError(t, json.Unmarshal(row.Filters, &filters))
	require.Equal(t, relay.DefaultFilters(), filters)
	require.Equal(t, sqlc.ToolsGithubStatusWaitingForPing, row.Status)
}

func TestCreateConnectionChecksItsInput(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	cases := []struct {
		name    string
		guild   uint64
		webhook *toolsv1.Webhook
		reason  hubv1.Reason
	}{
		{"no guild", 0, webhook(1), hubv1.Reason_REASON_INVALID_ID},
		{"no webhook", gid(1), nil, hubv1.Reason_REASON_INVALID_WEBHOOK},
		{"no channel", gid(1), &toolsv1.Webhook{WebhookId: 1, Token: "t"}, hubv1.Reason_REASON_INVALID_ID},
		{"no webhook id", gid(1), &toolsv1.Webhook{ChannelId: 1, Token: "t"}, hubv1.Reason_REASON_INVALID_ID},
		{"no token", gid(1), &toolsv1.Webhook{ChannelId: 1, WebhookId: 1}, hubv1.Reason_REASON_INVALID_WEBHOOK},
		{"token with a slash", gid(1), &toolsv1.Webhook{ChannelId: 1, WebhookId: 1, Token: "a/b"}, hubv1.Reason_REASON_INVALID_WEBHOOK},
		{"token too long", gid(1), &toolsv1.Webhook{ChannelId: 1, WebhookId: 1, Token: strings.Repeat("a", 101)}, hubv1.Reason_REASON_INVALID_WEBHOOK},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			_, err := f.c.CreateConnection(ctx, &toolsv1.CreateConnectionRequest{GuildId: tt.guild, Webhook: tt.webhook})
			requireReason(t, err, codes.InvalidArgument, tt.reason)
		})
	}
}

func TestCreateConnectionNeedsARegisteredGuild(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	_, err := f.c.CreateConnection(ctx, &toolsv1.CreateConnectionRequest{GuildId: gid(9), Webhook: webhook(1)})
	requireReason(t, err, codes.NotFound, hubv1.Reason_REASON_GUILD_NOT_REGISTERED)

	_, err = hubv1.NewGuildServiceClient(f.env.Conn(t, "tools")).GuildLeft(ctx, &hubv1.GuildLeftRequest{GuildId: gid(1)})
	require.NoError(t, err)
	_, err = f.c.CreateConnection(ctx, &toolsv1.CreateConnectionRequest{GuildId: gid(1), Webhook: webhook(1)})
	requireReason(t, err, codes.NotFound, hubv1.Reason_REASON_GUILD_NOT_REGISTERED)
}
