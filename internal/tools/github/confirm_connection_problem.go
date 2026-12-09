package github

import (
	"context"
	"math"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	toolsv1 "github.com/libre-bots/hub/gen/librebots/tools/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

func (s *Service) ConfirmConnectionProblem(ctx context.Context, req *toolsv1.ConfirmConnectionProblemRequest) (*toolsv1.ConfirmConnectionProblemResponse, error) {
	if err := server.ValidateID(req.GuildId); err != nil {
		return nil, err
	}
	if req.ProblemId == 0 || req.ProblemId > math.MaxInt64 {
		return nil, invalid(hubv1.Reason_REASON_INVALID_ID, "invalid problem id")
	}
	err := sqlc.New(s.pool).DeleteGitHubProblem(ctx, sqlc.DeleteGitHubProblemParams{ID: int64(req.ProblemId), GuildID: int64(req.GuildId)})
	if err != nil {
		return nil, server.Internal("confirm problem", err)
	}
	return &toolsv1.ConfirmConnectionProblemResponse{}, nil
}
