package guilds_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	"github.com/libre-bots/hub/internal/testkit"
)

func TestGetAndUpdateOfLeftGuild(t *testing.T) {
	env := testkit.New(t)
	c := client(t, env, "alpha")
	join(t, c, gid(2), "de", 1)
	_, err := c.GuildLeft(context.Background(), &hubv1.GuildLeftRequest{GuildId: gid(2)})
	require.NoError(t, err)

	_, err = c.GetGuildSettings(context.Background(), &hubv1.GetGuildSettingsRequest{GuildId: gid(2)})
	requireReason(t, err, codes.NotFound, hubv1.Reason_REASON_GUILD_NOT_REGISTERED)
	_, err = c.UpdateGuildSettings(context.Background(), &hubv1.UpdateGuildSettingsRequest{GuildId: gid(2), Locale: "fr"})
	requireReason(t, err, codes.NotFound, hubv1.Reason_REASON_GUILD_NOT_REGISTERED)
	_, err = c.UpdateGuildSettings(context.Background(), &hubv1.UpdateGuildSettingsRequest{GuildId: gid(7), Locale: "fr"})
	requireReason(t, err, codes.NotFound, hubv1.Reason_REASON_GUILD_NOT_REGISTERED)
}

func TestBotsDoNotSeeEachOther(t *testing.T) {
	env := testkit.New(t)
	join(t, client(t, env, "alpha"), gid(2), "de", 1)
	_, err := client(t, env, "beta").GetGuildSettings(context.Background(), &hubv1.GetGuildSettingsRequest{GuildId: gid(2)})
	requireReason(t, err, codes.NotFound, hubv1.Reason_REASON_GUILD_NOT_REGISTERED)
}
