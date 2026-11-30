package guilds

import (
	"math"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

const TopicSettings = "guild_settings"

type Service struct {
	hubv1.UnimplementedGuildServiceServer

	pool *pgxpool.Pool
	q    *sqlc.Queries
	n    server.Notifier
	now  func() time.Time
	done <-chan struct{}
}

func Register(s *server.Server) {
	hubv1.RegisterGuildServiceServer(s, &Service{
		pool: s.Pool(),
		q:    sqlc.New(s.Pool()),
		n:    s.Notifier(),
		now:  s.Now,
		done: s.Done(),
	})
}

func notRegistered() error {
	return server.Error(codes.NotFound, hubv1.Reason_REASON_GUILD_NOT_REGISTERED, "guild not registered")
}

func settings(id int64, locale string) *hubv1.GuildSettings {
	return &hubv1.GuildSettings{GuildId: uint64(id), Locale: locale}
}

func memberCount(n uint32) int32 { return int32(min(n, math.MaxInt32)) }

func joinLocale(preferred string) (string, error) {
	if preferred == "" {
		return server.DefaultLocale, nil
	}
	return preferred, server.ValidateLocale(preferred)
}
