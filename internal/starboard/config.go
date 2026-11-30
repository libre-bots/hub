package starboard

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/reflect/protoreflect"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/discord"
	"github.com/libre-bots/hub/internal/notify"
	"github.com/libre-bots/hub/internal/reason"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

const TopicConfig = "starboard_config"

func defaultSettings(guildID uint64) *starboardv1.Settings {
	return &starboardv1.Settings{
		GuildId:       guildID,
		Required:      3,
		ReactOnPost:   starboardv1.ReactOnPost_REACT_ON_POST_UPVOTE,
		SyncEdits:     true,
		SyncDeletes:   true,
		OnPostDeleted: starboardv1.OnPostDeleted_ON_POST_DELETED_FREEZE,
		NameStyle:     starboardv1.NameStyle_NAME_STYLE_DISPLAY_NAME,
		ShowAvatar:    true,
		ShowReply:     true,
		JumpLink:      starboardv1.JumpLink_JUMP_LINK_BUTTON,
		PostStyle:     starboardv1.PostStyle_POST_STYLE_COPY,
		MaxContent:    1000,
		MaxImages:     4,
		MaxEmbeds:     4,
	}
}

func enumText(e fmt.Stringer, prefix string) string {
	return strings.ToLower(strings.TrimPrefix(e.String(), prefix))
}

func enumValue[E ~int32](values map[string]int32, prefix, text string) E {
	return E(values[prefix+strings.ToUpper(text)])
}

func settingsParams(s *starboardv1.Settings, set map[string]bool, now time.Time) sqlc.UpdateStarboardSettingsParams {
	var channel *int64
	if s.ChannelId != 0 {
		id := int64(s.ChannelId)
		channel = &id
	}
	var removeAt *int32
	if s.RemoveAt != nil {
		v := int32(*s.RemoveAt)
		removeAt = &v
	}
	return sqlc.UpdateStarboardSettingsParams{
		GuildID:             int64(s.GuildId),
		Now:                 now,
		Enabled:             s.Enabled,
		ChannelID:           channel,
		Required:            int32(s.Required),
		RemoveAt:            removeAt,
		SelfStars:           s.SelfStars,
		FilterBots:          s.FilterBots,
		ReactOnPost:         enumText(s.ReactOnPost, "REACT_ON_POST_"),
		SyncEdits:           s.SyncEdits,
		SyncDeletes:         s.SyncDeletes,
		OnPostDeleted:       enumText(s.OnPostDeleted, "ON_POST_DELETED_"),
		NameStyle:           enumText(s.NameStyle, "NAME_STYLE_"),
		MentionAuthor:       s.MentionAuthor,
		ShowAvatar:          s.ShowAvatar,
		ShowReply:           s.ShowReply,
		ReuploadAttachments: s.ReuploadAttachments,
		JumpLink:            enumText(s.JumpLink, "JUMP_LINK_"),
		LinksAsText:         s.LinksAsText,
		PostStyle:           enumText(s.PostStyle, "POST_STYLE_"),
		MaxContent:          int32(s.MaxContent),
		MaxImages:           int32(s.MaxImages),
		MaxEmbeds:           int32(s.MaxEmbeds),

		SetEnabled:             set["enabled"],
		SetChannelID:           set["channel_id"],
		SetRequired:            set["required"],
		SetRemoveAt:            set["remove_at"],
		SetSelfStars:           set["self_stars"],
		SetFilterBots:          set["filter_bots"],
		SetReactOnPost:         set["react_on_post"],
		SetSyncEdits:           set["sync_edits"],
		SetSyncDeletes:         set["sync_deletes"],
		SetOnPostDeleted:       set["on_post_deleted"],
		SetNameStyle:           set["name_style"],
		SetMentionAuthor:       set["mention_author"],
		SetShowAvatar:          set["show_avatar"],
		SetShowReply:           set["show_reply"],
		SetReuploadAttachments: set["reupload_attachments"],
		SetJumpLink:            set["jump_link"],
		SetLinksAsText:         set["links_as_text"],
		SetPostStyle:           set["post_style"],
		SetMaxContent:          set["max_content"],
		SetMaxImages:           set["max_images"],
		SetMaxEmbeds:           set["max_embeds"],
	}
}

