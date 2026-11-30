package hub

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

func (s *GuildService) UpdateGuildSettings(ctx context.Context, req *hubv1.UpdateGuildSettingsRequest) (*hubv1.UpdateGuildSettingsResponse, error) {
	if err := server.ValidateID(req.GuildId); err != nil {
		return nil, err
	}
	if err := server.ValidateLocale(req.Locale); err != nil {
		return nil, err
	}
	bot := server.MustClient(ctx).Bot
	row, err := s.q.UpdateGuildLocale(ctx, sqlc.UpdateGuildLocaleParams{
		Locale:  req.Locale,
		Bot:     bot,
		GuildID: int64(req.GuildId),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, notRegistered()
	}
	if err != nil {
		return nil, server.Internal("update guild settings", err)
	}
	if err := s.n.Publish(ctx, server.Event{Topic: TopicSettings, Bot: bot, GuildID: req.GuildId}); err != nil {
		return nil, server.Internal("publish settings change", err)
	}
	return &hubv1.UpdateGuildSettingsResponse{Settings: settings(row.GuildID, row.Locale)}, nil
}
