package starboard

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math"
	"math/big"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/discord"
	"github.com/libre-bots/hub/internal/reason"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

const (
	claimTTL      = 60 * time.Second
	staleClaimAge = 24 * time.Hour
)

// ClearStaleClaims deletes claims older than a day that never led to a post and turns the others off.
func ClearStaleClaims(ctx context.Context, pool *pgxpool.Pool, now time.Time) (int64, error) {
	q := sqlc.New(pool)
	cutoff := now.Add(-staleClaimAge)
	deleted, err := q.DeleteStaleStarboardClaims(ctx, cutoff)
	if err != nil {
		return 0, fmt.Errorf("delete stale claims: %w", err)
	}
	off, err := q.TurnStaleStarboardClaimsOff(ctx, sqlc.TurnStaleStarboardClaimsOffParams{Cutoff: cutoff, Now: now})
	if err != nil {
		return deleted, fmt.Errorf("turn stale claims off: %w", err)
	}
	return deleted + off, nil
}

func postOf(channelID, messageID, countMessageID *int64) *starboardv1.Post {
	if channelID == nil || messageID == nil {
		return nil
	}
	p := &starboardv1.Post{ChannelId: uint64(*channelID), MessageId: uint64(*messageID)}
	if countMessageID != nil {
		p.CountMessageId = uint64(*countMessageID)
	}
	return p
}

func entryOf(r sqlc.StarboardEntry, flags sqlc.StarboardMessageFlag) *starboardv1.Entry {
	e := &starboardv1.Entry{
		GuildId:         uint64(r.GuildID),
		MessageId:       uint64(r.MessageID),
		ChannelId:       uint64(r.ChannelID),
		AuthorId:        uint64(r.AuthorID),
		Upvotes:         uint32(r.Upvotes),
		Downvotes:       uint32(r.Downvotes),
		State:           enumValue[starboardv1.EntryState](starboardv1.EntryState_value, "ENTRY_STATE_", r.State),
		Post:            postOf(r.PostChannelID, r.PostMessageID, r.CountMessageID),
		OriginalDeleted: r.OriginalDeleted,
		Flags:           &starboardv1.MessageFlags{Locked: flags.Locked, Frozen: flags.Frozen, Trashed: flags.Trashed, Forced: flags.Forced},
	}
	if r.BoardChannelID != nil {
		e.BoardChannelId = uint64(*r.BoardChannelID)
	}
	return e
}

func lockFlags(ctx context.Context, q *sqlc.Queries, guildID, messageID int64) (sqlc.StarboardMessageFlag, error) {
	flags, err := q.LockStarboardMessageFlags(ctx, sqlc.LockStarboardMessageFlagsParams{GuildID: guildID, MessageID: messageID})
	if errors.Is(err, pgx.ErrNoRows) {
		return sqlc.StarboardMessageFlag{}, nil
	}
	return flags, err
}

func lockEntry(ctx context.Context, q *sqlc.Queries, guildID, messageID int64) (sqlc.StarboardEntry, bool, error) {
	entry, err := q.LockStarboardEntry(ctx, sqlc.LockStarboardEntryParams{GuildID: guildID, MessageID: messageID})
	if errors.Is(err, pgx.ErrNoRows) {
		return sqlc.StarboardEntry{}, false, nil
	}
	return entry, err == nil, err
}

func newClaimToken() (int64, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(math.MaxInt64))
	if err != nil {
		return 0, err
	}
	return n.Int64() + 1, nil
}

func (s *Service) ReportStars(ctx context.Context, req *starboardv1.ReportStarsRequest) (*starboardv1.ReportStarsResponse, error) {
	for _, id := range []uint64{req.GuildId, req.ChannelId, req.MessageId, req.AuthorId, req.BoardChannelId} {
		if err := discord.ValidateID(id); err != nil {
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
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := sqlc.New(tx)
		now := s.now()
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
		frozen := flags.Frozen || flags.Trashed

		inserted := false
		if !exists && reached && !frozen {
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
				inserted, exists = true, true
				resp.Action, resp.ClaimToken = starboardv1.Action_ACTION_CREATE, uint64(token)
			case errors.Is(err, pgx.ErrNoRows):
				// Another report inserted the entry first; decide on its row.
				entry, exists, err = lockEntry(ctx, q, guildID, messageID)
				if err != nil {
					return err
				}
				if err := readNewFlags(); err != nil {
					return err
				}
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
		case inserted, frozen, !exists, entry.OriginalDeleted:
		case entry.State == "claimed" && entry.ClaimedAt != nil && now.Sub(*entry.ClaimedAt) < claimTTL:
			err = storeCounts()
		case entry.State == "claimed" && reached:
			err = claim(starboardv1.Action_ACTION_CREATE)
		case entry.State == "claimed" && entry.FirstPostedAt != nil:
			entry, err = q.TurnStarboardEntryOff(ctx, sqlc.TurnStarboardEntryOffParams{
				GuildID: guildID, MessageID: messageID, Upvotes: upvotes, Downvotes: downvotes, Now: now,
			})
		case entry.State == "claimed":
			err = q.DeleteStarboardEntry(ctx, sqlc.DeleteStarboardEntryParams{GuildID: guildID, MessageID: messageID})
			exists = false
		case entry.State == "posted" && count <= int64(req.RemoveAt) && !flags.Locked:
			entry, err = q.TurnStarboardEntryOff(ctx, sqlc.TurnStarboardEntryOffParams{
				GuildID: guildID, MessageID: messageID, Upvotes: upvotes, Downvotes: downvotes, Now: now,
			})
			resp.Action, resp.OldPost = starboardv1.Action_ACTION_DELETE, oldPost
		case entry.State == "posted" && !flags.Locked && (oldPost == nil || oldPost.ChannelId != req.BoardChannelId):
			err = claim(starboardv1.Action_ACTION_MOVE)
			resp.OldPost = oldPost
		case entry.State == "posted":
			err = storeCounts()
			resp.Action = starboardv1.Action_ACTION_UPDATE
		case entry.State == "off" && reached:
			err = claim(starboardv1.Action_ACTION_CREATE)
		default:
			err = storeCounts()
		}
		if err != nil {
			return err
		}
		if exists {
			resp.Entry = entryOf(entry, flags)
		}
		return nil
	})
	if err != nil {
		return nil, reason.Internal("report stars", err)
	}
	return resp, nil
}

