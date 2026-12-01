package config

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/reflect/protoreflect"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

const (
	TopicConfig = "starboard_config"

	maxUnicode = 64
)

type Service struct {
	starboardv1.UnimplementedConfigServiceServer

	pool *pgxpool.Pool
	n    server.Notifier
	now  func() time.Time
	done <-chan struct{}
}

func Register(s *server.Server, r grpc.ServiceRegistrar) {
	starboardv1.RegisterConfigServiceServer(r, &Service{
		pool: s.Pool(),
		n:    s.Notifier(),
		now:  s.Now,
		done: s.Done(),
	})
}

func invalid(r hubv1.Reason, msg string) error {
	return server.Error(codes.InvalidArgument, r, msg)
}

func (s *Service) requireRegisteredGuild(ctx context.Context, guildID uint64) error {
	registered, err := sqlc.New(s.pool).IsGuildRegistered(ctx, sqlc.IsGuildRegisteredParams{
		Bot: server.MustClient(ctx).Bot, GuildID: int64(guildID),
	})
	if err != nil {
		return server.Internal("check the guild", err)
	}
	if !registered {
		return server.Error(codes.NotFound, hubv1.Reason_REASON_GUILD_NOT_REGISTERED, "guild not registered")
	}
	return nil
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
		if err := server.ValidateID(v.CustomId); err != nil {
			return parsedEmoji{}, err
		}
		id := int64(v.CustomId)
		return parsedEmoji{customID: &id, key: "c:" + strconv.FormatUint(v.CustomId, 10)}, nil
	}
	return parsedEmoji{}, invalid(hubv1.Reason_REASON_INVALID_EMOJI, "missing emoji")
}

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
		JumpLink:      starboardv1.JumpLink_JUMP_LINK_MENTION,
		PostStyle:     starboardv1.PostStyle_POST_STYLE_COPY,
		MaxContent:    1000,
		MaxImages:     4,
		MaxEmbeds:     4,
	}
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
		ReactOnPost:         reactOnPostToSQL[s.ReactOnPost],
		SyncEdits:           s.SyncEdits,
		SyncDeletes:         s.SyncDeletes,
		OnPostDeleted:       onPostDeletedToSQL[s.OnPostDeleted],
		NameStyle:           nameStyleToSQL[s.NameStyle],
		MentionAuthor:       s.MentionAuthor,
		ShowAvatar:          s.ShowAvatar,
		ShowReply:           s.ShowReply,
		ReuploadAttachments: s.ReuploadAttachments,
		JumpLink:            jumpLinkToSQL[s.JumpLink],
		LinksAsText:         s.LinksAsText,
		PostStyle:           postStyleToSQL[s.PostStyle],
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
		ReactOnPost:         reactOnPostFromSQL[r.ReactOnPost],
		SyncEdits:           r.SyncEdits,
		SyncDeletes:         r.SyncDeletes,
		OnPostDeleted:       onPostDeletedFromSQL[r.OnPostDeleted],
		NameStyle:           nameStyleFromSQL[r.NameStyle],
		MentionAuthor:       r.MentionAuthor,
		ShowAvatar:          r.ShowAvatar,
		ShowReply:           r.ShowReply,
		ReuploadAttachments: r.ReuploadAttachments,
		JumpLink:            jumpLinkFromSQL[r.JumpLink],
		LinksAsText:         r.LinksAsText,
		PostStyle:           postStyleFromSQL[r.PostStyle],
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

func boardEmojiOf(unicode *string, customID *int64, kind sqlc.StarboardEmojiKind) *starboardv1.BoardEmoji {
	return &starboardv1.BoardEmoji{Emoji: emojiOf(unicode, customID), Kind: emojiKindFromSQL[kind]}
}

func tierOf(threshold int32, unicode *string, customID *int64, color *int32) *starboardv1.Tier {
	tier := &starboardv1.Tier{Threshold: uint32(threshold), Emoji: emojiOf(unicode, customID)}
	if color != nil {
		c := uint32(*color)
		tier.Color = &c
	}
	return tier
}

func createConfig(ctx context.Context, q *sqlc.Queries, guildID int64, now time.Time) (bool, error) {
	if err := q.LockStarboardConfig(ctx, guildID); err != nil {
		return false, err
	}
	inserted, err := q.InsertStarboardDefaults(ctx, sqlc.InsertStarboardDefaultsParams{GuildID: guildID, Now: now})
	if err != nil || inserted == 0 {
		return false, err
	}
	// Rows left without their settings row would block the default emoji or leak into the defaults.
	if err := q.DeleteStarboardEmojis(ctx, sqlc.DeleteStarboardEmojisParams{GuildID: guildID}); err != nil {
		return false, err
	}
	if err := q.DeleteStarboardTiers(ctx, sqlc.DeleteStarboardTiersParams{GuildID: guildID}); err != nil {
		return false, err
	}
	star := "⭐"
	err = q.InsertStarboardEmoji(ctx, sqlc.InsertStarboardEmojiParams{GuildID: guildID, Unicode: &star, Kind: sqlc.StarboardEmojiKindUp})
	if err != nil {
		return false, err
	}
	return true, nil
}

func ensureConfig(ctx context.Context, q *sqlc.Queries, guildID int64, now time.Time) error {
	created, err := createConfig(ctx, q, guildID, now)
	if err != nil || created {
		return err
	}
	return q.TouchStarboardSettings(ctx, sqlc.TouchStarboardSettingsParams{GuildID: guildID, Now: now})
}

func loadConfig(ctx context.Context, q *sqlc.Queries, guildID int64) (*starboardv1.Config, error) {
	row, err := q.GetStarboardSettings(ctx, guildID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	emojis, err := q.ListStarboardEmojis(ctx, sqlc.ListStarboardEmojisParams{GuildID: guildID})
	if err != nil {
		return nil, err
	}
	tiers, err := q.ListStarboardTiers(ctx, sqlc.ListStarboardTiersParams{GuildID: guildID})
	if err != nil {
		return nil, err
	}
	cfg := &starboardv1.Config{Settings: settingsOf(row)}
	for _, e := range emojis {
		cfg.Emojis = append(cfg.Emojis, boardEmojiOf(e.Unicode, e.CustomID, e.Kind))
	}
	for _, t := range tiers {
		cfg.Tiers = append(cfg.Tiers, tierOf(t.Threshold, t.Unicode, t.CustomID, t.Color))
	}
	return cfg, nil
}

func (s *Service) loadConfigReadOnly(ctx context.Context, guildID uint64) (*starboardv1.Config, error) {
	var cfg *starboardv1.Config
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) (err error) {
		cfg, err = loadConfig(ctx, sqlc.New(tx), int64(guildID))
		return err
	})
	return cfg, err
}

func (s *Service) publishAndLoad(ctx context.Context, guildID uint64) (*starboardv1.Config, error) {
	event := server.Event{Topic: TopicConfig, Bot: server.MustClient(ctx).Bot, GuildID: guildID}
	if err := s.n.Publish(ctx, event); err != nil {
		return nil, server.Internal("publish config change", err)
	}
	cfg, err := s.loadConfigReadOnly(ctx, guildID)
	if err != nil {
		return nil, server.Internal("load config", err)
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
	return server.Internal(op, err)
}
