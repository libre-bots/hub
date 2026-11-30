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
	messages := []int64{int64(req.Post.MessageId)}
	var countMessage *int64
	if id := req.Post.CountMessageId; id != 0 {
		if err := server.ValidateID(id); err != nil {
			return nil, err
		}
		v := int64(id)
		countMessage = &v
		messages = append(messages, v)
	}
	guildID, messageID := int64(req.GuildId), int64(req.MessageId)
	resp := &starboardv1.ConfirmPostResponse{}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := sqlc.New(tx)
		// Confirmations of one message take turns, so a refused one cannot queue a post another is recording.
		if _, _, err := lockEntry(ctx, q, guildID, messageID); err != nil {
			return err
		}
		now := s.now()
		if req.ClaimToken != 0 && req.ClaimToken <= math.MaxInt64 {
			token := int64(req.ClaimToken)
			row, err := q.ConfirmStarboardPost(ctx, sqlc.ConfirmStarboardPostParams{
				GuildID: guildID, MessageID: messageID, ClaimToken: &token,
				PostChannelID: int64(req.Post.ChannelId), PostMessageID: int64(req.Post.MessageId),
				CountMessageID: countMessage, Now: now,
			})
			if errors.Is(err, pgx.ErrNoRows) {
				// A retry after a lost answer finds its post already confirmed.
				var confirmed sqlc.LockConfirmedStarboardPostRow
				confirmed, err = q.LockConfirmedStarboardPost(ctx, sqlc.LockConfirmedStarboardPostParams{
					GuildID: guildID, MessageID: messageID,
					PostChannelID: int64(req.Post.ChannelId), PostMessageID: int64(req.Post.MessageId),
					CountMessageID: countMessage,
				})
				row = sqlc.ConfirmStarboardPostRow(confirmed)
			}
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if err == nil {
				resp.Kept, resp.Upvotes, resp.Downvotes = true, uint32(row.Upvotes), uint32(row.Downvotes)
			}
		}
		if !resp.Kept {
			return q.QueueUnrecordedStarboardPostDeletions(ctx, sqlc.QueueUnrecordedStarboardPostDeletionsParams{
				Bot: server.MustClient(ctx).Bot, GuildID: guildID, ChannelID: int64(req.Post.ChannelId), MessageIds: messages, Now: now,
			})
		}
		for _, id := range messages {
			if err := q.DeleteStarboardPostDeletion(ctx, sqlc.DeleteStarboardPostDeletionParams{GuildID: guildID, MessageID: id}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, server.Internal("confirm post", err)
	}
	return resp, nil
}
