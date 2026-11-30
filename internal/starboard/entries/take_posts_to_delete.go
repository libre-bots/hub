package entries

import (
	"context"
	"time"

	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

const (
	handOutPause = time.Hour
	takePageSize = 100
)

func (s *Service) TakePostsToDelete(ctx context.Context, req *starboardv1.TakePostsToDeleteRequest) (*starboardv1.TakePostsToDeleteResponse, error) {
	if err := server.ValidateShards(req.Shards); err != nil {
		return nil, err
	}
	shardIDs := make([]int64, len(req.Shards.ShardIds))
	for i, id := range req.Shards.ShardIds {
		shardIDs[i] = int64(id)
	}
	now := s.now()
	rows, err := sqlc.New(s.pool).TakeStarboardPostDeletions(ctx, sqlc.TakeStarboardPostDeletionsParams{
		Bot:        server.MustClient(ctx).Bot,
		ShardIds:   shardIDs,
		ShardCount: int64(req.Shards.ShardCount),
		Cutoff:     now.Add(-handOutPause),
		Now:        now,
		Max:        takePageSize,
	})
	if err != nil {
		return nil, server.Internal("take posts to delete", err)
	}
	posts := make([]*starboardv1.PostToDelete, len(rows))
	for i, r := range rows {
		posts[i] = &starboardv1.PostToDelete{GuildId: uint64(r.GuildID), ChannelId: uint64(r.ChannelID), MessageId: uint64(r.MessageID)}
	}
	return &starboardv1.TakePostsToDeleteResponse{Posts: posts}, nil
}
