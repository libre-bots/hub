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

	for {
		var created bool
		err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) (err error) {
			created, err = createConfig(ctx, sqlc.New(tx), int64(req.GuildId), s.now())
			return err
		})
		if err != nil {
			return nil, server.Internal("create config", err)
		}
		var cfg *starboardv1.Config
		if created {
			cfg, err = s.publishAndLoad(ctx, req.GuildId)
			if err != nil {
				return nil, err
			}
		} else {
			cfg, err = s.loadConfig(ctx, req.GuildId)
			if err != nil {
				return nil, server.Internal("load config", err)
			}
		}
		// A reset may remove the config before the load; the next pass creates it again.
		if cfg != nil {
			return &starboardv1.GetConfigResponse{Config: cfg}, nil
		}
	}
}
