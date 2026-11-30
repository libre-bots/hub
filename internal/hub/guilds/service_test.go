package guilds_test

import (
	"context"
	"testing"

	"google.golang.org/grpc/codes"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	"github.com/libre-bots/hub/internal/testkit"
)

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
