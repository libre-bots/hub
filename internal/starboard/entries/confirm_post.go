package entries

import (
	"context"
	"errors"
	"math"

	"github.com/jackc/pgx/v5"

	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

func (s *Service) ConfirmPost(ctx context.Context, req *starboardv1.ConfirmPostRequest) (*starboardv1.ConfirmPostResponse, error) {
	for _, id := range []uint64{req.GuildId, req.MessageId, req.GetPost().GetChannelId(), req.GetPost().GetMessageId()} {
		if err := server.ValidateID(id); err != nil {
			return nil, err
		}
	}
	var countMessage *int64
	if id := req.Post.CountMessageId; id != 0 {
		if err := server.ValidateID(id); err != nil {
			return nil, err
		}
		v := int64(id)
		countMessage = &v
	}
	if req.ClaimToken == 0 || req.ClaimToken > math.MaxInt64 {
		return &starboardv1.ConfirmPostResponse{}, nil
	}

	token := int64(req.ClaimToken)
	q := sqlc.New(s.pool)
	row, err := q.ConfirmStarboardPost(ctx, sqlc.ConfirmStarboardPostParams{
		GuildID: int64(req.GuildId), MessageID: int64(req.MessageId), ClaimToken: &token,
		PostChannelID: int64(req.Post.ChannelId), PostMessageID: int64(req.Post.MessageId),
		CountMessageID: countMessage, Now: s.now(),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		// A retry after a lost answer finds its post already confirmed.
		var confirmed sqlc.GetConfirmedStarboardPostRow
		confirmed, err = q.GetConfirmedStarboardPost(ctx, sqlc.GetConfirmedStarboardPostParams{
			GuildID: int64(req.GuildId), MessageID: int64(req.MessageId),
			PostChannelID: int64(req.Post.ChannelId), PostMessageID: int64(req.Post.MessageId),
			CountMessageID: countMessage,
		})
		row = sqlc.ConfirmStarboardPostRow(confirmed)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return &starboardv1.ConfirmPostResponse{}, nil
	}
	if err != nil {
		return nil, server.Internal("confirm post", err)
	}
	return &starboardv1.ConfirmPostResponse{Kept: true, Upvotes: uint32(row.Upvotes), Downvotes: uint32(row.Downvotes)}, nil
}
