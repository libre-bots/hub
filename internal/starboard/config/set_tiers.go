package config

import (
	"context"
	"math"

	"github.com/jackc/pgx/v5"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

const maxTiers = 10

func (s *Service) SetTiers(ctx context.Context, req *starboardv1.SetTiersRequest) (*starboardv1.SetTiersResponse, error) {
	if err := server.ValidateID(req.GuildId); err != nil {
		return nil, err
	}
	if err := validateScope(req.Scope); err != nil {
		return nil, err
	}
	tiers, err := validateTiers(req.Tiers)
	if err != nil {
		return nil, err
	}
	if err := s.requireRegisteredGuild(ctx, req.GuildId); err != nil {
		return nil, err
	}

	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := sqlc.New(tx)
		guildID, scope, now := int64(req.GuildId), int64(req.Scope), s.now()
		created, err := createConfig(ctx, q, guildID, now)
		if err != nil {
			return err
		}
		if !created {
			if err := q.TouchStarboardSettings(ctx, sqlc.TouchStarboardSettingsParams{GuildID: guildID, Now: now}); err != nil {
				return err
			}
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
		return nil, server.Internal("set tiers", err)
	}
	cfg, err := s.publishAndLoad(ctx, req.GuildId)
	if err != nil {
		return nil, err
	}
	return &starboardv1.SetTiersResponse{Config: cfg}, nil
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
