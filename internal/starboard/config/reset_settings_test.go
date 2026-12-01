package config_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

func TestResetSettings(t *testing.T) {
	c, _ := setup(t)
	ctx := context.Background()
	_, err := update(c, &starboardv1.Settings{GuildId: gid(1), Required: 7, SelfStars: true, RemoveAt: proto.Uint32(1)}, "required", "self_stars", "remove_at")
	require.NoError(t, err)
	_, err = c.SetEmojis(ctx, &starboardv1.SetEmojisRequest{GuildId: gid(1), Emojis: []*starboardv1.BoardEmoji{up(unicode("x"))}})
	require.NoError(t, err)
	_, err = c.SetTiers(ctx, &starboardv1.SetTiersRequest{GuildId: gid(1), Tiers: []*starboardv1.Tier{{Threshold: 4, Emoji: unicode("y")}}})
	require.NoError(t, err)

	resp, err := c.ResetSettings(ctx, &starboardv1.ResetSettingsRequest{GuildId: gid(1), Fields: []string{"required"}})
	require.NoError(t, err)
	require.EqualValues(t, 3, resp.Config.Settings.Required)
	require.True(t, resp.Config.Settings.SelfStars)
	require.EqualValues(t, 1, resp.Config.Settings.GetRemoveAt())
	require.Len(t, resp.Config.Emojis, 1)

	_, err = c.ResetSettings(ctx, &starboardv1.ResetSettingsRequest{GuildId: gid(1), Fields: []string{"nope"}})
	requireReason(t, err, hubv1.Reason_REASON_INVALID_SETTING)

	resp, err = c.ResetSettings(ctx, &starboardv1.ResetSettingsRequest{GuildId: gid(1)})
	require.NoError(t, err)
	require.Nil(t, resp.Config)
	got, err := c.GetConfig(ctx, &starboardv1.GetConfigRequest{GuildId: gid(1)})
	require.NoError(t, err)
	require.True(t, proto.Equal(defaultConfig(gid(1)), got.Config), got.Config)

	_, err = c.SetTiers(ctx, &starboardv1.SetTiersRequest{GuildId: gid(1), Tiers: []*starboardv1.Tier{{Threshold: 4, Emoji: unicode("y")}}})
	require.NoError(t, err)
	_, err = c.ResetSettings(ctx, &starboardv1.ResetSettingsRequest{GuildId: gid(1)})
	require.NoError(t, err)
	_, err = c.SetEmojis(ctx, &starboardv1.SetEmojisRequest{GuildId: gid(1)})
	require.NoError(t, err)
	got, err = c.GetConfig(ctx, &starboardv1.GetConfigRequest{GuildId: gid(1)})
	require.NoError(t, err)
	require.Empty(t, got.Config.Tiers)

	resp, err = c.ResetSettings(ctx, &starboardv1.ResetSettingsRequest{GuildId: gid(2), Fields: []string{"required"}})
	require.NoError(t, err)
	require.Nil(t, resp.Config)
}

func TestAWholeResetWaitsForAConfigBeingCreated(t *testing.T) {
	c, env := setup(t)
	ctx := context.Background()
	creation := holdConfigLock(t, env, gid(1))
	q := sqlc.New(creation)
	_, err := q.InsertStarboardDefaults(ctx, sqlc.InsertStarboardDefaultsParams{GuildID: int64(gid(1)), Now: env.Clock.Now()})
	require.NoError(t, err)

	reset := make(chan error, 1)
	go func() {
		_, err := c.ResetSettings(ctx, &starboardv1.ResetSettingsRequest{GuildId: gid(1)})
		reset <- err
	}()
	waitForLockWaiters(t, env, "advisory", "LockStarboardConfig", 1)
	star := "⭐"
	err = q.InsertStarboardEmoji(ctx, sqlc.InsertStarboardEmojiParams{GuildID: int64(gid(1)), Unicode: &star, Kind: sqlc.StarboardEmojiKindUp})
	require.NoError(t, err)
	require.NoError(t, creation.Commit(ctx))

	require.NoError(t, <-reset)
	settings, emojis := storedConfig(t, env, gid(1))
	require.Zero(t, settings)
	require.Empty(t, emojis)
}

func TestDefaultsMatchTheSchema(t *testing.T) {
	c, env := setup(t)
	_, err := env.Pool.Exec(context.Background(),
		`INSERT INTO starboard_settings (guild_id, updated_at) VALUES ($1, $2)`, int64(gid(1)), env.Clock.Now())
	require.NoError(t, err)
	resp, err := c.GetConfig(context.Background(), &starboardv1.GetConfigRequest{GuildId: gid(1)})
	require.NoError(t, err)

	reset, err := c.ResetSettings(context.Background(), &starboardv1.ResetSettingsRequest{GuildId: gid(1), Fields: allSettings})
	require.NoError(t, err)
	require.True(t, proto.Equal(resp.Config.Settings, reset.Config.Settings))

	require.True(t, proto.Equal(defaultConfig(gid(1)).Settings, resp.Config.Settings), resp.Config.Settings)
}

var allSettings = []string{
	"enabled", "channel_id", "required", "remove_at", "self_stars", "filter_bots", "react_on_post", "sync_edits",
	"sync_deletes", "on_post_deleted", "name_style", "mention_author", "show_avatar", "show_reply",
	"reupload_attachments", "jump_link", "links_as_text", "post_style", "max_content", "max_images", "max_embeds",
}
