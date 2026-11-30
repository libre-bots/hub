package hub

import (
	"context"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

func (s *PrivacyService) DeleteUserData(ctx context.Context, req *hubv1.DeleteUserDataRequest) (*hubv1.DeleteUserDataResponse, error) {
	if err := server.ValidateID(req.UserId); err != nil {
		return nil, err
	}
	bot := server.MustClient(ctx).Bot
	deleted, err := s.owners.For(bot).DeleteUser(ctx, req.UserId)
	if err != nil {
		return nil, server.Internal("delete user data", err)
	}
	if err := s.q.ClearDeletionRequest(ctx, sqlc.ClearDeletionRequestParams{Bot: bot, UserID: int64(req.UserId)}); err != nil {
		return nil, server.Internal("clear deletion request", err)
	}
	return &hubv1.DeleteUserDataResponse{Deleted: counts(deleted)}, nil
}