func settingsOf(r sqlc.StarboardSetting) *starboardv1.Settings {
	s := &starboardv1.Settings{
		GuildId:             uint64(r.GuildID),
		Enabled:             r.Enabled,
		Required:            uint32(r.Required),
		SelfStars:           r.SelfStars,
		FilterBots:          r.FilterBots,
		ReactOnPost:         enumValue[starboardv1.ReactOnPost](starboardv1.ReactOnPost_value, "REACT_ON_POST_", r.ReactOnPost),
		SyncEdits:           r.SyncEdits,
		SyncDeletes:         r.SyncDeletes,
		OnPostDeleted:       enumValue[starboardv1.OnPostDeleted](starboardv1.OnPostDeleted_value, "ON_POST_DELETED_", r.OnPostDeleted),
		NameStyle:           enumValue[starboardv1.NameStyle](starboardv1.NameStyle_value, "NAME_STYLE_", r.NameStyle),
		MentionAuthor:       r.MentionAuthor,
		ShowAvatar:          r.ShowAvatar,
		ShowReply:           r.ShowReply,
		ReuploadAttachments: r.ReuploadAttachments,
		JumpLink:            enumValue[starboardv1.JumpLink](starboardv1.JumpLink_value, "JUMP_LINK_", r.JumpLink),
		LinksAsText:         r.LinksAsText,
		PostStyle:           enumValue[starboardv1.PostStyle](starboardv1.PostStyle_value, "POST_STYLE_", r.PostStyle),
		MaxContent:          uint32(r.MaxContent),
		MaxImages:           uint32(r.MaxImages),
		MaxEmbeds:           uint32(r.MaxEmbeds),
	}
	if r.ChannelID != nil {
		s.ChannelId = uint64(*r.ChannelID)
	}
	if r.RemoveAt != nil {
		v := uint32(*r.RemoveAt)
		s.RemoveAt = &v
	}
	return s
}

func emojiOf(unicode *string, customID *int64) *starboardv1.Emoji {
	switch {
	case unicode != nil:
		return &starboardv1.Emoji{Emoji: &starboardv1.Emoji_Unicode{Unicode: *unicode}}
	case customID != nil:
		return &starboardv1.Emoji{Emoji: &starboardv1.Emoji_CustomId{CustomId: uint64(*customID)}}
	}
	return nil
}

func boardEmojiOf(unicode *string, customID *int64, kind string) *starboardv1.BoardEmoji {
	return &starboardv1.BoardEmoji{
		Emoji: emojiOf(unicode, customID),
		Kind:  enumValue[starboardv1.EmojiKind](starboardv1.EmojiKind_value, "EMOJI_KIND_", kind),
	}
}

func tierOf(threshold int32, unicode *string, customID *int64, color *int32) *starboardv1.Tier {
	tier := &starboardv1.Tier{Threshold: uint32(threshold), Emoji: emojiOf(unicode, customID)}
	if color != nil {
		c := uint32(*color)
		tier.Color = &c
	}
	return tier
}

func loadConfig(ctx context.Context, pool *pgxpool.Pool, guildID uint64) (*starboardv1.Config, error) {
	var cfg *starboardv1.Config
	err := pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		q := sqlc.New(tx)
		row, err := q.GetStarboardSettings(ctx, int64(guildID))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		emojis, err := q.ListStarboardEmojis(ctx, sqlc.ListStarboardEmojisParams{GuildID: int64(guildID)})
		if err != nil {
			return err
		}
		tiers, err := q.ListStarboardTiers(ctx, sqlc.ListStarboardTiersParams{GuildID: int64(guildID)})
		if err != nil {
			return err
		}
		cfg = &starboardv1.Config{Settings: settingsOf(row)}
		for _, e := range emojis {
			cfg.Emojis = append(cfg.Emojis, boardEmojiOf(e.Unicode, e.CustomID, e.Kind))
		}
		for _, t := range tiers {
			cfg.Tiers = append(cfg.Tiers, tierOf(t.Threshold, t.Unicode, t.CustomID, t.Color))
		}
		return nil
	})
	return cfg, err
}

