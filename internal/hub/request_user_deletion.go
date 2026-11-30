package hub

import (
	"context"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

func (s *PrivacyService) RequestUserDeletion(ctx context.Context, req *hubv1.RequestUserDeletionRequest) (*hubv1.RequestUserDeletionResponse, error) {
	if err := server.ValidateID(req.UserId); err != nil {
		return nil, err
	}
	err := s.q.RequestDeletion(ctx, sqlc.RequestDeletionParams{
		Bot:    server.MustClient(ctx).Bot,
		UserID: int64(req.UserId),
		Now:    s.now(),
	})
	if err != nil {
		return nil, server.Internal("request user deletion", err)
	}
	return &hubv1.RequestUserDeletionResponse{}, nil
}
