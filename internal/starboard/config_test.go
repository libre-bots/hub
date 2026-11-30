package starboard_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/notify"
	"github.com/libre-bots/hub/internal/reason"
	"github.com/libre-bots/hub/internal/starboard"
	"github.com/libre-bots/hub/internal/testkit"
)

func gid(n uint64) uint64 { return n << 22 }

func setup(t *testing.T) (starboardv1.StarboardServiceClient, *testkit.Env) {
	t.Helper()
	env := testkit.New(t, testkit.WithServerSetup(starboard.Register))
	return starboardv1.NewStarboardServiceClient(env.Conn(t, starboard.Bot)), env
}

func update(c starboardv1.StarboardServiceClient, s *starboardv1.Settings, paths ...string) (*starboardv1.UpdateSettingsResponse, error) {
	return c.UpdateSettings(context.Background(), &starboardv1.UpdateSettingsRequest{
		Settings:   s,
		UpdateMask: &fieldmaskpb.FieldMask{Paths: paths},
	})
}

func requireReason(t *testing.T, err error, want hubv1.Reason) {
	t.Helper()
	require.Error(t, err)
	require.Equal(t, codes.InvalidArgument, status.Code(err), err)
	require.Equal(t, want, reason.Of(err), err)
}

func unicode(s string) *starboardv1.Emoji {
	return &starboardv1.Emoji{Emoji: &starboardv1.Emoji_Unicode{Unicode: s}}
}

func custom(id uint64) *starboardv1.Emoji {
	return &starboardv1.Emoji{Emoji: &starboardv1.Emoji_CustomId{CustomId: id}}
}

func up(e *starboardv1.Emoji) *starboardv1.BoardEmoji {
	return &starboardv1.BoardEmoji{Emoji: e, Kind: starboardv1.EmojiKind_EMOJI_KIND_UP}
}

func TestGetConfigOfAnUnknownGuildIsEmpty(t *testing.T) {
	c, _ := setup(t)
	resp, err := c.GetConfig(context.Background(), &starboardv1.GetConfigRequest{GuildId: gid(1)})
	require.NoError(t, err)
	require.Nil(t, resp.Config)
}

func TestFirstUpdateCreatesTheDefaults(t *testing.T) {
	c, _ := setup(t)
	resp, err := update(c, &starboardv1.Settings{GuildId: gid(1), ChannelId: gid(9)}, "channel_id")
	require.NoError(t, err)
	s := resp.Config.Settings
	require.EqualValues(t, 3, s.Required)
	require.Nil(t, s.RemoveAt)
	require.Equal(t, starboardv1.OnPostDeleted_ON_POST_DELETED_FREEZE, s.OnPostDeleted)
	require.Equal(t, starboardv1.PostStyle_POST_STYLE_COPY, s.PostStyle)
	require.Equal(t, gid(9), s.ChannelId)
}

func TestMaskedUpdatesDoNotUndoEachOther(t *testing.T) {
	c, _ := setup(t)
	_, err := update(c, &starboardv1.Settings{GuildId: gid(1)}, "self_stars")
	require.NoError(t, err)

	var wg sync.WaitGroup
	errs := make([]error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, errs[0] = update(c, &starboardv1.Settings{GuildId: gid(1), Required: 5}, "required")
	}()
	go func() {
		defer wg.Done()
		_, errs[1] = update(c, &starboardv1.Settings{GuildId: gid(1), ShowAvatar: false}, "show_avatar")
	}()
	wg.Wait()
	require.NoError(t, errs[0])
	require.NoError(t, errs[1])

	resp, err := c.GetConfig(context.Background(), &starboardv1.GetConfigRequest{GuildId: gid(1)})
	require.NoError(t, err)
	require.EqualValues(t, 5, resp.Config.Settings.Required)
	require.False(t, resp.Config.Settings.ShowAvatar)
}

