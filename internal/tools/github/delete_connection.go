package github

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	toolsv1 "github.com/libre-bots/hub/gen/librebots/tools/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

func (s *Service) DeleteConnection(ctx context.Context, req *toolsv1.DeleteConnectionRequest) (*toolsv1.DeleteConnectionResponse, error) {
	if err := validateConnectionRef(req.GuildId, req.ConnectionId); err != nil {
		return nil, err
	}
	row, err := sqlc.New(s.pool).DeleteGitHubConnection(ctx, sqlc.DeleteGitHubConnectionParams{GuildID: int64(req.GuildId), ID: req.ConnectionId})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, notFound()
	}
	if err != nil {
		return nil, server.Internal("delete connection", err)
	}
	conn, err := s.connectionOf(row)
	if err != nil {
		return nil, server.Internal("read connection", err)
	}
	return &toolsv1.DeleteConnectionResponse{Connection: conn}, nil
}
