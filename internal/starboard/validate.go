package starboard

import (
	"math"
	"strconv"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/reflect/protoreflect"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/discord"
	"github.com/libre-bots/hub/internal/reason"
)

const (
	maxEmojis  = 10
	maxTiers   = 10
	maxUnicode = 64
)

func invalid(r hubv1.Reason, msg string) error {
	return reason.Error(codes.InvalidArgument, r, msg)
}

func validateScope(scope uint64) error {
	if scope != 0 {
		return invalid(hubv1.Reason_REASON_INVALID_SETTING, "only scope 0 is supported")
	}
	return nil
}

func validateMask(paths []string) (map[string]bool, error) {
	if len(paths) == 0 {
		return nil, invalid(hubv1.Reason_REASON_INVALID_SETTING, "no settings named")
	}
	fields := (*starboardv1.Settings)(nil).ProtoReflect().Descriptor().Fields()
	set := make(map[string]bool, len(paths))
	for _, p := range paths {
		if fields.ByName(protoreflect.Name(p)) == nil || p == "guild_id" {
			return nil, invalid(hubv1.Reason_REASON_INVALID_SETTING, "unknown setting "+p)
		}
		set[p] = true
	}
	return set, nil
}

func validateSettings(s *starboardv1.Settings, set map[string]bool) error {
	badSetting := func(msg string) error { return invalid(hubv1.Reason_REASON_INVALID_SETTING, msg) }
	switch {
	case set["required"] && (s.Required < 1 || s.Required > 1000):
		return invalid(hubv1.Reason_REASON_INVALID_THRESHOLD, "required out of range")
	case set["remove_at"] && s.GetRemoveAt() > 999:
		return invalid(hubv1.Reason_REASON_INVALID_THRESHOLD, "remove_at out of range")
	case set["react_on_post"] && !knownEnum(starboardv1.ReactOnPost_name, s.ReactOnPost):
		return badSetting("invalid react_on_post")
	case set["on_post_deleted"] && !knownEnum(starboardv1.OnPostDeleted_name, s.OnPostDeleted):
		return badSetting("invalid on_post_deleted")
	case set["name_style"] && !knownEnum(starboardv1.NameStyle_name, s.NameStyle):
		return badSetting("invalid name_style")
	case set["jump_link"] && !knownEnum(starboardv1.JumpLink_name, s.JumpLink):
		return badSetting("invalid jump_link")
	case set["post_style"] && !knownEnum(starboardv1.PostStyle_name, s.PostStyle):
		return badSetting("invalid post_style")
	case set["max_content"] && (s.MaxContent < 1 || s.MaxContent > 4000):
		return badSetting("max_content out of range")
	case set["max_images"] && s.MaxImages > 10:
		return badSetting("max_images out of range")
	case set["max_embeds"] && s.MaxEmbeds > 10:
		return badSetting("max_embeds out of range")
	case set["channel_id"] && s.ChannelId != 0:
		return discord.ValidateID(s.ChannelId)
	}
	return nil
}

func knownEnum[E ~int32](names map[int32]string, v E) bool {
	_, ok := names[int32(v)]
	return ok && v != 0
}

type parsedEmoji struct {
	unicode  *string
	customID *int64
	key      string
}

func parseEmoji(e *starboardv1.Emoji) (parsedEmoji, error) {
	switch v := e.GetEmoji().(type) {
	case *starboardv1.Emoji_Unicode:
		// Postgres text cannot hold a null character.
		if strings.TrimSpace(v.Unicode) == "" || len(v.Unicode) > maxUnicode || strings.ContainsRune(v.Unicode, 0) {
			return parsedEmoji{}, invalid(hubv1.Reason_REASON_INVALID_EMOJI, "invalid unicode emoji")
		}
		return parsedEmoji{unicode: &v.Unicode, key: "u:" + v.Unicode}, nil
	case *starboardv1.Emoji_CustomId:
		if err := discord.ValidateID(v.CustomId); err != nil {
			return parsedEmoji{}, err
		}
		id := int64(v.CustomId)
		return parsedEmoji{customID: &id, key: "c:" + strconv.FormatUint(v.CustomId, 10)}, nil
	}
	return parsedEmoji{}, invalid(hubv1.Reason_REASON_INVALID_EMOJI, "missing emoji")
}

func validateEmojis(emojis []*starboardv1.BoardEmoji) ([]parsedEmoji, error) {
	if len(emojis) > maxEmojis {
		return nil, invalid(hubv1.Reason_REASON_LIMIT_REACHED, "too many emojis")
	}
	parsed := make([]parsedEmoji, len(emojis))
	seen := make(map[string]bool, len(emojis))
	for i, e := range emojis {
		p, err := parseEmoji(e.GetEmoji())
		if err != nil {
			return nil, err
		}
		if !knownEnum(starboardv1.EmojiKind_name, e.Kind) {
			return nil, invalid(hubv1.Reason_REASON_INVALID_EMOJI, "invalid emoji kind")
		}
		if seen[p.key] {
			return nil, invalid(hubv1.Reason_REASON_INVALID_EMOJI, "duplicate emoji")
		}
		seen[p.key] = true
		parsed[i] = p
	}
	return parsed, nil
}

type parsedTier struct {
	parsedEmoji
	threshold int32
	color     *int32
}

func validateTiers(tiers []*starboardv1.Tier) ([]parsedTier, error) {
	if len(tiers) > maxTiers {
		return nil, invalid(hubv1.Reason_REASON_LIMIT_REACHED, "too many tiers")
	}
	parsed := make([]parsedTier, len(tiers))
	seen := make(map[uint32]bool, len(tiers))
	for i, t := range tiers {
		if t.Threshold < 1 || t.Threshold > math.MaxInt32 || seen[t.Threshold] {
			return nil, invalid(hubv1.Reason_REASON_INVALID_THRESHOLD, "invalid or repeated threshold")
		}
		seen[t.Threshold] = true
		if t.Emoji == nil && t.Color == nil {
			return nil, invalid(hubv1.Reason_REASON_INVALID_SETTING, "a tier sets an emoji, a color or both")
		}
		p := parsedTier{threshold: int32(t.Threshold)}
		if t.Color != nil {
			if *t.Color > 0xFFFFFF {
				return nil, invalid(hubv1.Reason_REASON_INVALID_SETTING, "color out of range")
			}
			c := int32(*t.Color)
			p.color = &c
		}
		if t.Emoji != nil {
			e, err := parseEmoji(t.Emoji)
			if err != nil {
				return nil, err
			}
			p.parsedEmoji = e
		}
		parsed[i] = p
	}
	return parsed, nil
}
