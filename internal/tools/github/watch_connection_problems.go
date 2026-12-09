package github

import (
	"context"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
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
	bot := server.MustClient(ctx).Bot
	params := sqlc.ListGitHubProblemsOnShardsParams{Bot: bot, ShardCount: int64(req.Shards.ShardCount), ShardIds: shardIDs}
	events := s.n.Subscribe(ctx, TopicProblems, bot)
	if err := stream.SendHeader(nil); err != nil {
		return err
	}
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
		if err := waitForProblem(ctx, s.done, events, req.Shards); err != nil {
			return err
		}
	}
}

func waitForProblem(ctx context.Context, done <-chan struct{}, events <-chan server.Event, shards *hubv1.ShardSet) error {
	for {
		select {
		case <-ctx.Done():
			return status.FromContextError(ctx.Err()).Err()
		case <-done:
			return status.Error(codes.Unavailable, "hub is shutting down")
		case e, ok := <-events:
			if !ok {
				return status.Error(codes.Unavailable, "subscription closed")
			}
			if server.OnShards(e.GuildID, shards) {
				return nil
			}
		}
	}
}