func TestSettingsAreValidated(t *testing.T) {
	c, _ := setup(t)
	tests := []struct {
		name     string
		settings *starboardv1.Settings
		paths    []string
		want     hubv1.Reason
	}{
		{"required zero", &starboardv1.Settings{GuildId: gid(1), Required: 0}, []string{"required"}, hubv1.Reason_REASON_INVALID_THRESHOLD},
		{"required too high", &starboardv1.Settings{GuildId: gid(1), Required: 1001}, []string{"required"}, hubv1.Reason_REASON_INVALID_THRESHOLD},
		{"remove_at too high", &starboardv1.Settings{GuildId: gid(1), RemoveAt: proto.Uint32(1000)}, []string{"remove_at"}, hubv1.Reason_REASON_INVALID_THRESHOLD},
		{"remove_at not below required", &starboardv1.Settings{GuildId: gid(1), RemoveAt: proto.Uint32(3)}, []string{"remove_at"}, hubv1.Reason_REASON_INVALID_THRESHOLD},
		{"enabled without channel", &starboardv1.Settings{GuildId: gid(1), Enabled: true}, []string{"enabled"}, hubv1.Reason_REASON_INVALID_SETTING},
		{"unspecified enum", &starboardv1.Settings{GuildId: gid(1)}, []string{"post_style"}, hubv1.Reason_REASON_INVALID_SETTING},
		{"unknown enum", &starboardv1.Settings{GuildId: gid(1), JumpLink: 99}, []string{"jump_link"}, hubv1.Reason_REASON_INVALID_SETTING},
		{"max_content too high", &starboardv1.Settings{GuildId: gid(1), MaxContent: 4001}, []string{"max_content"}, hubv1.Reason_REASON_INVALID_SETTING},
		{"max_content zero", &starboardv1.Settings{GuildId: gid(1)}, []string{"max_content"}, hubv1.Reason_REASON_INVALID_SETTING},
		{"max_images too high", &starboardv1.Settings{GuildId: gid(1), MaxImages: 11}, []string{"max_images"}, hubv1.Reason_REASON_INVALID_SETTING},
		{"max_embeds too high", &starboardv1.Settings{GuildId: gid(1), MaxEmbeds: 11}, []string{"max_embeds"}, hubv1.Reason_REASON_INVALID_SETTING},
		{"invalid channel", &starboardv1.Settings{GuildId: gid(1), ChannelId: 1 << 63}, []string{"channel_id"}, hubv1.Reason_REASON_INVALID_ID},
		{"guild_id in the mask", &starboardv1.Settings{GuildId: gid(1)}, []string{"guild_id"}, hubv1.Reason_REASON_INVALID_SETTING},
		{"unknown path", &starboardv1.Settings{GuildId: gid(1)}, []string{"nope"}, hubv1.Reason_REASON_INVALID_SETTING},
		{"empty mask", &starboardv1.Settings{GuildId: gid(1)}, nil, hubv1.Reason_REASON_INVALID_SETTING},
		{"missing settings", nil, []string{"required"}, hubv1.Reason_REASON_INVALID_SETTING},
		{"guild zero", &starboardv1.Settings{GuildId: 0, Required: 3}, []string{"required"}, hubv1.Reason_REASON_INVALID_ID},
		{"guild 2^63", &starboardv1.Settings{GuildId: 1 << 63, Required: 3}, []string{"required"}, hubv1.Reason_REASON_INVALID_ID},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := update(c, tt.settings, tt.paths...)
			requireReason(t, err, tt.want)
		})
	}
}

