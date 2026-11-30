package hub

import (
	"context"
	"math"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

const TopicSettings = "guild_settings"

type GuildService struct {
	hubv1.UnimplementedGuildServiceServer

	pool *pgxpool.Pool
	q    *sqlc.Queries
	n    server.Notifier
	now  func() time.Time
	done <-chan struct{}
}

type PrivacyService struct {
	hubv1.UnimplementedPrivacyServiceServer

	q      *sqlc.Queries
	owners *server.Owners
	now    func() time.Time
}

type StatsService struct {
	hubv1.UnimplementedStatsServiceServer

	pool *pgxpool.Pool
	bots []string
	now  func() time.Time
}

type InfoService struct {
	hubv1.UnimplementedInfoServiceServer

	version string
}

func Register(s *server.Server) {
	hubv1.RegisterGuildServiceServer(s, &GuildService{
		pool: s.Pool(),
		q:    sqlc.New(s.Pool()),
		n:    s.Notifier(),
		now:  s.Now,
		done: s.Done(),
	})
	hubv1.RegisterPrivacyServiceServer(s, &PrivacyService{
		q:      sqlc.New(s.Pool()),
		owners: s.Owners(),
		now:    s.Now,
	})
	hubv1.RegisterStatsServiceServer(s, &StatsService{
		pool: s.Pool(),
		bots: s.Bots(),
		now:  s.Now,
	})
	hubv1.RegisterInfoServiceServer(s, &InfoService{version: s.Version()})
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

func counts(in []server.CategoryCount) []*hubv1.CategoryCount {
	out := make([]*hubv1.CategoryCount, len(in))
	for i, c := range in {
		out[i] = &hubv1.CategoryCount{Category: c.Category, Count: uint64(max(c.Count, 0))}
	}
	return out
}

// Figures counts guilds and the members in them.
type Figures struct{ Guilds, Members int64 }

// ComputeFigures returns the figures of every bot in bots, and of all of them together with each guild counted once.
func ComputeFigures(
	ctx context.Context, db sqlc.DBTX, bots []string,
) (perBot map[string]Figures, total Figures, err error) {
	q := sqlc.New(db)
	rows, err := q.FiguresPerBot(ctx, bots)
	if err != nil {
		return nil, Figures{}, err
	}
	perBot = make(map[string]Figures, len(bots))
	for _, b := range bots {
		perBot[b] = Figures{}
	}
	for _, r := range rows {
		perBot[r.Bot] = Figures{Guilds: r.Guilds, Members: r.Members}
	}
	t, err := q.FiguresTotal(ctx, bots)
	if err != nil {
		return nil, Figures{}, err
	}
	return perBot, Figures{Guilds: t.Guilds, Members: t.Members}, nil
}
