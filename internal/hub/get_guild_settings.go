package hub

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

func (s *GuildService) GetGuildSettings(ctx context.Context, req *hubv1.GetGuildSettingsRequest) (*hubv1.GetGuildSettingsResponse, error) {
	if err := server.ValidateID(req.GuildId); err != nil {
		return nil, err
	}
	row, err := s.q.GetGuildSettings(ctx, sqlc.GetGuildSettingsParams{
		Bot:     server.MustClient(ctx).Bot,
		GuildID: int64(req.GuildId),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, notRegistered()
	}
	if err != nil {
		return nil, server.Internal("load guild settings", err)
	}
	return &hubv1.GetGuildSettingsResponse{Settings: settings(row.GuildID, row.Locale)}, nil
}
