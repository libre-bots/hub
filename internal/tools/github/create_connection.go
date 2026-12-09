package github

import (
	"context"
	"encoding/json"

	toolsv1 "github.com/libre-bots/hub/gen/librebots/tools/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/store/sqlc"
	"github.com/libre-bots/hub/internal/tools/relay"
)

func (s *Service) CreateConnection(ctx context.Context, req *toolsv1.CreateConnectionRequest) (*toolsv1.CreateConnectionResponse, error) {
	if err := server.ValidateID(req.GuildId); err != nil {
		return nil, err
	}
	if err := validateWebhook(req.Webhook); err != nil {
		return nil, err
	}
	if err := s.requireRegisteredGuild(ctx, req.GuildId); err != nil {
		return nil, err
	}

	filters, err := json.Marshal(relay.DefaultFilters())
	if err != nil {
		return nil, server.Internal("encode filters", err)
	}
	id, secret := newConnectionID(), newSecret()
	row, err := sqlc.New(s.pool).InsertGitHubConnection(ctx, sqlc.InsertGitHubConnectionParams{
		ID:           id,
		GuildID:      int64(req.GuildId),
		ChannelID:    int64(req.Webhook.ChannelId),
		WebhookID:    int64(req.Webhook.WebhookId),
		WebhookToken: s.box.Seal([]byte(req.Webhook.Token), relay.TokenName(id)),
		Secret:       s.box.Seal([]byte(secret), relay.SecretName(id)),
		Filters:      filters,
		Now:          s.now(),
	})
	if err != nil {
		return nil, server.Internal("create connection", err)
	}
	conn, err := s.connectionOf(row)
	if err != nil {
		return nil, server.Internal("read connection", err)
	}
	return &toolsv1.CreateConnectionResponse{Connection: conn, Secret: secret}, nil
}
