package entries

import (
	"context"
	"crypto/rand"
	"errors"
	"math"
	"math/big"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

type Service struct {
	starboardv1.UnimplementedEntryServiceServer

	pool *pgxpool.Pool
	now  func() time.Time
}

func Register(s *server.Server, r grpc.ServiceRegistrar) {
	starboardv1.RegisterEntryServiceServer(r, &Service{pool: s.Pool(), now: s.Now})
}

func invalid(r hubv1.Reason, msg string) error {
	return server.Error(codes.InvalidArgument, r, msg)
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
		State:           entryStateFromSQL[r.State],
		Post:            postOf(r.PostChannelID, r.PostMessageID, r.CountMessageID),
		OriginalDeleted: r.OriginalDeleted,
		Flags:           &starboardv1.MessageFlags{Locked: flags.Locked, Frozen: flags.Frozen, Trashed: flags.Trashed, Forced: flags.Forced},
	}
	if r.BoardChannelID != nil {
		e.BoardChannelId = uint64(*r.BoardChannelID)
	}
	return e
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
