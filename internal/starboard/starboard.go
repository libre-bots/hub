package starboard

import (
	"google.golang.org/grpc"

	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/starboard/config"
	"github.com/libre-bots/hub/internal/starboard/entries"
)

const Bot = "starboard"

// Register serves the starboard services; only the bot named starboard may call them.
func Register(s *server.Server) {
	s.RegisterBot(Bot, newOwner(s.Pool(), s.Notifier(), s.Now), func(r grpc.ServiceRegistrar) {
		config.Register(s, r)
		entries.Register(s, r)
	})
}
