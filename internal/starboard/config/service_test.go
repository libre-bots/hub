package config_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/starboard"
	"github.com/libre-bots/hub/internal/starboard/config"
	"github.com/libre-bots/hub/internal/testkit"
)

func TestOtherScopesAreRejected(t *testing.T) {
	c, _ := setup(t)
	ctx := context.Background()
	_, err := c.SetEmojis(ctx, &starboardv1.SetEmojisRequest{GuildId: gid(1), Scope: 1})
	requireReason(t, err, hubv1.Reason_REASON_INVALID_SETTING)
	_, err = c.SetTiers(ctx, &starboardv1.SetTiersRequest{GuildId: gid(1), Scope: 1})
	requireReason(t, err, hubv1.Reason_REASON_INVALID_SETTING)
	_, err = c.ResetSettings(ctx, &starboardv1.ResetSettingsRequest{GuildId: gid(1), Scope: 1})
	requireReason(t, err, hubv1.Reason_REASON_INVALID_SETTING)
}

func TestWritesNotify(t *testing.T) {
	n := server.NewLocalNotifier(8)
	env := testkit.New(t, testkit.WithNotifier(n), testkit.WithServerSetup(starboard.Register))
	c := starboardv1.NewConfigServiceClient(env.Conn(t, starboard.Bot))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	events := n.Subscribe(ctx, config.TopicConfig, starboard.Bot)

	expect := func(write func() error, visible func() bool) {
		t.Helper()
		require.NoError(t, write())
		select {
		case e := <-events:
			require.Equal(t, server.Event{Topic: config.TopicConfig, Bot: starboard.Bot, GuildID: gid(1)}, e)
			require.True(t, visible())
		case <-time.After(5 * time.Second):
			require.FailNow(t, "no event")
		}
		select {
		case <-events:
			require.FailNow(t, "second event")
		case <-time.After(50 * time.Millisecond):
		}
	}
	current := func() *starboardv1.Config {
		resp, err := c.GetConfig(ctx, &starboardv1.GetConfigRequest{GuildId: gid(1)})
		require.NoError(t, err)
		return resp.Config
	}

	expect(func() error {
		_, err := update(c, &starboardv1.Settings{GuildId: gid(1), Required: 9}, "required")
		return err
	}, func() bool { return current().Settings.Required == 9 })
	_, err := update(c, &starboardv1.Settings{GuildId: gid(1), RemoveAt: proto.Uint32(9)}, "remove_at")
	requireReason(t, err, hubv1.Reason_REASON_INVALID_THRESHOLD)
	select {
	case <-events:
		require.FailNow(t, "event for a rejected update")
	case <-time.After(50 * time.Millisecond):
	}
	expect(func() error {
		_, err := c.SetEmojis(ctx, &starboardv1.SetEmojisRequest{GuildId: gid(1), Emojis: []*starboardv1.BoardEmoji{up(unicode("x"))}})
		return err
	}, func() bool { return len(current().Emojis) == 1 })
	expect(func() error {
		_, err := c.SetTiers(ctx, &starboardv1.SetTiersRequest{GuildId: gid(1), Tiers: []*starboardv1.Tier{{Threshold: 4, Emoji: unicode("y")}}})
		return err
	}, func() bool { return len(current().Tiers) == 1 })
	expect(func() error {
		_, err := c.ResetSettings(ctx, &starboardv1.ResetSettingsRequest{GuildId: gid(1), Fields: []string{"required"}})
		return err
	}, func() bool { return current().Settings.Required == 3 })
	expect(func() error {
		_, err := c.ResetSettings(ctx, &starboardv1.ResetSettingsRequest{GuildId: gid(1)})
		return err
	}, func() bool { return current() == nil })
}
