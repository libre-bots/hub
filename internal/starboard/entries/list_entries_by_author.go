package entries

import (
	"context"

	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

func (s *Service) ListEntriesByAuthor(ctx context.Context, req *starboardv1.ListEntriesByAuthorRequest) (*starboardv1.ListEntriesByAuthorResponse, error) {
	if err := server.ValidateID(req.AuthorId); err != nil {
		return nil, err
	}
	rows, err := sqlc.New(s.pool).ListStarboardEntriesByAuthor(ctx, int64(req.AuthorId))
	if err != nil {
		return nil, server.Internal("list entries by author", err)
	}
	resp := &starboardv1.ListEntriesByAuthorResponse{Entries: make([]*starboardv1.Entry, 0, len(rows))}
	for _, r := range rows {
		resp.Entries = append(resp.Entries, entryOfJoinedRow(r))
	}
	return resp, nil
}