func TestRemoveAtFollowsRequiredUnlessSet(t *testing.T) {
	c, _ := setup(t)
	for _, required := range []uint32{1, 2, 10} {
		resp, err := update(c, &starboardv1.Settings{GuildId: gid(1), Required: required}, "required")
		require.NoError(t, err, required)
		require.EqualValues(t, required, resp.Config.Settings.Required)
		require.Nil(t, resp.Config.Settings.RemoveAt, required)
	}

	resp, err := update(c, &starboardv1.Settings{GuildId: gid(1), Required: 10, RemoveAt: proto.Uint32(5)}, "required", "remove_at")
	require.NoError(t, err)
	require.EqualValues(t, 5, resp.Config.Settings.GetRemoveAt())
	_, err = update(c, &starboardv1.Settings{GuildId: gid(1), Required: 3}, "required")
	requireReason(t, err, hubv1.Reason_REASON_INVALID_THRESHOLD)

	resp, err = update(c, &starboardv1.Settings{GuildId: gid(1)}, "remove_at")
	require.NoError(t, err)
	require.Nil(t, resp.Config.Settings.RemoveAt)
	require.EqualValues(t, 10, resp.Config.Settings.Required)

	_, err = update(c, &starboardv1.Settings{GuildId: gid(1), Required: 10, RemoveAt: proto.Uint32(0)}, "required", "remove_at")
	require.NoError(t, err)
	reset, err := c.ResetSettings(context.Background(), &starboardv1.ResetSettingsRequest{GuildId: gid(1), Fields: []string{"remove_at"}})
	require.NoError(t, err)
	require.Nil(t, reset.Config.Settings.RemoveAt)
	require.EqualValues(t, 10, reset.Config.Settings.Required)
}

func TestUpdatesAreCheckedAgainstTheStoredSettings(t *testing.T) {
	c, _ := setup(t)
	_, err := update(c, &starboardv1.Settings{GuildId: gid(1), ChannelId: gid(9), Required: 10}, "channel_id", "required")
	require.NoError(t, err)

	resp, err := update(c, &starboardv1.Settings{GuildId: gid(1), Enabled: true}, "enabled")
	require.NoError(t, err)
	require.True(t, resp.Config.Settings.Enabled)
	require.Equal(t, gid(9), resp.Config.Settings.ChannelId)

	resp, err = update(c, &starboardv1.Settings{GuildId: gid(1), RemoveAt: proto.Uint32(5)}, "remove_at")
	require.NoError(t, err)
	require.EqualValues(t, 5, resp.Config.Settings.GetRemoveAt())
	require.EqualValues(t, 10, resp.Config.Settings.Required)
}

func TestARejectedFirstUpdateLeavesNoConfig(t *testing.T) {
	c, _ := setup(t)
	_, err := update(c, &starboardv1.Settings{GuildId: gid(1), Enabled: true}, "enabled")
	requireReason(t, err, hubv1.Reason_REASON_INVALID_SETTING)

	resp, err := c.GetConfig(context.Background(), &starboardv1.GetConfigRequest{GuildId: gid(1)})
	require.NoError(t, err)
	require.Nil(t, resp.Config)
}

func TestEmojisAreValidatedAndLimited(t *testing.T) {
	c, _ := setup(t)
	set := func(emojis ...*starboardv1.BoardEmoji) (*starboardv1.SetEmojisResponse, error) {
		return c.SetEmojis(context.Background(), &starboardv1.SetEmojisRequest{GuildId: gid(1), Emojis: emojis})
	}

	many := make([]*starboardv1.BoardEmoji, 11)
	for i := range many {
		many[i] = up(custom(uint64(i + 1)))
	}
	_, err := set(many...)
	requireReason(t, err, hubv1.Reason_REASON_LIMIT_REACHED)

	for name, e := range map[string]*starboardv1.BoardEmoji{
		"empty":       up(unicode("")),
		"whitespace":  up(unicode(" \t")),
		"too long":    up(unicode(strings.Repeat("a", 65))),
		"null":        up(unicode("⭐\x00")),
		"missing":     {Kind: starboardv1.EmojiKind_EMOJI_KIND_UP},
		"unset oneof": up(&starboardv1.Emoji{}),
		"no kind":     {Emoji: unicode("x")},
	} {
		_, err := set(e)
		require.Error(t, err, name)
		require.Equal(t, hubv1.Reason_REASON_INVALID_EMOJI, reason.Of(err), name)
	}
	_, err = set(up(custom(0)))
	requireReason(t, err, hubv1.Reason_REASON_INVALID_ID)
	_, err = set(up(unicode("x")), up(unicode("x")))
	requireReason(t, err, hubv1.Reason_REASON_INVALID_EMOJI)
	_, err = set(up(custom(5)), up(custom(5)))
	requireReason(t, err, hubv1.Reason_REASON_INVALID_EMOJI)

	_, err = set(up(unicode("a")), up(unicode("b")))
	require.NoError(t, err)
	want := []*starboardv1.BoardEmoji{
		{Emoji: custom(7), Kind: starboardv1.EmojiKind_EMOJI_KIND_DOWN},
		up(unicode("z")),
		up(custom(3)),
	}
	resp, err := set(want...)
	require.NoError(t, err)
	require.Len(t, resp.Config.Emojis, 3)
	for i := range want {
		require.True(t, proto.Equal(want[i], resp.Config.Emojis[i]), i)
	}
	require.NotNil(t, resp.Config.Settings)
}

