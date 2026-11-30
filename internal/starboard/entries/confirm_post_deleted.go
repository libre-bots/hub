package entries

import (
	"context"

	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

func (s *Service) ConfirmPostDeleted(ctx context.Context, req *starboardv1.ConfirmPostDeletedRequest) (*starboardv1.ConfirmPostDeletedResponse, error) {
	for _, id := range []uint64{req.GuildId, req.MessageId} {
		if err := server.ValidateID(id); err != nil {
			return nil, err
		}
	}
	err := sqlc.New(s.pool).DeleteStarboardPostDeletion(ctx, sqlc.DeleteStarboardPostDeletionParams{GuildID: int64(req.GuildId), MessageID: int64(req.MessageId)})
	if err != nil {
		return nil, server.Internal("confirm post deleted", err)
	}
	return &starboardv1.ConfirmPostDeletedResponse{}, nil
}
