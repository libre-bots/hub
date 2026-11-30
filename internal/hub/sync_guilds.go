package hub

import (
	"cmp"
	"context"
	"slices"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

func (s *GuildService) SyncGuilds(ctx context.Context, req *hubv1.SyncGuildsRequest) (*hubv1.SyncGuildsResponse, error) {
	if err := server.ValidateShards(req.Shards); err != nil {
		return nil, err
	}
	guilds := make([]syncedGuild, 0, len(req.Guilds))
	sent := make([]int64, 0, len(req.Guilds))
	for _, g := range req.Guilds {
		if err := server.ValidateID(g.GuildId); err != nil {
			return nil, err
		}
		if !server.OnShards(g.GuildId, req.Shards) {
			return nil, server.Error(codes.InvalidArgument, hubv1.Reason_REASON_INVALID_SHARDS, "guild not on the given shards")
		}
		locale, err := joinLocale(g.PreferredLocale)
		if err != nil {
			return nil, err
		}
		guilds = append(guilds, syncedGuild{id: int64(g.GuildId), locale: locale, count: memberCount(g.MemberCount)})
		sent = append(sent, int64(g.GuildId))
	}

	slices.SortFunc(guilds, func(a, b syncedGuild) int { return cmp.Compare(a.id, b.id) })

	bot := server.MustClient(ctx).Bot
	now := s.now()
	var joined, left uint32
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		// Overlapping syncs of one bot would miss each other's new rows under read committed.
		if err := q.LockGuildSync(ctx, bot); err != nil {
			return err
		}
		joined, left = 0, 0
		for _, g := range guilds {
			row, err := q.UpsertGuild(ctx, sqlc.UpsertGuildParams{
				Bot: bot, GuildID: g.id, Locale: g.locale, MemberCount: g.count, Now: now,
			})
			if err != nil {
				return err
			}
			if row.Joined {
				joined++
			}
		}
		n, err := q.MarkMissingGuildsLeft(ctx, sqlc.MarkMissingGuildsLeftParams{
			Now:        now,
			Bot:        bot,
			ShardCount: int64(req.Shards.ShardCount),
			ShardIds:   shardIDs(req.Shards),
			Sent:       sent,
		})
		left = uint32(n)
		return err
	})
	if err != nil {
		return nil, server.Internal("sync guilds", err)
	}
	return &hubv1.SyncGuildsResponse{Joined: joined, Left: left}, nil
}

type syncedGuild struct {
	id     int64
	locale string
	count  int32
}

func shardIDs(set *hubv1.ShardSet) []int64 {
	ids := make([]int64, len(set.ShardIds))
	for i, id := range set.ShardIds {
		ids[i] = int64(id)
	}
	return ids
}
