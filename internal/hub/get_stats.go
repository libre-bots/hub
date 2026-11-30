package hub

import (
	"context"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	"github.com/libre-bots/hub/internal/server"
)

func (s *StatsService) GetStats(ctx context.Context, _ *hubv1.GetStatsRequest) (*hubv1.GetStatsResponse, error) {
	var perBot map[string]Figures
	var total Figures
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly},
		func(tx pgx.Tx) (err error) {
			perBot, total, err = ComputeFigures(ctx, tx, s.bots)
			return err
		})
	if err != nil {
		return nil, server.Internal("compute stats", err)
	}
	out := make([]*hubv1.BotFigures, len(s.bots))
	for i, b := range s.bots {
		out[i] = &hubv1.BotFigures{Bot: b, Figures: figures(perBot[b])}
	}
	return &hubv1.GetStatsResponse{Bots: out, Total: figures(total), ComputedAt: timestamppb.New(s.now().UTC())}, nil
}

func figures(f Figures) *hubv1.Figures {
	return &hubv1.Figures{GuildCount: uint64(max(f.Guilds, 0)), MemberCount: uint64(max(f.Members, 0))}
}