func (s *Service) ConfirmPost(ctx context.Context, req *starboardv1.ConfirmPostRequest) (*starboardv1.ConfirmPostResponse, error) {
	for _, id := range []uint64{req.GuildId, req.MessageId, req.GetPost().GetChannelId(), req.GetPost().GetMessageId()} {
		if err := discord.ValidateID(id); err != nil {
			return nil, err
		}
	}
	var countMessage *int64
	if id := req.Post.CountMessageId; id != 0 {
		if err := discord.ValidateID(id); err != nil {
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
		return nil, reason.Internal("confirm post", err)
	}
	return &starboardv1.ConfirmPostResponse{Kept: true, Upvotes: uint32(row.Upvotes), Downvotes: uint32(row.Downvotes)}, nil
}

func (s *Service) RemoveEntry(ctx context.Context, req *starboardv1.RemoveEntryRequest) (*starboardv1.RemoveEntryResponse, error) {
	for _, id := range []uint64{req.GuildId, req.MessageId} {
		if err := discord.ValidateID(id); err != nil {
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
		resp.Post = postOf(entry.PostChannelID, entry.PostMessageID, entry.CountMessageID)
		return err
	})
	if err != nil {
		return nil, reason.Internal("remove entry", err)
	}
	return resp, nil
}

func (s *Service) MarkPostRemoved(ctx context.Context, req *starboardv1.MarkPostRemovedRequest) (*starboardv1.MarkPostRemovedResponse, error) {
	for _, id := range []uint64{req.GuildId, req.MessageId} {
		if err := discord.ValidateID(id); err != nil {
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
		now := s.now()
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

		entry, err = q.TurnStarboardEntryOff(ctx, sqlc.TurnStarboardEntryOffParams{
			GuildID: guildID, MessageID: messageID, Upvotes: entry.Upvotes, Downvotes: entry.Downvotes, Now: now,
		})
		if err != nil {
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
		return nil, reason.Internal("mark post removed", err)
	}
	return resp, nil
}

func (s *Service) ListEntriesByAuthor(ctx context.Context, req *starboardv1.ListEntriesByAuthorRequest) (*starboardv1.ListEntriesByAuthorResponse, error) {
	if err := discord.ValidateID(req.AuthorId); err != nil {
		return nil, err
	}
	rows, err := sqlc.New(s.pool).ListStarboardEntriesByAuthor(ctx, int64(req.AuthorId))
	if err != nil {
		return nil, reason.Internal("list entries by author", err)
	}
	resp := &starboardv1.ListEntriesByAuthorResponse{Entries: make([]*starboardv1.Entry, 0, len(rows))}
	for _, r := range rows {
		resp.Entries = append(resp.Entries, entryOfJoinedRow(r))
	}
	return resp, nil
}

func entryOfJoinedRow(r sqlc.ListStarboardEntriesByAuthorRow) *starboardv1.Entry {
	return entryOf(
		sqlc.StarboardEntry{
			GuildID: r.GuildID, MessageID: r.MessageID, ChannelID: r.ChannelID, AuthorID: r.AuthorID,
			Upvotes: r.Upvotes, Downvotes: r.Downvotes, BoardChannelID: r.BoardChannelID,
			PostChannelID: r.PostChannelID, PostMessageID: r.PostMessageID, CountMessageID: r.CountMessageID,
			State: r.State, OriginalDeleted: r.OriginalDeleted,
		},
		sqlc.StarboardMessageFlag{Locked: r.Locked, Frozen: r.Frozen, Trashed: r.Trashed, Forced: r.Forced},
	)
}

func (s *Service) GetEntry(ctx context.Context, req *starboardv1.GetEntryRequest) (*starboardv1.GetEntryResponse, error) {
	for _, id := range []uint64{req.GuildId, req.MessageId} {
		if err := discord.ValidateID(id); err != nil {
			return nil, err
		}
	}
	row, err := sqlc.New(s.pool).GetStarboardEntry(ctx, sqlc.GetStarboardEntryParams{GuildID: int64(req.GuildId), ID: int64(req.MessageId)})
	if errors.Is(err, pgx.ErrNoRows) {
		return &starboardv1.GetEntryResponse{}, nil
	}
	if err != nil {
		return nil, reason.Internal("get entry", err)
	}
	return &starboardv1.GetEntryResponse{Entry: entryOfJoinedRow(sqlc.ListStarboardEntriesByAuthorRow(row))}, nil
}
