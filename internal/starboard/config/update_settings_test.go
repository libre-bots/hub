package config_test

import (
	"context"
	"maps"
	"slices"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
)

func TestFirstUpdateCreatesTheDefaults(t *testing.T) {
	c, _ := setup(t)
	resp, err := update(c, &starboardv1.Settings{GuildId: gid(1), ChannelId: gid(9)}, "channel_id")
	require.NoError(t, err)
	s := resp.Config.Settings
	require.EqualValues(t, 3, s.Required)
	require.Nil(t, s.RemoveAt)
	require.Equal(t, starboardv1.OnPostDeleted_ON_POST_DELETED_FREEZE, s.OnPostDeleted)
	require.Equal(t, starboardv1.PostStyle_POST_STYLE_COPY, s.PostStyle)
	require.Equal(t, starboardv1.JumpLink_JUMP_LINK_MENTION, s.JumpLink)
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

func TestEveryEnumSettingRoundTrips(t *testing.T) {
	c, _ := setup(t)
	settings := []struct {
		path  string
		names map[int32]string
		set   func(s *starboardv1.Settings, value int32)
		get   func(s *starboardv1.Settings) int32
	}{
		{
			"react_on_post", starboardv1.ReactOnPost_name,
			func(s *starboardv1.Settings, v int32) { s.ReactOnPost = starboardv1.ReactOnPost(v) },
			func(s *starboardv1.Settings) int32 { return int32(s.ReactOnPost) },
		},
		{
			"on_post_deleted", starboardv1.OnPostDeleted_name,
			func(s *starboardv1.Settings, v int32) { s.OnPostDeleted = starboardv1.OnPostDeleted(v) },
			func(s *starboardv1.Settings) int32 { return int32(s.OnPostDeleted) },
		},
		{
			"name_style", starboardv1.NameStyle_name,
			func(s *starboardv1.Settings, v int32) { s.NameStyle = starboardv1.NameStyle(v) },
			func(s *starboardv1.Settings) int32 { return int32(s.NameStyle) },
		},
		{
			"jump_link", starboardv1.JumpLink_name,
			func(s *starboardv1.Settings, v int32) { s.JumpLink = starboardv1.JumpLink(v) },
			func(s *starboardv1.Settings) int32 { return int32(s.JumpLink) },
		},
		{
			"post_style", starboardv1.PostStyle_name,
			func(s *starboardv1.Settings, v int32) { s.PostStyle = starboardv1.PostStyle(v) },
			func(s *starboardv1.Settings) int32 { return int32(s.PostStyle) },
		},
	}
	for _, setting := range settings {
		numbers := slices.Sorted(maps.Keys(setting.names))
		for _, number := range numbers {
			if number == 0 {
				continue
			}
			name := setting.names[number]
			t.Run(name, func(t *testing.T) {
				want := &starboardv1.Settings{GuildId: gid(1)}
				setting.set(want, number)
				_, err := update(c, want, setting.path)
				require.NoError(t, err)

				resp, err := c.GetConfig(context.Background(), &starboardv1.GetConfigRequest{GuildId: gid(1)})
				require.NoError(t, err)
				require.Equal(t, number, setting.get(resp.Config.Settings))
			})
		}
	}
}
