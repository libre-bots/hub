package entries

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

func (s *Service) MarkPostRemoved(ctx context.Context, req *starboardv1.MarkPostRemovedRequest) (*starboardv1.MarkPostRemovedResponse, error) {
	for _, id := range []uint64{req.GuildId, req.MessageId} {
		if err := server.ValidateID(id); err != nil {
			return nil, err
		}
	}
	switch req.OnPostDeleted {
	case starboardv1.OnPostDeleted_ON_POST_DELETED_NOTHING, starboardv1.OnPostDeleted_ON_POST_DELETED_REPOST,
		starboardv1.OnPostDeleted_ON_POST_DELETED_FREEZE, starboardv1.OnPostDeleted_ON_POST_DELETED_TRASH:
	default:
		return nil, invalid(hubv1.Reason_REASON_INVALID_SETTING, "on_post_deleted must be named")
	}

	guildID, postID := int64(req.GuildId), int64(req.MessageId)
	resp := &starboardv1.MarkPostRemovedResponse{Action: starboardv1.Action_ACTION_NONE}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := sqlc.New(tx)
		messageID, err := q.FindStarboardEntryMessageByPost(ctx, sqlc.FindStarboardEntryMessageByPostParams{GuildID: guildID, ID: postID})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		flags, err := lockFlags(ctx, q, guildID, messageID)
		if err != nil {
			return err
		}
		entry, exists, err := lockEntry(ctx, q, guildID, messageID)
		if err != nil || !exists {
			return err
		}
		byPost := entry.PostMessageID != nil && *entry.PostMessageID == postID
		byCount := entry.CountMessageID != nil && *entry.CountMessageID == postID
		if !byPost && !byCount {
			return nil
		}
		if entry.PostChannelID != nil {
			switch {
			case byPost && entry.CountMessageID != nil:
				resp.Leftover = &starboardv1.Post{ChannelId: uint64(*entry.PostChannelID), MessageId: uint64(*entry.CountMessageID)}
			case byCount && entry.PostMessageID != nil:
				resp.Leftover = &starboardv1.Post{ChannelId: uint64(*entry.PostChannelID), MessageId: uint64(*entry.PostMessageID)}
			}
		}

		// Read after the locks: a claim counts from when it is given, however long the wait was.
		now := s.now()
		entry, err = q.TurnStarboardEntryOff(ctx, sqlc.TurnStarboardEntryOffParams{
			GuildID: guildID, MessageID: messageID, Upvotes: entry.Upvotes, Downvotes: entry.Downvotes, Now: now,
		})
		if err != nil {
			return err
		}
		if err := queuePostDeletion(ctx, q, guildID, resp.Leftover, now); err != nil {
			return err
		}
		switch req.OnPostDeleted {
		case starboardv1.OnPostDeleted_ON_POST_DELETED_REPOST:
			if flags.Frozen || flags.Trashed || entry.OriginalDeleted {
				break
			}
			token, err := newClaimToken()
			if err != nil {
				return err
			}
			entry, err = q.ClaimStarboardEntry(ctx, sqlc.ClaimStarboardEntryParams{
				GuildID: guildID, MessageID: messageID, ClaimToken: &token, Now: now,
				Upvotes: entry.Upvotes, Downvotes: entry.Downvotes, BoardChannelID: entry.BoardChannelID,
			})
			resp.Action, resp.ClaimToken = starboardv1.Action_ACTION_CREATE, uint64(token)
			if err != nil {
				return err
			}
		case starboardv1.OnPostDeleted_ON_POST_DELETED_FREEZE, starboardv1.OnPostDeleted_ON_POST_DELETED_TRASH:
			flags, err = q.FreezeStarboardMessage(ctx, sqlc.FreezeStarboardMessageParams{
				GuildID: guildID, MessageID: messageID, Trashed: req.OnPostDeleted == starboardv1.OnPostDeleted_ON_POST_DELETED_TRASH, Now: now,
			})
			if err != nil {
				return err
			}
		}
		resp.Entry = entryOf(entry, flags)
		return nil
	})
	if err != nil {
		return nil, server.Internal("mark post removed", err)
	}
	return resp, nil
}
