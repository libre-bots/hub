package info

import (
	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	"github.com/libre-bots/hub/internal/server"
)

type Service struct {
	hubv1.UnimplementedInfoServiceServer

	version string
}

func Register(s *server.Server) {
	hubv1.RegisterInfoServiceServer(s, &Service{version: s.Version()})
}
