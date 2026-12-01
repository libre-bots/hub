package config_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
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

func TestConfigWritesNeedARegisteredGuild(t *testing.T) {
	c, env := setup(t)
	ctx := context.Background()
	writes := []struct {
		name  string
		write func(guild uint64) error
	}{
		{"UpdateSettings", func(guild uint64) error {
			_, err := update(c, &starboardv1.Settings{GuildId: guild, Required: 5}, "required")
			return err
		}},
		{"SetEmojis", func(guild uint64) error {
			_, err := c.SetEmojis(ctx, &starboardv1.SetEmojisRequest{GuildId: guild, Emojis: []*starboardv1.BoardEmoji{up(unicode("x"))}})
			return err
		}},
		{"SetTiers", func(guild uint64) error {
			_, err := c.SetTiers(ctx, &starboardv1.SetTiersRequest{GuildId: guild, Tiers: []*starboardv1.Tier{{Threshold: 4, Emoji: unicode("y")}}})
			return err
		}},
	}
	for i, tt := range writes {
		t.Run(tt.name, func(t *testing.T) {
			guild := gid(uint64(20 + i))
			_, err := hubv1.NewGuildServiceClient(env.Conn(t, "alpha")).GuildJoined(ctx, &hubv1.GuildJoinedRequest{GuildId: guild})
			require.NoError(t, err)
			requireNotRegistered(t, tt.write(guild))

			join(t, env, guild)
			resp, err := c.GetConfig(ctx, &starboardv1.GetConfigRequest{GuildId: guild})
			require.NoError(t, err)
			require.True(t, proto.Equal(defaultConfig(guild), resp.Config), resp.Config)
			require.NoError(t, tt.write(guild))

			_, err = hubv1.NewGuildServiceClient(env.Conn(t, starboard.Bot)).GuildLeft(ctx, &hubv1.GuildLeftRequest{GuildId: guild})
			require.NoError(t, err)
			requireNotRegistered(t, tt.write(guild))
		})
	}
}

func TestAWriteRacingAWholeResetLeavesAUsableConfig(t *testing.T) {
	c, env := setup(t)
	ctx := context.Background()
	writes := []struct {
		name  string
		write func(guild uint64) (*starboardv1.Config, error)
		want  func(cfg *starboardv1.Config)
	}{
		{"UpdateSettings", func(guild uint64) (*starboardv1.Config, error) {
			resp, err := update(c, &starboardv1.Settings{GuildId: guild, Required: 5}, "required")
			return resp.GetConfig(), err
		}, func(cfg *starboardv1.Config) { cfg.Settings.Required = 5 }},
		{"SetEmojis", func(guild uint64) (*starboardv1.Config, error) {
			resp, err := c.SetEmojis(ctx, &starboardv1.SetEmojisRequest{GuildId: guild, Emojis: []*starboardv1.BoardEmoji{up(unicode("👍"))}})
			return resp.GetConfig(), err
		}, func(cfg *starboardv1.Config) { cfg.Emojis = []*starboardv1.BoardEmoji{up(unicode("👍"))} }},
		{"SetTiers", func(guild uint64) (*starboardv1.Config, error) {
			resp, err := c.SetTiers(ctx, &starboardv1.SetTiersRequest{GuildId: guild, Tiers: []*starboardv1.Tier{{Threshold: 4, Emoji: unicode("y")}}})
			return resp.GetConfig(), err
		}, func(cfg *starboardv1.Config) { cfg.Tiers = []*starboardv1.Tier{{Threshold: 4, Emoji: unicode("y")}} }},
	}
	for i, tt := range writes {
		t.Run(tt.name, func(t *testing.T) {
			guild := gid(uint64(i + 1))
			_, err := c.GetConfig(ctx, &starboardv1.GetConfigRequest{GuildId: guild})
			require.NoError(t, err)

			reset := holdConfigLock(t, env, guild)
			for _, table := range []string{"starboard_settings", "starboard_emojis", "starboard_tiers"} {
				_, err := reset.Exec(ctx, `DELETE FROM `+table+` WHERE guild_id = $1`, int64(guild))
				require.NoError(t, err)
			}

			type result struct {
				cfg *starboardv1.Config
				err error
			}
			done := make(chan result, 1)
			go func() {
				cfg, err := tt.write(guild)
				done <- result{cfg, err}
			}()
			waitForLockWaiters(t, env, "advisory", "LockStarboardConfig", 1)
			require.NoError(t, reset.Commit(ctx))

			res := <-done
			require.NoError(t, res.err)
			want := defaultConfig(guild)
			tt.want(want)
			require.True(t, proto.Equal(want, res.cfg), res.cfg)
			got, err := c.GetConfig(ctx, &starboardv1.GetConfigRequest{GuildId: guild})
			require.NoError(t, err)
			require.True(t, proto.Equal(want, got.Config), got.Config)
		})
	}
}

