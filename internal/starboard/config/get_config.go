package config

import (
	"context"

	"github.com/jackc/pgx/v5"

	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

func (s *Service) GetConfig(ctx context.Context, req *starboardv1.GetConfigRequest) (*starboardv1.GetConfigResponse, error) {
	if err := server.ValidateID(req.GuildId); err != nil {
		return nil, err
	}
	if err := s.requireRegisteredGuild(ctx, req.GuildId); err != nil {
		return nil, err
	}

	cfg, err := s.loadConfigReadOnly(ctx, req.GuildId)
	if err != nil {
		return nil, server.Internal("load config", err)
	}
	if cfg != nil {
		return &starboardv1.GetConfigResponse{Config: cfg}, nil
	}
	var created bool
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) (err error) {
		q, guildID := sqlc.New(tx), int64(req.GuildId)
		if created, err = createConfig(ctx, q, guildID, s.now()); err != nil {
			return err
		}
		// Loading under the config lock keeps a reset from removing the config before it is read.
		cfg, err = loadConfig(ctx, q, guildID)
		return err
	})
	if err != nil {
		return nil, server.Internal("create and load config", err)
	}
	if created {
		event := server.Event{Topic: TopicConfig, Bot: server.MustClient(ctx).Bot, GuildID: req.GuildId}
		if err := s.n.Publish(ctx, event); err != nil {
			return nil, server.Internal("publish config change", err)
		}
	}
	return &starboardv1.GetConfigResponse{Config: cfg}, nil
}
