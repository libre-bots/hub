package starboard

import (
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"

	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/notify"
	"github.com/libre-bots/hub/internal/server"
)

const Bot = "starboard"

type Service struct {
	starboardv1.UnimplementedStarboardServiceServer
	pool     *pgxpool.Pool
	notifier notify.Notifier
	now      func() time.Time
	done     <-chan struct{}
}

func NewService(pool *pgxpool.Pool, n notify.Notifier, now func() time.Time, done <-chan struct{}) *Service {
	return &Service{pool: pool, notifier: n, now: now, done: done}
}

// Register serves the starboard service and its data owner on s.
func Register(s *server.Server) {
	service := NewService(s.Pool(), s.Notifier(), s.Now, s.Done())
	s.RegisterBot(Bot, NewOwner(s.Pool(), s.Notifier()), func(r grpc.ServiceRegistrar) {
		starboardv1.RegisterStarboardServiceServer(r, service)
	})
}
