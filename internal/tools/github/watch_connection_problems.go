package github

import (
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	toolsv1 "github.com/libre-bots/hub/gen/librebots/tools/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

func (s *Service) WatchConnectionProblems(req *toolsv1.WatchConnectionProblemsRequest, stream grpc.ServerStreamingServer[toolsv1.WatchConnectionProblemsResponse]) error {
	if err := server.ValidateShards(req.Shards); err != nil {
		return err
	}
	ctx := stream.Context()
	shardIDs := make([]int64, len(req.Shards.ShardIds))
	for i, id := range req.Shards.ShardIds {
		shardIDs[i] = int64(id)
	}
	params := sqlc.ListGitHubProblemsOnShardsParams{
		Bot: server.MustClient(ctx).Bot, ShardCount: int64(req.Shards.ShardCount), ShardIds: shardIDs,
	}
	if err := stream.SendHeader(nil); err != nil {
		return err
	}
	// The inbound program records problems in another process, so the stream looks for them instead of being told.
	ticker := time.NewTicker(s.problemPoll)
	defer ticker.Stop()
	sent := map[int64]bool{}
	for snapshot := true; ; snapshot = false {
		rows, err := sqlc.New(s.pool).ListGitHubProblemsOnShards(ctx, params)
		if err != nil {
			return server.Internal("list problems", err)
		}
		listed := make(map[int64]bool, len(rows))
		for _, r := range rows {
			listed[r.ID] = true
			if sent[r.ID] {
				continue
			}
			problem := &toolsv1.ConnectionProblem{
				ProblemId:    uint64(r.ID),
				GuildId:      uint64(r.GuildID),
				ConnectionId: r.ConnectionID,
				ChannelId:    uint64(r.ChannelID),
				Kind:         problemKindFromSQL[r.Kind],
				CreatedAt:    timestamppb.New(r.CreatedAt),
			}
			if r.Target != nil {
				problem.Target = *r.Target
			}
			if err := stream.Send(&toolsv1.WatchConnectionProblemsResponse{Problem: problem}); err != nil {
				return err
			}
			sent[r.ID] = true
		}
		for id := range sent {
			if !listed[id] {
				delete(sent, id)
			}
		}
		if snapshot {
			if err := stream.Send(&toolsv1.WatchConnectionProblemsResponse{SnapshotDone: true}); err != nil {
				return err
			}
		}
		select {
		case <-ctx.Done():
			return status.FromContextError(ctx.Err()).Err()
		case <-s.done:
			return status.Error(codes.Unavailable, "hub is shutting down")
		case <-ticker.C:
		}
	}
}
