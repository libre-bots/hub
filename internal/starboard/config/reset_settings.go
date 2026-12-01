package config

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

func (s *Service) ResetSettings(ctx context.Context, req *starboardv1.ResetSettingsRequest) (*starboardv1.ResetSettingsResponse, error) {
	if err := server.ValidateID(req.GuildId); err != nil {
		return nil, err
	}
	if err := validateScope(req.Scope); err != nil {
		return nil, err
	}

	if len(req.Fields) == 0 {
		err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			q := sqlc.New(tx)
			guildID, scope := int64(req.GuildId), int64(req.Scope)
			if err := q.LockStarboardConfig(ctx, guildID); err != nil {
				return err
			}
			if err := q.DeleteStarboardSettings(ctx, guildID); err != nil {
				return err
			}
			if err := q.DeleteStarboardEmojis(ctx, sqlc.DeleteStarboardEmojisParams{GuildID: guildID, Scope: scope}); err != nil {
				return err
			}
			return q.DeleteStarboardTiers(ctx, sqlc.DeleteStarboardTiersParams{GuildID: guildID, Scope: scope})
		})
		if err != nil {
			return nil, server.Internal("reset settings", err)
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
