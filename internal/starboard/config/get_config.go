package config

import (
	"context"

	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/server"
)

func (s *Service) GetConfig(ctx context.Context, req *starboardv1.GetConfigRequest) (*starboardv1.GetConfigResponse, error) {
	if err := server.ValidateID(req.GuildId); err != nil {
		return nil, err
	}
	cfg, err := s.loadConfig(ctx, req.GuildId)
	if err != nil {
		return nil, server.Internal("load config", err)
	}
	return &starboardv1.GetConfigResponse{Config: cfg}, nil
}
