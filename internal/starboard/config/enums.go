package config

import (
	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

var reactOnPostToSQL = map[starboardv1.ReactOnPost]sqlc.StarboardReactOnPost{
	starboardv1.ReactOnPost_REACT_ON_POST_NONE:            sqlc.StarboardReactOnPostNone,
	starboardv1.ReactOnPost_REACT_ON_POST_UPVOTE:          sqlc.StarboardReactOnPostUpvote,
	starboardv1.ReactOnPost_REACT_ON_POST_UPVOTE_DOWNVOTE: sqlc.StarboardReactOnPostUpvoteDownvote,
}

var onPostDeletedToSQL = map[starboardv1.OnPostDeleted]sqlc.StarboardOnPostDeleted{
	starboardv1.OnPostDeleted_ON_POST_DELETED_NOTHING: sqlc.StarboardOnPostDeletedNothing,
	starboardv1.OnPostDeleted_ON_POST_DELETED_REPOST:  sqlc.StarboardOnPostDeletedRepost,
	starboardv1.OnPostDeleted_ON_POST_DELETED_FREEZE:  sqlc.StarboardOnPostDeletedFreeze,
	starboardv1.OnPostDeleted_ON_POST_DELETED_TRASH:   sqlc.StarboardOnPostDeletedTrash,
}

var nameStyleToSQL = map[starboardv1.NameStyle]sqlc.StarboardNameStyle{
	starboardv1.NameStyle_NAME_STYLE_NICKNAME:     sqlc.StarboardNameStyleNickname,
	starboardv1.NameStyle_NAME_STYLE_DISPLAY_NAME: sqlc.StarboardNameStyleDisplayName,
	starboardv1.NameStyle_NAME_STYLE_USERNAME:     sqlc.StarboardNameStyleUsername,
}

var jumpLinkToSQL = map[starboardv1.JumpLink]sqlc.StarboardJumpLink{
	starboardv1.JumpLink_JUMP_LINK_BUTTON:  sqlc.StarboardJumpLinkButton,
	starboardv1.JumpLink_JUMP_LINK_LINK:    sqlc.StarboardJumpLinkLink,
	starboardv1.JumpLink_JUMP_LINK_MENTION: sqlc.StarboardJumpLinkMention,
}

var postStyleToSQL = map[starboardv1.PostStyle]sqlc.StarboardPostStyle{
	starboardv1.PostStyle_POST_STYLE_COPY:    sqlc.StarboardPostStyleCopy,
	starboardv1.PostStyle_POST_STYLE_FORWARD: sqlc.StarboardPostStyleForward,
}

var emojiKindToSQL = map[starboardv1.EmojiKind]sqlc.StarboardEmojiKind{
	starboardv1.EmojiKind_EMOJI_KIND_UP:   sqlc.StarboardEmojiKindUp,
	starboardv1.EmojiKind_EMOJI_KIND_DOWN: sqlc.StarboardEmojiKindDown,
}

var (
	reactOnPostFromSQL   = reverse(reactOnPostToSQL)
	onPostDeletedFromSQL = reverse(onPostDeletedToSQL)
	nameStyleFromSQL     = reverse(nameStyleToSQL)
	jumpLinkFromSQL      = reverse(jumpLinkToSQL)
	postStyleFromSQL     = reverse(postStyleToSQL)
	emojiKindFromSQL     = reverse(emojiKindToSQL)
)

func reverse[K, V comparable](m map[K]V) map[V]K {
	out := make(map[V]K, len(m))
	for k, v := range m {
		out[v] = k
	}
	return out
}
