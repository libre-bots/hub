package stats

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

type Service struct {
	hubv1.UnimplementedStatsServiceServer

	pool *pgxpool.Pool
	bots []string
	now  func() time.Time
}

func Register(s *server.Server) {
	hubv1.RegisterStatsServiceServer(s, &Service{
		pool: s.Pool(),
		bots: s.Bots(),
		now:  s.Now,
	})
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
		return nil, Figures{}, fmt.Errorf("query per-bot figures: %w", err)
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
		return nil, Figures{}, fmt.Errorf("query total figures: %w", err)
	}
	return perBot, Figures{Guilds: t.Guilds, Members: t.Members}, nil
}
