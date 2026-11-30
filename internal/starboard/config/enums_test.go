package config

import (
	"testing"

	"github.com/stretchr/testify/require"

	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

func TestEnumTablesCoverEveryValue(t *testing.T) {
	t.Run("ReactOnPost", func(t *testing.T) {
		requireCovered(t, starboardv1.ReactOnPost_name, reactOnPostToSQL, reactOnPostFromSQL, sqlc.AllStarboardReactOnPostValues())
	})
	t.Run("OnPostDeleted", func(t *testing.T) {
		requireCovered(t, starboardv1.OnPostDeleted_name, onPostDeletedToSQL, onPostDeletedFromSQL, sqlc.AllStarboardOnPostDeletedValues())
	})
	t.Run("NameStyle", func(t *testing.T) {
		requireCovered(t, starboardv1.NameStyle_name, nameStyleToSQL, nameStyleFromSQL, sqlc.AllStarboardNameStyleValues())
	})
	t.Run("JumpLink", func(t *testing.T) {
		requireCovered(t, starboardv1.JumpLink_name, jumpLinkToSQL, jumpLinkFromSQL, sqlc.AllStarboardJumpLinkValues())
	})
	t.Run("PostStyle", func(t *testing.T) {
		requireCovered(t, starboardv1.PostStyle_name, postStyleToSQL, postStyleFromSQL, sqlc.AllStarboardPostStyleValues())
	})
	t.Run("EmojiKind", func(t *testing.T) {
		requireCovered(t, starboardv1.EmojiKind_name, emojiKindToSQL, emojiKindFromSQL, sqlc.AllStarboardEmojiKindValues())
	})
}

func requireCovered[P ~int32, S comparable](t *testing.T, names map[int32]string, toSQL map[P]S, fromSQL map[S]P, all []S) {
	t.Helper()
	for number, name := range names {
		if number == 0 {
			continue
		}
		require.Contains(t, toSQL, P(number), name)
	}
	require.Len(t, toSQL, len(names)-1)
	require.Len(t, fromSQL, len(toSQL))
	require.Len(t, all, len(toSQL))
	for _, value := range all {
		proto, ok := fromSQL[value]
		require.True(t, ok, value)
		require.Equal(t, value, toSQL[proto])
	}
}
