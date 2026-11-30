package hub_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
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
