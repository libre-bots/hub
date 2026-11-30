package hub

import (
	"context"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	"github.com/libre-bots/hub/internal/server"
)

func (s *PrivacyService) CountGuildData(ctx context.Context, req *hubv1.CountGuildDataRequest) (*hubv1.CountGuildDataResponse, error) {
	if err := server.ValidateID(req.GuildId); err != nil {
		return nil, err
	}
	got, err := s.owners.For(server.MustClient(ctx).Bot).CountGuild(ctx, req.GuildId)
	if err != nil {
		return nil, server.Internal("count guild data", err)
	}
	return &hubv1.CountGuildDataResponse{Categories: counts(got)}, nil
}
