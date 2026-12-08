package github_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	toolsv1 "github.com/libre-bots/hub/gen/librebots/tools/v1"
	"github.com/libre-bots/hub/internal/tools/relay"
)

func (f fixture) update(guild uint64, id string, w *toolsv1.Webhook, filters *toolsv1.Filters, paths ...string) (*toolsv1.Connection, error) {
	resp, err := f.c.UpdateConnection(context.Background(), &toolsv1.UpdateConnectionRequest{
		GuildId: guild, ConnectionId: id, Webhook: w, Filters: filters,
		UpdateMask: &fieldmaskpb.FieldMask{Paths: paths},
	})
	return resp.GetConnection(), err
}

func TestUpdateConnectionChangesOnlyTheNamedFilters(t *testing.T) {
	f := setup(t)
	id := f.create(t, gid(1)).Connection.Id
	given := &toolsv1.Filters{
		Events:       []*toolsv1.EventFilter{{Event: "issues", Actions: []string{"opened"}}},
		Branches:     []string{"main", "release/*"},
		Repositories: []string{"hub"},
		Labels:       []string{"bug"},
		IgnoredUsers: []string{"*[bot]"},
	}

	conn, err := f.update(gid(1), id, nil, given, "filters.branches", "filters.ignored_users")
	require.NoError(t, err)
	want := defaultFilters()
	want.Branches, want.IgnoredUsers = given.Branches, given.IgnoredUsers
	require.True(t, proto.Equal(want, conn.Filters), conn.Filters)

	conn, err = f.update(gid(1), id, nil, given, "filters")
	require.NoError(t, err)
	require.True(t, proto.Equal(given, conn.Filters), conn.Filters)

	conn, err = f.update(gid(1), id, nil, &toolsv1.Filters{}, "filters.labels", "filters.events")
	require.NoError(t, err)
	want = proto.Clone(given).(*toolsv1.Filters)
	want.Labels, want.Events = nil, nil
	require.True(t, proto.Equal(want, conn.Filters), conn.Filters)
	require.Equal(t, toolsv1.ConnectionStatus_CONNECTION_STATUS_WAITING_FOR_PING, conn.Status)
}

func TestUpdateConnectionRejectsInvalidMasksAndFilters(t *testing.T) {
	f := setup(t)
	id := f.create(t, gid(1)).Connection.Id
	cases := []struct {
		name    string
		filters *toolsv1.Filters
		paths   []string
	}{
		{"no path", nil, nil},
		{"unknown path", nil, []string{"secret"}},
		{"unknown filter", nil, []string{"filters.authors"}},
		{"event in capitals", &toolsv1.Filters{Events: []*toolsv1.EventFilter{{Event: "Push"}}}, []string{"filters.events"}},
		{"empty event", &toolsv1.Filters{Events: []*toolsv1.EventFilter{{}}}, []string{"filters"}},
		{"repeated event", &toolsv1.Filters{Events: []*toolsv1.EventFilter{{Event: "push"}, {Event: "push"}}}, []string{"filters.events"}},
		{"invalid action", &toolsv1.Filters{Events: []*toolsv1.EventFilter{{Event: "issues", Actions: []string{"open ed"}}}}, []string{"filters.events"}},
		{"unsupported event", &toolsv1.Filters{Events: []*toolsv1.EventFilter{{Event: "star"}}}, []string{"filters.events"}},
		{"unsupported action", &toolsv1.Filters{Events: []*toolsv1.EventFilter{{Event: "pull_request", Actions: []string{"labeled"}}}}, []string{"filters.events"}},
		{"action on push", &toolsv1.Filters{Events: []*toolsv1.EventFilter{{Event: "push", Actions: []string{"opened"}}}}, []string{"filters.events"}},
		{"conclusions without them", &toolsv1.Filters{Events: []*toolsv1.EventFilter{{Event: "issues", Conclusions: []string{"failure"}}}}, []string{"filters.events"}},
		{"invalid conclusion", &toolsv1.Filters{Events: []*toolsv1.EventFilter{{Event: "workflow_run", Conclusions: []string{""}}}}, []string{"filters.events"}},
		{"empty branch", &toolsv1.Filters{Branches: []string{""}}, []string{"filters.branches"}},
		{"long label", &toolsv1.Filters{Labels: []string{strings.Repeat("a", 256)}}, []string{"filters.labels"}},
		{"control character", &toolsv1.Filters{Repositories: []string{"a\nb"}}, []string{"filters.repositories"}},
		{"too many users", &toolsv1.Filters{IgnoredUsers: make([]string, 101)}, []string{"filters.ignored_users"}},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			_, err := f.update(gid(1), id, nil, tt.filters, tt.paths...)
			requireReason(t, err, codes.InvalidArgument, hubv1.Reason_REASON_INVALID_SETTING)
		})
	}
	_, err := f.update(gid(1), id, &toolsv1.Webhook{ChannelId: 1, WebhookId: 1}, nil, "webhook")
	requireReason(t, err, codes.InvalidArgument, hubv1.Reason_REASON_INVALID_WEBHOOK)

	conn, err := f.update(gid(1), id, nil, &toolsv1.Filters{Labels: []string{strings.Repeat("a", 255)}}, "filters.labels")
	require.NoError(t, err)
	require.Len(t, conn.Filters.Labels, 1)
}

