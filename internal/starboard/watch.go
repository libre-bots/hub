package starboard

import (
	"context"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/discord"
	"github.com/libre-bots/hub/internal/reason"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

func (s *Service) snapshot(ctx context.Context, set *hubv1.ShardSet) ([]*starboardv1.Config, error) {
	shardIDs := make([]int64, len(set.ShardIds))
	for i, id := range set.ShardIds {
		shardIDs[i] = int64(id)
	}

	var configs []*starboardv1.Config
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		q := sqlc.New(tx)
		settings, err := q.ListStarboardSettingsOnShards(ctx, sqlc.ListStarboardSettingsOnShardsParams{ShardCount: int64(set.ShardCount), ShardIds: shardIDs})
		if err != nil {
			return err
		}
		emojis, err := q.ListStarboardEmojisOnShards(ctx, sqlc.ListStarboardEmojisOnShardsParams{ShardCount: int64(set.ShardCount), ShardIds: shardIDs})
		if err != nil {
			return err
		}
		tiers, err := q.ListStarboardTiersOnShards(ctx, sqlc.ListStarboardTiersOnShardsParams{ShardCount: int64(set.ShardCount), ShardIds: shardIDs})
		if err != nil {
			return err
		}
		byGuild := make(map[int64]*starboardv1.Config, len(settings))
		for _, row := range settings {
			cfg := &starboardv1.Config{Settings: settingsOf(row)}
			byGuild[row.GuildID] = cfg
			configs = append(configs, cfg)
		}
		for _, e := range emojis {
			if cfg := byGuild[e.GuildID]; cfg != nil {
				cfg.Emojis = append(cfg.Emojis, boardEmojiOf(e.Unicode, e.CustomID, e.Kind))
			}
		}
		for _, t := range tiers {
			if cfg := byGuild[t.GuildID]; cfg != nil {
				cfg.Tiers = append(cfg.Tiers, tierOf(t.Threshold, t.Unicode, t.CustomID, t.Color))
			}
		}
		return nil
	})
	return configs, err
}

func (s *Service) WatchConfig(req *starboardv1.WatchConfigRequest, stream grpc.ServerStreamingServer[starboardv1.WatchConfigResponse]) error {
	if err := discord.ValidateShards(req.Shards); err != nil {
		return err
	}
	ctx := stream.Context()
	events := s.notifier.Subscribe(ctx, TopicConfig, Bot)
	if err := stream.SendHeader(nil); err != nil {
		return err
	}
	configs, err := s.snapshot(ctx, req.Shards)
	if err != nil {
		return reason.Internal("load config snapshot", err)
	}
	for _, cfg := range configs {
		if err := stream.Send(&starboardv1.WatchConfigResponse{Config: cfg}); err != nil {
			return err
		}
	}
	if err := stream.Send(&starboardv1.WatchConfigResponse{SnapshotDone: true}); err != nil {
		return err
	}
	q := sqlc.New(s.pool)
	for {
		select {
		case <-ctx.Done():
			return status.FromContextError(ctx.Err()).Err()
		case <-s.done:
			return status.Error(codes.Unavailable, "hub is shutting down")
		case e, ok := <-events:
			if !ok {
				return status.Error(codes.Unavailable, "subscription closed")
			}
			if !discord.OnShards(e.GuildID, req.Shards) {
				continue
			}
			cfg, err := loadConfig(ctx, q, e.GuildID)
			if err != nil {
				return reason.Internal("load config", err)
			}
			resp := &starboardv1.WatchConfigResponse{Config: cfg}
			if cfg == nil {
				resp.RemovedGuildId = e.GuildID
			}
			if err := stream.Send(resp); err != nil {
				return err
			}
		}
	}
}
