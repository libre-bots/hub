package hub

import (
	"context"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	"github.com/libre-bots/hub/internal/server"
)

func (s *PrivacyService) CountUserData(ctx context.Context, req *hubv1.CountUserDataRequest) (*hubv1.CountUserDataResponse, error) {
	if err := server.ValidateID(req.UserId); err != nil {
		return nil, err
	}
	got, err := s.owners.For(server.MustClient(ctx).Bot).CountUser(ctx, req.UserId)
	if err != nil {
		return nil, server.Internal("count user data", err)
	}
	return &hubv1.CountUserDataResponse{Categories: counts(got)}, nil
}
