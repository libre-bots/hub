package hub

import (
	"context"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	"github.com/libre-bots/hub/internal/server"
)

func (s *PrivacyService) DeleteGuildData(ctx context.Context, req *hubv1.DeleteGuildDataRequest) (*hubv1.DeleteGuildDataResponse, error) {
	if err := server.ValidateID(req.GuildId); err != nil {
		return nil, err
	}
	deleted, err := s.owners.For(server.MustClient(ctx).Bot).DeleteGuild(ctx, req.GuildId)
	if err != nil {
		return nil, server.Internal("delete guild data", err)
	}
	return &hubv1.DeleteGuildDataResponse{Deleted: counts(deleted)}, nil
}
