package github

import (
	"context"

	toolsv1 "github.com/libre-bots/hub/gen/librebots/tools/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

func (s *Service) ListConnections(ctx context.Context, req *toolsv1.ListConnectionsRequest) (*toolsv1.ListConnectionsResponse, error) {
	if err := server.ValidateID(req.GuildId); err != nil {
		return nil, err
	}
	rows, err := sqlc.New(s.pool).ListGitHubConnections(ctx, int64(req.GuildId))
	if err != nil {
		return nil, server.Internal("list connections", err)
	}
	conns := make([]*toolsv1.Connection, len(rows))
	for i, r := range rows {
		if conns[i], err = s.connectionOf(r); err != nil {
			return nil, server.Internal("read connection", err)
		}
	}
	return &toolsv1.ListConnectionsResponse{Connections: conns}, nil
}
