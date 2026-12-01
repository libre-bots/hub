package config

import (
	"context"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/reflect/protoreflect"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

func (s *Service) UpdateSettings(ctx context.Context, req *starboardv1.UpdateSettingsRequest) (*starboardv1.UpdateSettingsResponse, error) {
	if req.Settings == nil {
		return nil, invalid(hubv1.Reason_REASON_INVALID_SETTING, "settings missing")
	}
	if err := server.ValidateID(req.Settings.GuildId); err != nil {
		return nil, err
	}
	set, err := validateMask(req.UpdateMask.GetPaths())
	if err != nil {
		return nil, err
	}
	if err := validateSettings(req.Settings, set); err != nil {
		return nil, err
	}
	if err := s.requireRegisteredGuild(ctx, req.Settings.GuildId); err != nil {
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
		guildID := int64(req.Settings.GuildId)
		// A single upsert would check the constraints on the defaults row before it sees the stored one.
		created, err := createConfig(ctx, q, guildID, now)
		if err != nil {
			return err
		}
		if !created {
			if err := q.TouchStarboardSettings(ctx, sqlc.TouchStarboardSettingsParams{GuildID: guildID, Now: now}); err != nil {
				return err
			}
		}
		_, err = q.UpdateStarboardSettings(ctx, settingsParams(merged, set, now))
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

func validateSettings(s *starboardv1.Settings, set map[string]bool) error {
	_, knownReactOnPost := reactOnPostToSQL[s.ReactOnPost]
	_, knownOnPostDeleted := onPostDeletedToSQL[s.OnPostDeleted]
	_, knownNameStyle := nameStyleToSQL[s.NameStyle]
	_, knownJumpLink := jumpLinkToSQL[s.JumpLink]
	_, knownPostStyle := postStyleToSQL[s.PostStyle]
	badSetting := func(msg string) error { return invalid(hubv1.Reason_REASON_INVALID_SETTING, msg) }
	switch {
	case set["required"] && (s.Required < 1 || s.Required > 1000):
		return invalid(hubv1.Reason_REASON_INVALID_THRESHOLD, "required out of range")
	case set["remove_at"] && s.GetRemoveAt() > 999:
		return invalid(hubv1.Reason_REASON_INVALID_THRESHOLD, "remove_at out of range")
	case set["react_on_post"] && !knownReactOnPost:
		return badSetting("invalid react_on_post")
	case set["on_post_deleted"] && !knownOnPostDeleted:
		return badSetting("invalid on_post_deleted")
	case set["name_style"] && !knownNameStyle:
		return badSetting("invalid name_style")
	case set["jump_link"] && !knownJumpLink:
		return badSetting("invalid jump_link")
	case set["post_style"] && !knownPostStyle:
		return badSetting("invalid post_style")
	case set["max_content"] && (s.MaxContent < 1 || s.MaxContent > 4000):
		return badSetting("max_content out of range")
	case set["max_images"] && s.MaxImages > 10:
		return badSetting("max_images out of range")
	case set["max_embeds"] && s.MaxEmbeds > 10:
		return badSetting("max_embeds out of range")
	case set["channel_id"] && s.ChannelId != 0:
		return server.ValidateID(s.ChannelId)
	}
	return nil
}
