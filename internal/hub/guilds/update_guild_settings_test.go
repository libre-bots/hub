package guilds_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/testkit"
)

func TestUpdateStoresLocale(t *testing.T) {
	env := testkit.New(t)
	c := client(t, env, "alpha")
	join(t, c, gid(2), "en-US", 1)
	resp, err := c.UpdateGuildSettings(context.Background(), &hubv1.UpdateGuildSettingsRequest{GuildId: gid(2), Locale: "es-419"})
	require.NoError(t, err)
	require.Equal(t, "es-419", resp.Settings.Locale)
	require.Equal(t, "es-419", locale(t, c, gid(2)))
}

func TestLocaleValidation(t *testing.T) {
	env := testkit.New(t)
	c := client(t, env, "alpha")
	ctx := context.Background()
	join(t, c, gid(2), "en-US", 1)
	for _, l := range []string{"de", "en-US", "es-419"} {
		_, err := c.UpdateGuildSettings(ctx, &hubv1.UpdateGuildSettingsRequest{GuildId: gid(2), Locale: l})
		require.NoError(t, err, l)
	}
	for _, l := range []string{"", "EN", "english", "de_DE"} {
		_, err := c.UpdateGuildSettings(ctx, &hubv1.UpdateGuildSettingsRequest{GuildId: gid(2), Locale: l})
		requireReason(t, err, codes.InvalidArgument, hubv1.Reason_REASON_INVALID_LOCALE)
	}
	_, err := c.GuildJoined(ctx, &hubv1.GuildJoinedRequest{GuildId: gid(4), PreferredLocale: "english"})
	requireReason(t, err, codes.InvalidArgument, hubv1.Reason_REASON_INVALID_LOCALE)
}

func TestUpdateWithFailingPublish(t *testing.T) {
	env := testkit.New(t, testkit.WithNotifier(failingPublish{server.NewLocalNotifier(1)}))
	c := client(t, env, "alpha")
	join(t, c, gid(2), "en-US", 1)
	_, err := c.UpdateGuildSettings(context.Background(), &hubv1.UpdateGuildSettingsRequest{GuildId: gid(2), Locale: "de"})
	requireReason(t, err, codes.Internal, hubv1.Reason_REASON_UNSPECIFIED)
	require.Equal(t, "de", loadRow(t, env, "alpha", gid(2)).locale)
}

type failingPublish struct{ server.Notifier }

func (failingPublish) Publish(context.Context, server.Event) error { return errors.New("bus down") }
