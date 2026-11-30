package entries

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

const claimTTL = 60 * time.Second

func (s *Service) ReportStars(ctx context.Context, req *starboardv1.ReportStarsRequest) (*starboardv1.ReportStarsResponse, error) {
	for _, id := range []uint64{req.GuildId, req.ChannelId, req.MessageId, req.AuthorId, req.BoardChannelId} {
		if err := server.ValidateID(id); err != nil {
			return nil, err
		}
	}
	if req.Required < 1 || req.Required > 1000 || req.RemoveAt >= req.Required ||
		req.Upvotes > math.MaxInt32 || req.Downvotes > math.MaxInt32 {
		return nil, invalid(hubv1.Reason_REASON_INVALID_THRESHOLD, "invalid counts or thresholds")
	}

	count := int64(req.Upvotes) - int64(req.Downvotes)
	reached := count >= int64(req.Required)
	resp := &starboardv1.ReportStarsResponse{Action: starboardv1.Action_ACTION_NONE}
	registered := true
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := sqlc.New(tx)
		guildID, messageID, board := int64(req.GuildId), int64(req.MessageId), int64(req.BoardChannelId)
		upvotes, downvotes := int32(req.Upvotes), int32(req.Downvotes)

		flags, err := lockFlags(ctx, q, guildID, messageID)
		if err != nil {
			return err
		}
		entry, exists, err := lockEntry(ctx, q, guildID, messageID)
		if err != nil {
			return err
		}
		// A row inserted while this report waited for the entry lock is not visible to the earlier lock.
		readNewFlags := func() error {
			if !flags.UpdatedAt.IsZero() {
				return nil
			}
			f, err := q.GetStarboardMessageFlags(ctx, sqlc.GetStarboardMessageFlagsParams{GuildID: guildID, MessageID: messageID})
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			flags = f
			return err
		}
		if err := readNewFlags(); err != nil {
			return err
		}
		// Read after the locks: a claim counts from when it is given, however long the wait was.
		now := s.now()
		frozen := flags.Frozen || flags.Trashed

		justClaimed := false
		if !exists && reached && !frozen {
			registered, err = q.IsGuildRegistered(ctx, sqlc.IsGuildRegisteredParams{Bot: server.MustClient(ctx).Bot, GuildID: guildID})
			if err != nil || !registered {
				return err
			}
			token, err := newClaimToken()
			if err != nil {
				return err
			}
			entry, err = q.InsertStarboardEntryClaim(ctx, sqlc.InsertStarboardEntryClaimParams{
				GuildID: guildID, MessageID: messageID, ChannelID: int64(req.ChannelId), AuthorID: int64(req.AuthorId),
				Upvotes: upvotes, Downvotes: downvotes, BoardChannelID: &board, ClaimToken: &token, Now: now,
			})
			switch {
			case err == nil:
				exists = true
				resp.Action, resp.ClaimToken = starboardv1.Action_ACTION_CREATE, uint64(token)
				// The insert waits for another report's uncommitted insert; a claim that expired meanwhile is given again below.
				now = s.now()
				justClaimed = now.Sub(*entry.ClaimedAt) < claimTTL
			case errors.Is(err, pgx.ErrNoRows):
				// Another report inserted the entry first; decide on its row.
				entry, exists, err = lockEntry(ctx, q, guildID, messageID)
				if err != nil {
					return err
				}
				if err := readNewFlags(); err != nil {
					return err
				}
				now = s.now()
				frozen = flags.Frozen || flags.Trashed
			default:
				return err
			}
		}

		storeCounts := func() error {
			var err error
			entry, err = q.StoreStarboardEntryCounts(ctx, sqlc.StoreStarboardEntryCountsParams{
				GuildID: guildID, MessageID: messageID, Upvotes: upvotes, Downvotes: downvotes, Now: now,
			})
			return err
		}
		claim := func(action starboardv1.Action) error {
			token, err := newClaimToken()
			if err != nil {
				return err
			}
			entry, err = q.ClaimStarboardEntry(ctx, sqlc.ClaimStarboardEntryParams{
				GuildID: guildID, MessageID: messageID, ClaimToken: &token, Now: now,
				Upvotes: upvotes, Downvotes: downvotes, BoardChannelID: &board,
			})
			resp.Action, resp.ClaimToken = action, uint64(token)
			return err
		}
		oldPost := postOf(entry.PostChannelID, entry.PostMessageID, entry.CountMessageID)

		switch {
		case justClaimed, frozen, !exists, entry.OriginalDeleted:
		case entry.State == sqlc.StarboardEntryStateClaimed && entry.ClaimedAt != nil && now.Sub(*entry.ClaimedAt) < claimTTL:
			err = storeCounts()
		case entry.State == sqlc.StarboardEntryStateClaimed && reached:
			err = claim(starboardv1.Action_ACTION_CREATE)
		case entry.State == sqlc.StarboardEntryStateClaimed && entry.FirstPostedAt != nil:
			entry, err = q.TurnStarboardEntryOff(ctx, sqlc.TurnStarboardEntryOffParams{
				GuildID: guildID, MessageID: messageID, Upvotes: upvotes, Downvotes: downvotes, Now: now,
			})
		case entry.State == sqlc.StarboardEntryStateClaimed:
			err = q.DeleteStarboardEntry(ctx, sqlc.DeleteStarboardEntryParams{GuildID: guildID, MessageID: messageID})
			exists = false
		case entry.State == sqlc.StarboardEntryStatePosted && count <= int64(req.RemoveAt) && !flags.Locked:
			entry, err = q.TurnStarboardEntryOff(ctx, sqlc.TurnStarboardEntryOffParams{
				GuildID: guildID, MessageID: messageID, Upvotes: upvotes, Downvotes: downvotes, Now: now,
			})
			resp.Action, resp.OldPost = starboardv1.Action_ACTION_DELETE, oldPost
		case entry.State == sqlc.StarboardEntryStatePosted && !flags.Locked && (oldPost == nil || oldPost.ChannelId != req.BoardChannelId):
			err = claim(starboardv1.Action_ACTION_MOVE)
			resp.OldPost = oldPost
		case entry.State == sqlc.StarboardEntryStatePosted:
			err = storeCounts()
			resp.Action = starboardv1.Action_ACTION_UPDATE
		case entry.State == sqlc.StarboardEntryStateOff && reached:
			err = claim(starboardv1.Action_ACTION_CREATE)
		default:
			err = storeCounts()
		}
		if err != nil {
			return err
		}
		if err := queuePostDeletion(ctx, q, guildID, resp.OldPost, now); err != nil {
			return err
		}
		if exists {
			resp.Entry = entryOf(entry, flags)
		}
		return nil
	})
	if err != nil {
		return nil, server.Internal("report stars", err)
	}
	if !registered {
		return nil, server.Error(codes.NotFound, hubv1.Reason_REASON_GUILD_NOT_REGISTERED, "guild not registered")
	}
	return resp, nil
}
