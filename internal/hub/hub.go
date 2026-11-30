package hub

import (
	"github.com/libre-bots/hub/internal/hub/guilds"
	"github.com/libre-bots/hub/internal/hub/info"
	"github.com/libre-bots/hub/internal/hub/privacy"
	"github.com/libre-bots/hub/internal/hub/stats"
	"github.com/libre-bots/hub/internal/server"
)

func Register(s *server.Server) {
	guilds.Register(s)
	privacy.Register(s)
	stats.Register(s)
	info.Register(s)
}
