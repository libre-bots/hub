package github_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	toolsv1 "github.com/libre-bots/hub/gen/librebots/tools/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/store/sqlc"
	"github.com/libre-bots/hub/internal/testkit"
	"github.com/libre-bots/hub/internal/tools"
	"github.com/libre-bots/hub/internal/tools/github"
	"github.com/libre-bots/hub/internal/tools/relay"
)

const publicURL = "https://relay.example.org"

func TestMain(m *testing.M) {
	testkit.Main(m)
}

func gid(n uint64) uint64 { return n << 22 }

type fixture struct {
	c   toolsv1.GitHubServiceClient
	env *testkit.Env
	box *relay.Box
}

func setup(t *testing.T) fixture {
	t.Helper()
	key, err := relay.ParseKey([]byte(relay.NewKey()))
	require.NoError(t, err)
	box, err := relay.NewBox(key)
	require.NoError(t, err)
	env := testkit.New(t, testkit.WithServerSetup(func(s *server.Server) {
		tools.Register(s, github.Options{PublicURL: publicURL, Box: box})
	}))
	join(t, env, gid(1), gid(2), gid(3), gid(4))
	return fixture{c: toolsv1.NewGitHubServiceClient(env.Conn(t, tools.Bot)), env: env, box: box}
}

func join(t *testing.T, env *testkit.Env, guilds ...uint64) {
	t.Helper()
	c := hubv1.NewGuildServiceClient(env.Conn(t, tools.Bot))
	for _, guild := range guilds {
		_, err := c.GuildJoined(context.Background(), &hubv1.GuildJoinedRequest{GuildId: guild})
		require.NoError(t, err)
	}
}

func webhook(n uint64) *toolsv1.Webhook {
	return &toolsv1.Webhook{ChannelId: 100 + n, WebhookId: 200 + n, Token: "token-" + string(rune('a'+n))}
}

func (f fixture) create(t *testing.T, guild uint64) *toolsv1.CreateConnectionResponse {
	t.Helper()
	resp, err := f.c.CreateConnection(context.Background(), &toolsv1.CreateConnectionRequest{GuildId: guild, Webhook: webhook(1)})
	require.NoError(t, err)
	return resp
}

func (f fixture) stored(t *testing.T, id string) sqlc.ToolsGithubConnection {
	t.Helper()
	var r sqlc.ToolsGithubConnection
	err := f.env.Pool.QueryRow(context.Background(), `
		SELECT id, guild_id, channel_id, webhook_id, webhook_token, secret, filters, status
		FROM tools_github_connections WHERE id = $1`, id).
		Scan(&r.ID, &r.GuildID, &r.ChannelID, &r.WebhookID, &r.WebhookToken, &r.Secret, &r.Filters, &r.Status)
	require.NoError(t, err)
	return r
}

func (f fixture) rowJSON(t *testing.T, id string) string {
	t.Helper()
	var row string
	require.NoError(t, f.env.Pool.QueryRow(context.Background(),
		"SELECT to_jsonb(c)::text FROM tools_github_connections c WHERE id = $1", id).Scan(&row))
	return row
}

func (f fixture) pause(t *testing.T, conn *toolsv1.Connection) {
	t.Helper()
	var revision int32
	require.NoError(t, f.env.Pool.QueryRow(context.Background(),
		"SELECT webhook_revision FROM tools_github_connections WHERE id = $1", conn.Id).Scan(&revision))
	guilds, err := sqlc.New(f.env.Pool).PauseGitHubConnection(context.Background(), sqlc.PauseGitHubConnectionParams{
		ConnectionID: conn.Id, WebhookRevision: revision, Kind: sqlc.ToolsGithubProblemKindWebhookGone, Now: f.env.Clock.Now(),
	})
	require.NoError(t, err)
	require.Equal(t, []int64{int64(conn.GuildId)}, guilds)
	event := server.Event{Topic: github.TopicProblems, Bot: tools.Bot, GuildID: conn.GuildId}
	require.NoError(t, f.env.Server.Notifier().Publish(context.Background(), event))
}

func (f fixture) count(t *testing.T, table, connectionID string) int {
	t.Helper()
	var n int
	require.NoError(t, f.env.Pool.QueryRow(context.Background(),
		"SELECT count(*) FROM "+table+" WHERE connection_id = $1", connectionID).Scan(&n))
	return n
}

func requireReason(t *testing.T, err error, code codes.Code, want hubv1.Reason) {
	t.Helper()
	require.Error(t, err)
	require.Equal(t, code, status.Code(err), err)
	require.Equal(t, want, server.ReasonOf(err), err)
}