func TestCreatingTheDefaultsClearsLeftoverEmojisAndTiers(t *testing.T) {
	c, env := setup(t)
	ctx := context.Background()
	for _, guild := range []uint64{gid(1), gid(2)} {
		_, err := env.Pool.Exec(ctx, `INSERT INTO starboard_emojis (guild_id, position, unicode, kind)
			VALUES ($1, 0, 'x', 'up'), ($1, 1, 'z', 'down')`, int64(guild))
		require.NoError(t, err)
		_, err = env.Pool.Exec(ctx, `INSERT INTO starboard_tiers (guild_id, threshold, unicode) VALUES ($1, 4, 'y')`, int64(guild))
		require.NoError(t, err)
	}

	got, err := c.GetConfig(ctx, &starboardv1.GetConfigRequest{GuildId: gid(1)})
	require.NoError(t, err)
	require.True(t, proto.Equal(defaultConfig(gid(1)), got.Config), got.Config)

	emojis := []*starboardv1.BoardEmoji{up(unicode("👍")), up(custom(9))}
	set, err := c.SetEmojis(ctx, &starboardv1.SetEmojisRequest{GuildId: gid(2), Emojis: emojis})
	require.NoError(t, err)
	want := defaultConfig(gid(2))
	want.Emojis = emojis
	require.True(t, proto.Equal(want, set.Config), set.Config)
}

func TestAConfigCanBeResetAfterTheGuildLeft(t *testing.T) {
	c, env := setup(t)
	ctx := context.Background()
	join(t, env, gid(20))
	_, err := update(c, &starboardv1.Settings{GuildId: gid(20), Required: 5}, "required")
	require.NoError(t, err)
	_, err = hubv1.NewGuildServiceClient(env.Conn(t, starboard.Bot)).GuildLeft(ctx, &hubv1.GuildLeftRequest{GuildId: gid(20)})
	require.NoError(t, err)

	reset, err := c.ResetSettings(ctx, &starboardv1.ResetSettingsRequest{GuildId: gid(20)})
	require.NoError(t, err)
	require.Nil(t, reset.Config)
}

func TestWritesNotify(t *testing.T) {
	n := server.NewLocalNotifier(8)
	env := testkit.New(t, testkit.WithNotifier(n), testkit.WithServerSetup(starboard.Register))
	join(t, env, gid(1))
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
	}, func() bool {
		var exists bool
		require.NoError(t, env.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM starboard_settings WHERE guild_id = $1)`, int64(gid(1))).Scan(&exists))
		return !exists
	})
	expect(func() error {
		_, err := c.GetConfig(ctx, &starboardv1.GetConfigRequest{GuildId: gid(1)})
		return err
	}, func() bool { return len(current().Emojis) == 1 })
}

func requireNotRegistered(t *testing.T, err error) {
	t.Helper()
	require.Equal(t, codes.NotFound, status.Code(err), err)
	require.Equal(t, hubv1.Reason_REASON_GUILD_NOT_REGISTERED, server.ReasonOf(err), err)
}