func TestANewWebhookEndsAPauseAndRemovesTheProblems(t *testing.T) {
	f := setup(t)
	conn := f.create(t, gid(1)).Connection
	f.pause(t, conn)
	require.Equal(t, 1, f.count(t, "tools_github_problems", conn.Id))

	updated, err := f.update(gid(1), conn.Id, webhook(2), nil, "webhook")
	require.NoError(t, err)
	require.Equal(t, toolsv1.ConnectionStatus_CONNECTION_STATUS_WAITING_FOR_PING, updated.Status)
	require.Equal(t, toolsv1.ProblemKind_PROBLEM_KIND_UNSPECIFIED, updated.PauseReason)
	require.EqualValues(t, 102, updated.ChannelId)
	require.EqualValues(t, 202, updated.WebhookId)
	require.Zero(t, f.count(t, "tools_github_problems", conn.Id))
	var revision int
	require.NoError(t, f.env.Pool.QueryRow(context.Background(),
		"SELECT webhook_revision FROM tools_github_connections WHERE id = $1", conn.Id).Scan(&revision))
	require.Equal(t, 1, revision)
	token, err := f.box.Open(f.stored(t, conn.Id).WebhookToken, relay.TokenName(conn.Id))
	require.NoError(t, err)
	require.Equal(t, webhook(2).Token, string(token))

	_, err = f.env.Pool.Exec(context.Background(),
		"UPDATE tools_github_connections SET target_kind = 'repository', target = 'a/b', status = 'active' WHERE id = $1", conn.Id)
	require.NoError(t, err)
	f.pause(t, updated)
	updated, err = f.update(gid(1), conn.Id, webhook(3), nil, "webhook")
	require.NoError(t, err)
	require.Equal(t, toolsv1.ConnectionStatus_CONNECTION_STATUS_ACTIVE, updated.Status)
	require.Equal(t, "a/b", updated.Target)
}

func TestUpdateConnectionOfAnotherGuildIsNotFound(t *testing.T) {
	f := setup(t)
	id := f.create(t, gid(1)).Connection.Id
	for _, ref := range []struct {
		guild uint64
		id    string
	}{{gid(2), id}, {gid(1), "unknown"}, {gid(1), "not/an/id"}} {
		_, err := f.update(ref.guild, ref.id, nil, &toolsv1.Filters{}, "filters.labels")
		requireReason(t, err, codes.NotFound, hubv1.Reason_REASON_CONNECTION_NOT_FOUND)
	}
}
