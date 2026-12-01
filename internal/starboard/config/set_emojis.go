package config

import (
	"context"

	"github.com/jackc/pgx/v5"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

const maxEmojis = 10

func (s *Service) SetEmojis(ctx context.Context, req *starboardv1.SetEmojisRequest) (*starboardv1.SetEmojisResponse, error) {
	if err := server.ValidateID(req.GuildId); err != nil {
		return nil, err
	}
	if err := validateScope(req.Scope); err != nil {
		return nil, err
	}
	emojis, err := validateEmojis(req.Emojis)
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
		if err := q.DeleteStarboardEmojis(ctx, sqlc.DeleteStarboardEmojisParams{GuildID: guildID, Scope: scope}); err != nil {
			return err
		}
		for i, e := range emojis {
			err := q.InsertStarboardEmoji(ctx, sqlc.InsertStarboardEmojiParams{
				GuildID: guildID, Scope: scope, Position: int16(i),
				Unicode: e.unicode, CustomID: e.customID,
				Kind: emojiKindToSQL[req.Emojis[i].Kind],
			})
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, server.Internal("set emojis", err)
	}
	cfg, err := s.publishAndLoad(ctx, req.GuildId)
	if err != nil {
		return nil, err
	}
	return &starboardv1.SetEmojisResponse{Config: cfg}, nil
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
		if _, ok := emojiKindToSQL[e.Kind]; !ok {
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
