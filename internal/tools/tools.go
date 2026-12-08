package tools

import (
	"google.golang.org/grpc"

	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/tools/github"
	"github.com/libre-bots/hub/internal/tools/relay"
)

const Bot = relay.Bot

// Register serves the tools services; only the bot named tools may call them.
func Register(s *server.Server, o github.Options) {
	s.RegisterBot(Bot, newOwner(s.Pool()), func(r grpc.ServiceRegistrar) {
		github.Register(s, r, o)
	})
}
