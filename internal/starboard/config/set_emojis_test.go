package config_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/server"
)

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
		require.Equal(t, hubv1.Reason_REASON_INVALID_EMOJI, server.ReasonOf(err), name)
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

func TestSetEmojisOnAFreshGuildKeepsOnlyTheEmojisSent(t *testing.T) {
	c, _ := setup(t)
	resp, err := c.SetEmojis(context.Background(), &starboardv1.SetEmojisRequest{GuildId: gid(3), Emojis: []*starboardv1.BoardEmoji{up(unicode("👍"))}})
	require.NoError(t, err)
	want := defaultConfig(gid(3))
	want.Emojis = []*starboardv1.BoardEmoji{up(unicode("👍"))}
	require.True(t, proto.Equal(want, resp.Config), resp.Config)
}
