package entries

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

func (s *Service) RemoveEntry(ctx context.Context, req *starboardv1.RemoveEntryRequest) (*starboardv1.RemoveEntryResponse, error) {
	for _, id := range []uint64{req.GuildId, req.MessageId} {
		if err := server.ValidateID(id); err != nil {
			return nil, err
		}
	}
	guildID, messageID := int64(req.GuildId), int64(req.MessageId)
	resp := &starboardv1.RemoveEntryResponse{}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := sqlc.New(tx)
		if !req.DeletePost {
			return q.MarkStarboardEntryOriginalDeleted(ctx, sqlc.MarkStarboardEntryOriginalDeletedParams{
				GuildID: guildID, MessageID: messageID, Now: s.now(),
			})
		}
		if err := q.DeleteStarboardMessageFlags(ctx, sqlc.DeleteStarboardMessageFlagsParams{GuildID: guildID, MessageID: messageID}); err != nil {
			return err
		}
		entry, err := q.TakeStarboardEntry(ctx, sqlc.TakeStarboardEntryParams{GuildID: guildID, MessageID: messageID})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		resp.Post = postOf(entry.PostChannelID, entry.PostMessageID, entry.CountMessageID)
		return queuePostDeletion(ctx, q, guildID, resp.Post, s.now())
	})
	if err != nil {
		return nil, server.Internal("remove entry", err)
	}
	return resp, nil
}
