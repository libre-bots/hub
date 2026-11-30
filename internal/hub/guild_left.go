package hub

import (
	"context"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

func (s *GuildService) GuildLeft(ctx context.Context, req *hubv1.GuildLeftRequest) (*hubv1.GuildLeftResponse, error) {
	if err := server.ValidateID(req.GuildId); err != nil {
		return nil, err
	}
	err := s.q.MarkGuildLeft(ctx, sqlc.MarkGuildLeftParams{
		Now:     s.now(),
		Bot:     server.MustClient(ctx).Bot,
		GuildID: int64(req.GuildId),
	})
	if err != nil {
		return nil, server.Internal("mark guild left", err)
	}
	return &hubv1.GuildLeftResponse{}, nil
}
