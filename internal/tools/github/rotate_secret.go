package github

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	toolsv1 "github.com/libre-bots/hub/gen/librebots/tools/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/store/sqlc"
	"github.com/libre-bots/hub/internal/tools/relay"
)

func (s *Service) RotateSecret(ctx context.Context, req *toolsv1.RotateSecretRequest) (*toolsv1.RotateSecretResponse, error) {
	if err := validateConnectionRef(req.GuildId, req.ConnectionId); err != nil {
		return nil, err
	}
	secret := newSecret()
	row, err := sqlc.New(s.pool).SetGitHubConnectionSecret(ctx, sqlc.SetGitHubConnectionSecretParams{
		GuildID: int64(req.GuildId),
		ID:      req.ConnectionId,
		Secret:  s.box.Seal([]byte(secret), relay.SecretName(req.ConnectionId)),
		Now:     s.now(),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, notFound()
	}
	if err != nil {
		return nil, server.Internal("rotate secret", err)
	}
	conn, err := s.connectionOf(row)
	if err != nil {
		return nil, server.Internal("read connection", err)
	}
	return &toolsv1.RotateSecretResponse{Connection: conn, Secret: secret}, nil
}