func (s *Service) publishAndLoad(ctx context.Context, guildID uint64) (*starboardv1.Config, error) {
	if err := s.notifier.Publish(ctx, notify.Event{Topic: TopicConfig, Bot: Bot, GuildID: guildID}); err != nil {
		return nil, reason.Internal("publish config change", err)
	}
	cfg, err := loadConfig(ctx, s.pool, guildID)
	if err != nil {
		return nil, reason.Internal("load config", err)
	}
	return cfg, nil
}

func settingsWriteError(op string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23514" {
		switch pgErr.ConstraintName {
		case "starboard_settings_required", "starboard_settings_remove_at", "starboard_tiers_threshold":
			return invalid(hubv1.Reason_REASON_INVALID_THRESHOLD, "threshold out of range")
		}
		return invalid(hubv1.Reason_REASON_INVALID_SETTING, "setting out of range")
	}
	return reason.Internal(op, err)
}

func (s *Service) GetConfig(ctx context.Context, req *starboardv1.GetConfigRequest) (*starboardv1.GetConfigResponse, error) {
	if err := discord.ValidateID(req.GuildId); err != nil {
		return nil, err
	}
	cfg, err := loadConfig(ctx, s.pool, req.GuildId)
	if err != nil {
		return nil, reason.Internal("load config", err)
	}
	return &starboardv1.GetConfigResponse{Config: cfg}, nil
}

func (s *Service) UpdateSettings(ctx context.Context, req *starboardv1.UpdateSettingsRequest) (*starboardv1.UpdateSettingsResponse, error) {
	if req.Settings == nil {
		return nil, invalid(hubv1.Reason_REASON_INVALID_SETTING, "settings missing")
	}
	if err := discord.ValidateID(req.Settings.GuildId); err != nil {
		return nil, err
	}
	set, err := validateMask(req.UpdateMask.GetPaths())
	if err != nil {
		return nil, err
	}
	if err := validateSettings(req.Settings, set); err != nil {
		return nil, err
	}

	merged := defaultSettings(req.Settings.GuildId)
	fields := merged.ProtoReflect().Descriptor().Fields()
	for name := range set {
		fd := fields.ByName(protoreflect.Name(name))
		if req.Settings.ProtoReflect().Has(fd) {
			merged.ProtoReflect().Set(fd, req.Settings.ProtoReflect().Get(fd))
		} else {
			merged.ProtoReflect().Clear(fd)
		}
	}
	now := s.now()
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := sqlc.New(tx)
		// A single upsert would check the constraints on the defaults row before it sees the stored one.
		if err := q.EnsureStarboardSettings(ctx, sqlc.EnsureStarboardSettingsParams{GuildID: int64(req.Settings.GuildId), Now: now}); err != nil {
			return err
		}
		_, err := q.UpdateStarboardSettings(ctx, settingsParams(merged, set, now))
		return err
	})
	if err != nil {
		return nil, settingsWriteError("update settings", err)
	}
	cfg, err := s.publishAndLoad(ctx, req.Settings.GuildId)
	if err != nil {
		return nil, err
	}
	return &starboardv1.UpdateSettingsResponse{Config: cfg}, nil
}