func TestTiersAreValidatedAndLimited(t *testing.T) {
	c, _ := setup(t)
	set := func(tiers ...*starboardv1.Tier) (*starboardv1.SetTiersResponse, error) {
		return c.SetTiers(context.Background(), &starboardv1.SetTiersRequest{GuildId: gid(1), Tiers: tiers})
	}
	color := func(v uint32) *uint32 { return &v }

	many := make([]*starboardv1.Tier, 11)
	for i := range many {
		many[i] = &starboardv1.Tier{Threshold: uint32(i + 1), Color: color(1)}
	}
	_, err := set(many...)
	requireReason(t, err, hubv1.Reason_REASON_LIMIT_REACHED)

	_, err = set(&starboardv1.Tier{Threshold: 0, Color: color(1)})
	requireReason(t, err, hubv1.Reason_REASON_INVALID_THRESHOLD)
	_, err = set(&starboardv1.Tier{Threshold: 5, Color: color(1)}, &starboardv1.Tier{Threshold: 5, Color: color(2)})
	requireReason(t, err, hubv1.Reason_REASON_INVALID_THRESHOLD)
	_, err = set(&starboardv1.Tier{Threshold: 5, Color: color(0x1000000)})
	requireReason(t, err, hubv1.Reason_REASON_INVALID_SETTING)
	_, err = set(&starboardv1.Tier{Threshold: 5})
	requireReason(t, err, hubv1.Reason_REASON_INVALID_SETTING)
	_, err = set(&starboardv1.Tier{Threshold: 5, Emoji: unicode(" ")})
	requireReason(t, err, hubv1.Reason_REASON_INVALID_EMOJI)
	_, err = set(&starboardv1.Tier{Threshold: 5, Emoji: custom(0)})
	requireReason(t, err, hubv1.Reason_REASON_INVALID_ID)

	resp, err := set(
		&starboardv1.Tier{Threshold: 10, Emoji: unicode("x")},
		&starboardv1.Tier{Threshold: 3, Color: color(0xFFFFFF)},
		&starboardv1.Tier{Threshold: 8, Emoji: unicode("w"), Color: color(0x00FF00)},
		&starboardv1.Tier{Threshold: 6, Emoji: custom(4)},
	)
	require.NoError(t, err)
	require.Len(t, resp.Config.Tiers, 4)
	require.EqualValues(t, 3, resp.Config.Tiers[0].Threshold)
	require.EqualValues(t, 0xFFFFFF, *resp.Config.Tiers[0].Color)
	require.Nil(t, resp.Config.Tiers[0].Emoji)
	require.EqualValues(t, 6, resp.Config.Tiers[1].Threshold)
	require.True(t, proto.Equal(custom(4), resp.Config.Tiers[1].Emoji))
	require.EqualValues(t, 8, resp.Config.Tiers[2].Threshold)
	require.True(t, proto.Equal(unicode("w"), resp.Config.Tiers[2].Emoji))
	require.EqualValues(t, 0x00FF00, *resp.Config.Tiers[2].Color)
	require.EqualValues(t, 10, resp.Config.Tiers[3].Threshold)
	require.Nil(t, resp.Config.Tiers[3].Color)
}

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
	require.Nil(t, got.Config)
	_, err = c.SetTiers(ctx, &starboardv1.SetTiersRequest{GuildId: gid(1)})
	require.NoError(t, err)
	got, err = c.GetConfig(ctx, &starboardv1.GetConfigRequest{GuildId: gid(1)})
	require.NoError(t, err)
	require.Empty(t, got.Config.Emojis)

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

