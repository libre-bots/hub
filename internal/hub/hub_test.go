package hub_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/testkit"
)

func TestEveryBotCanCallTheHubServices(t *testing.T) {
	env := testkit.New(t)
	for _, bot := range []string{"alpha", "beta"} {
		conn := env.Conn(t, bot)
		ctx := context.Background()
		calls := map[string]error{}
		_, calls["guilds"] = hubv1.NewGuildServiceClient(conn).GuildJoined(ctx, &hubv1.GuildJoinedRequest{GuildId: 1 << 22})
		_, calls["privacy"] = hubv1.NewPrivacyServiceClient(conn).CountUserData(ctx, &hubv1.CountUserDataRequest{UserId: 7})
		_, calls["stats"] = hubv1.NewStatsServiceClient(conn).GetStats(ctx, &hubv1.GetStatsRequest{})
		_, calls["info"] = hubv1.NewInfoServiceClient(conn).GetInfo(ctx, &hubv1.GetInfoRequest{})
		for service, err := range calls {
			require.NoError(t, err, "%s as %s", service, bot)
		}
	}
}

func TestGuildCallsRejectInvalidIDs(t *testing.T) {
	env := testkit.New(t)
	c := client(t, env, "alpha")
	ctx := context.Background()
	for _, id := range []uint64{0, 1 << 63} {
		_, err := c.GuildJoined(ctx, &hubv1.GuildJoinedRequest{GuildId: id})
		requireReason(t, err, codes.InvalidArgument, hubv1.Reason_REASON_INVALID_ID)
		_, err = c.GuildLeft(ctx, &hubv1.GuildLeftRequest{GuildId: id})
		requireReason(t, err, codes.InvalidArgument, hubv1.Reason_REASON_INVALID_ID)
		_, err = c.GetGuildSettings(ctx, &hubv1.GetGuildSettingsRequest{GuildId: id})
		requireReason(t, err, codes.InvalidArgument, hubv1.Reason_REASON_INVALID_ID)
		_, err = c.UpdateGuildSettings(ctx, &hubv1.UpdateGuildSettingsRequest{GuildId: id, Locale: "de"})
		requireReason(t, err, codes.InvalidArgument, hubv1.Reason_REASON_INVALID_ID)
		_, err = c.SyncGuilds(ctx, &hubv1.SyncGuildsRequest{
			Shards: shards(1, 0),
			Guilds: []*hubv1.SyncedGuild{{GuildId: id}},
		})
		requireReason(t, err, codes.InvalidArgument, hubv1.Reason_REASON_INVALID_ID)
	}
}

func TestPrivacyCallsRejectInvalidIDs(t *testing.T) {
	env := privacyEnv(t, &testkit.FakeOwner{})
	c := privacyClient(t, env, "alpha")
	ctx := context.Background()

	calls := map[string]func() error{
		"CountUserData": func() error {
			_, err := c.CountUserData(ctx, &hubv1.CountUserDataRequest{})
			return err
		},
		"ExportUserData": func() error {
			_, err := c.ExportUserData(ctx, &hubv1.ExportUserDataRequest{})
			return err
		},
		"DeleteUserData": func() error {
			_, err := c.DeleteUserData(ctx, &hubv1.DeleteUserDataRequest{})
			return err
		},
		"RequestUserDeletion": func() error {
			_, err := c.RequestUserDeletion(ctx, &hubv1.RequestUserDeletionRequest{})
			return err
		},
		"CountGuildData": func() error {
			_, err := c.CountGuildData(ctx, &hubv1.CountGuildDataRequest{})
			return err
		},
		"DeleteGuildData": func() error {
			_, err := c.DeleteGuildData(ctx, &hubv1.DeleteGuildDataRequest{})
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			err := call()
			require.Equal(t, codes.InvalidArgument, status.Code(err))
			require.Equal(t, hubv1.Reason_REASON_INVALID_ID, server.ReasonOf(err))
		})
	}
}