func (s *Service) SetEmojis(ctx context.Context, req *starboardv1.SetEmojisRequest) (*starboardv1.SetEmojisResponse, error) {
	if err := discord.ValidateID(req.GuildId); err != nil {
		return nil, err
	}
	if err := validateScope(req.Scope); err != nil {
		return nil, err
	}
	emojis, err := validateEmojis(req.Emojis)
	if err != nil {
		return nil, err
	}

	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := sqlc.New(tx)
		guildID, scope := int64(req.GuildId), int64(req.Scope)
		if err := q.EnsureStarboardSettings(ctx, sqlc.EnsureStarboardSettingsParams{GuildID: guildID, Now: s.now()}); err != nil {
			return err
		}
		if err := q.DeleteStarboardEmojis(ctx, sqlc.DeleteStarboardEmojisParams{GuildID: guildID, Scope: scope}); err != nil {
			return err
		}
		for i, e := range emojis {
			err := q.InsertStarboardEmoji(ctx, sqlc.InsertStarboardEmojiParams{
				GuildID: guildID, Scope: scope, Position: int16(i),
				Unicode: e.unicode, CustomID: e.customID,
				Kind: enumText(req.Emojis[i].Kind, "EMOJI_KIND_"),
			})
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, reason.Internal("set emojis", err)
	}
	cfg, err := s.publishAndLoad(ctx, req.GuildId)
	if err != nil {
		return nil, err
	}
	return &starboardv1.SetEmojisResponse{Config: cfg}, nil
}

func (s *Service) SetTiers(ctx context.Context, req *starboardv1.SetTiersRequest) (*starboardv1.SetTiersResponse, error) {
	if err := discord.ValidateID(req.GuildId); err != nil {
		return nil, err
	}
	if err := validateScope(req.Scope); err != nil {
		return nil, err
	}
	tiers, err := validateTiers(req.Tiers)
	if err != nil {
		return nil, err
	}

	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := sqlc.New(tx)
		guildID, scope := int64(req.GuildId), int64(req.Scope)
		if err := q.EnsureStarboardSettings(ctx, sqlc.EnsureStarboardSettingsParams{GuildID: guildID, Now: s.now()}); err != nil {
			return err
		}
		if err := q.DeleteStarboardTiers(ctx, sqlc.DeleteStarboardTiersParams{GuildID: guildID, Scope: scope}); err != nil {
			return err
		}
		for _, t := range tiers {
			err := q.InsertStarboardTier(ctx, sqlc.InsertStarboardTierParams{
				GuildID: guildID, Scope: scope, Threshold: t.threshold,
				Unicode: t.unicode, CustomID: t.customID, Color: t.color,
			})
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, reason.Internal("set tiers", err)
	}
	cfg, err := s.publishAndLoad(ctx, req.GuildId)
	if err != nil {
		return nil, err
	}
	return &starboardv1.SetTiersResponse{Config: cfg}, nil
}

func (s *Service) ResetSettings(ctx context.Context, req *starboardv1.ResetSettingsRequest) (*starboardv1.ResetSettingsResponse, error) {
	if err := discord.ValidateID(req.GuildId); err != nil {
		return nil, err
	}
	if err := validateScope(req.Scope); err != nil {
		return nil, err
	}

	if len(req.Fields) == 0 {
		err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			q := sqlc.New(tx)
			guildID, scope := int64(req.GuildId), int64(req.Scope)
			if err := q.DeleteStarboardSettings(ctx, guildID); err != nil {
				return err
			}
			if err := q.DeleteStarboardEmojis(ctx, sqlc.DeleteStarboardEmojisParams{GuildID: guildID, Scope: scope}); err != nil {
				return err
			}
			return q.DeleteStarboardTiers(ctx, sqlc.DeleteStarboardTiersParams{GuildID: guildID, Scope: scope})
		})
		if err != nil {
			return nil, reason.Internal("reset settings", err)
		}
		if _, err := s.publishAndLoad(ctx, req.GuildId); err != nil {
			return nil, err
		}
		return &starboardv1.ResetSettingsResponse{}, nil
	}

	set, err := validateMask(req.Fields)
	if err != nil {
		return nil, err
	}
	_, err = sqlc.New(s.pool).UpdateStarboardSettings(ctx, settingsParams(defaultSettings(req.GuildId), set, s.now()))
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, settingsWriteError("reset settings", err)
	}
	cfg, err := s.publishAndLoad(ctx, req.GuildId)
	if err != nil {
		return nil, err
	}
	return &starboardv1.ResetSettingsResponse{Config: cfg}, nil
}