func TestWritesNotify(t *testing.T) {
	n := notify.NewLocal(8)
	env := testkit.New(t, testkit.WithNotifier(n), testkit.WithServerSetup(starboard.Register))
	c := starboardv1.NewStarboardServiceClient(env.Conn(t, starboard.Bot))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	events := n.Subscribe(ctx, starboard.TopicConfig, starboard.Bot)

	expect := func(write func() error, visible func() bool) {
		t.Helper()
		require.NoError(t, write())
		select {
		case e := <-events:
			require.Equal(t, notify.Event{Topic: starboard.TopicConfig, Bot: starboard.Bot, GuildID: gid(1)}, e)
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
	config := func() *starboardv1.Config {
		resp, err := c.GetConfig(ctx, &starboardv1.GetConfigRequest{GuildId: gid(1)})
		require.NoError(t, err)
		return resp.Config
	}

	expect(func() error {
		_, err := update(c, &starboardv1.Settings{GuildId: gid(1), Required: 9}, "required")
		return err
	}, func() bool { return config().Settings.Required == 9 })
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
	}, func() bool { return len(config().Emojis) == 1 })
	expect(func() error {
		_, err := c.SetTiers(ctx, &starboardv1.SetTiersRequest{GuildId: gid(1), Tiers: []*starboardv1.Tier{{Threshold: 4, Emoji: unicode("y")}}})
		return err
	}, func() bool { return len(config().Tiers) == 1 })
	expect(func() error {
		_, err := c.ResetSettings(ctx, &starboardv1.ResetSettingsRequest{GuildId: gid(1), Fields: []string{"required"}})
		return err
	}, func() bool { return config().Settings.Required == 3 })
	expect(func() error {
		_, err := c.ResetSettings(ctx, &starboardv1.ResetSettingsRequest{GuildId: gid(1)})
		return err
	}, func() bool { return config() == nil })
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

	want := &starboardv1.Settings{
		GuildId: gid(1), Required: 3,
		ReactOnPost:   starboardv1.ReactOnPost_REACT_ON_POST_UPVOTE,
		SyncEdits:     true,
		SyncDeletes:   true,
		OnPostDeleted: starboardv1.OnPostDeleted_ON_POST_DELETED_FREEZE,
		NameStyle:     starboardv1.NameStyle_NAME_STYLE_DISPLAY_NAME,
		ShowAvatar:    true,
		ShowReply:     true,
		JumpLink:      starboardv1.JumpLink_JUMP_LINK_BUTTON,
		PostStyle:     starboardv1.PostStyle_POST_STYLE_COPY,
		MaxContent:    1000, MaxImages: 4, MaxEmbeds: 4,
	}
	require.True(t, proto.Equal(want, resp.Config.Settings), resp.Config.Settings)
}

var allSettings = []string{
	"enabled", "channel_id", "required", "remove_at", "self_stars", "filter_bots", "react_on_post", "sync_edits",
	"sync_deletes", "on_post_deleted", "name_style", "mention_author", "show_avatar", "show_reply",
	"reupload_attachments", "jump_link", "links_as_text", "post_style", "max_content", "max_images", "max_embeds",
}
