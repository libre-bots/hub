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
	var row sqlc.ToolsGithubConnection
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) (err error) {
		q := sqlc.New(tx)
		if _, err := lockConnection(ctx, q, req.GuildId, req.ConnectionId, req.ExpectedChannelId); err != nil {
			return err
		}
		row, err = q.DeleteGitHubConnection(ctx, sqlc.DeleteGitHubConnectionParams{GuildID: int64(req.GuildId), ID: req.ConnectionId})
		return err
	})
	switch {
	case errors.Is(err, errConnectionNotFound):
		return nil, notFound()
	case errors.Is(err, errConnectionChanged):
		return nil, connectionChanged()
	case err != nil:
		return nil, server.Internal("delete connection", err)
	}
	conn, err := s.connectionOf(row)
	if err != nil {
		return nil, server.Internal("read connection", err)
	}
	return &toolsv1.DeleteConnectionResponse{Connection: conn}, nil
}
