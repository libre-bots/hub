package tools_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	toolsv1 "github.com/libre-bots/hub/gen/librebots/tools/v1"
	"github.com/libre-bots/hub/internal/hub/privacy"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/store/sqlc"
	"github.com/libre-bots/hub/internal/testkit"
	"github.com/libre-bots/hub/internal/tools"
	"github.com/libre-bots/hub/internal/tools/github"
	"github.com/libre-bots/hub/internal/tools/relay"
)

const (
	guildA = 1 << 22
	guildB = 2 << 22
)

func setup(t *testing.T) (toolsv1.GitHubServiceClient, hubv1.PrivacyServiceClient, *testkit.Env) {
	t.Helper()
	key, err := relay.ParseKey([]byte(relay.NewKey()))
	require.NoError(t, err)
	box, err := relay.NewBox(key)
	require.NoError(t, err)
	env := testkit.New(t, testkit.WithServerSetup(func(s *server.Server) {
		tools.Register(s, github.Options{PublicURL: "https://relay.example.org", Box: box})
	}))
	conn := env.Conn(t, tools.Bot)
	guilds := hubv1.NewGuildServiceClient(conn)
	for _, g := range []uint64{guildA, guildB} {
		_, err := guilds.GuildJoined(context.Background(), &hubv1.GuildJoinedRequest{GuildId: g})
		require.NoError(t, err)
	}
	return toolsv1.NewGitHubServiceClient(conn), hubv1.NewPrivacyServiceClient(conn), env
}

func connect(t *testing.T, env *testkit.Env, c toolsv1.GitHubServiceClient, guild uint64) string {
	t.Helper()
	ctx := context.Background()
	resp, err := c.CreateConnection(ctx, &toolsv1.CreateConnectionRequest{
		GuildId: guild, Webhook: &toolsv1.Webhook{ChannelId: 10, WebhookId: 20, Token: "token"},
	})
	require.NoError(t, err)
	id := resp.Connection.Id
	q := sqlc.New(env.Pool)
	require.NoError(t, q.QueueGitHubMessage(ctx, sqlc.QueueGitHubMessageParams{ConnectionID: id, Message: []byte(`{}`), Now: env.Clock.Now()}))
	_, err = q.InsertGitHubDelivery(ctx, sqlc.InsertGitHubDeliveryParams{ConnectionID: id, DeliveryID: "d", Now: env.Clock.Now()})
	require.NoError(t, err)
	_, err = q.PauseGitHubConnection(ctx, sqlc.PauseGitHubConnectionParams{
		ConnectionID: id, WebhookRevision: 0, Kind: sqlc.ToolsGithubProblemKindWebhookGone, Now: env.Clock.Now(),
	})
	require.NoError(t, err)
	return id
}

func categories(in []*hubv1.CategoryCount) map[string]uint64 {
	out := map[string]uint64{}
	for _, c := range in {
		out[c.Category] = c.Count
	}
	return out
}

func rows(t *testing.T, env *testkit.Env, guild uint64) int {
	t.Helper()
	var n int
	require.NoError(t, env.Pool.QueryRow(context.Background(), `
		SELECT (SELECT count(*) FROM tools_github_connections WHERE guild_id = $1)
			+ (SELECT count(*) FROM tools_github_queue q JOIN tools_github_connections c ON c.id = q.connection_id WHERE c.guild_id = $1)
			+ (SELECT count(*) FROM tools_github_deliveries d JOIN tools_github_connections c ON c.id = d.connection_id WHERE c.guild_id = $1)
			+ (SELECT count(*) FROM tools_github_problems p JOIN tools_github_connections c ON c.id = p.connection_id WHERE c.guild_id = $1)`,
		int64(guild)).Scan(&n))
	return n
}

func TestCountsAndDeletesAGuildsConnections(t *testing.T) {
	c, p, env := setup(t)
	ctx := context.Background()
	connect(t, env, c, guildA)
	connect(t, env, c, guildA)
	connect(t, env, c, guildB)

	counted, err := p.CountGuildData(ctx, &hubv1.CountGuildDataRequest{GuildId: guildA})
	require.NoError(t, err)
	require.Equal(t, map[string]uint64{"github-connections": 2}, categories(counted.Categories))

	deleted, err := p.DeleteGuildData(ctx, &hubv1.DeleteGuildDataRequest{GuildId: guildA})
	require.NoError(t, err)
	require.Equal(t, map[string]uint64{"github-connections": 2}, categories(deleted.Deleted))
	require.Zero(t, rows(t, env, guildA))
	require.Equal(t, 4, rows(t, env, guildB))

	counted, err = p.CountGuildData(ctx, &hubv1.CountGuildDataRequest{GuildId: guildA})
	require.NoError(t, err)
	require.Empty(t, counted.Categories)
	deleted, err = p.DeleteGuildData(ctx, &hubv1.DeleteGuildDataRequest{GuildId: guildA})
	require.NoError(t, err)
	require.Empty(t, deleted.Deleted)
}

func TestNothingIsStoredAboutAPerson(t *testing.T) {
	c, p, env := setup(t)
	ctx := context.Background()
	connect(t, env, c, guildA)

	counted, err := p.CountUserData(ctx, &hubv1.CountUserDataRequest{UserId: 5})
	require.NoError(t, err)
	require.Empty(t, counted.Categories)
	exported, err := p.ExportUserData(ctx, &hubv1.ExportUserDataRequest{UserId: 5})
	require.NoError(t, err)
	require.Contains(t, exported.Json, `"data":{}`)
	deleted, err := p.DeleteUserData(ctx, &hubv1.DeleteUserDataRequest{UserId: 5})
	require.NoError(t, err)
	require.Empty(t, deleted.Deleted)
	require.Equal(t, 4, rows(t, env, guildA))
}

func TestTheCleanUpRemovesALeftGuildsConnections(t *testing.T) {
	c, _, env := setup(t)
	ctx := context.Background()
	connect(t, env, c, guildA)
	connect(t, env, c, guildB)
	_, err := hubv1.NewGuildServiceClient(env.Conn(t, tools.Bot)).GuildLeft(ctx, &hubv1.GuildLeftRequest{GuildId: guildA})
	require.NoError(t, err)
	env.Clock.Advance(31 * 24 * time.Hour)

	removed, err := privacy.RemoveLeftGuilds(ctx, env.Pool, env.Server.Owners(), env.Clock.Now())
	require.NoError(t, err)
	require.Equal(t, 1, removed)
	require.Zero(t, rows(t, env, guildA))
	require.Equal(t, 4, rows(t, env, guildB))
}
