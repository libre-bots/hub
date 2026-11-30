package hub

import (
	"context"

	"google.golang.org/protobuf/types/known/timestamppb"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	"github.com/libre-bots/hub/internal/server"
)

func (s *PrivacyService) ListPendingUserDeletions(ctx context.Context, _ *hubv1.ListPendingUserDeletionsRequest) (*hubv1.ListPendingUserDeletionsResponse, error) {
	rows, err := s.q.ListPendingDeletions(ctx, server.MustClient(ctx).Bot)
	if err != nil {
		return nil, server.Internal("list pending deletions", err)
	}
	out := make([]*hubv1.PendingUserDeletion, len(rows))
	for i, r := range rows {
		out[i] = &hubv1.PendingUserDeletion{UserId: uint64(r.UserID), RequestedAt: timestamppb.New(r.RequestedAt)}
	}
	return &hubv1.ListPendingUserDeletionsResponse{Deletions: out}, nil
}
