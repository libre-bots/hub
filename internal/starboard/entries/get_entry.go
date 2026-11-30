package entries

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

func (s *Service) GetEntry(ctx context.Context, req *starboardv1.GetEntryRequest) (*starboardv1.GetEntryResponse, error) {
	for _, id := range []uint64{req.GuildId, req.MessageId} {
		if err := server.ValidateID(id); err != nil {
			return nil, err
		}
	}
	row, err := sqlc.New(s.pool).GetStarboardEntry(ctx, sqlc.GetStarboardEntryParams{GuildID: int64(req.GuildId), ID: int64(req.MessageId)})
	if errors.Is(err, pgx.ErrNoRows) {
		return &starboardv1.GetEntryResponse{}, nil
	}
	if err != nil {
		return nil, server.Internal("get entry", err)
	}
	return &starboardv1.GetEntryResponse{Entry: entryOfJoinedRow(sqlc.ListStarboardEntriesByAuthorRow(row))}, nil
}
