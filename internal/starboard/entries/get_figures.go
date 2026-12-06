package entries

import (
	"context"

	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

func (s *Service) GetFigures(ctx context.Context, _ *starboardv1.GetFiguresRequest) (*starboardv1.GetFiguresResponse, error) {
	row, err := sqlc.New(s.pool).GetStarboardFigures(ctx, server.MustClient(ctx).Bot)
	if err != nil {
		return nil, server.Internal("get figures", err)
	}
	return &starboardv1.GetFiguresResponse{Posts: uint64(row.Posts), Stars: uint64(row.Stars), Boards: uint64(row.Boards)}, nil
}
