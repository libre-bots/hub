package starboard

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/starboard/config"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

// Owner counts, exports and deletes the starboard data of users and guilds.
type Owner struct {
	pool     *pgxpool.Pool
	notifier server.Notifier
	now      func() time.Time
}

func newOwner(pool *pgxpool.Pool, n server.Notifier, now func() time.Time) *Owner {
	return &Owner{pool: pool, notifier: n, now: now}
}

func (o *Owner) CountUser(ctx context.Context, userID uint64) ([]server.CategoryCount, error) {
	n, err := sqlc.New(o.pool).CountStarboardEntriesByAuthor(ctx, int64(userID))
	if err != nil {
		return nil, err
	}
	return nonZero(server.CategoryCount{Category: "starboard-entries", Count: n}), nil
}

func (o *Owner) ExportUser(ctx context.Context, userID uint64) (any, error) {
	rows, err := sqlc.New(o.pool).ListStarboardEntriesByAuthor(ctx, int64(userID))
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	exported := make([]exportedEntry, len(rows))
	for i, r := range rows {
		exported[i] = exportedEntry{
			GuildID:   strconv.FormatInt(r.GuildID, 10),
			ChannelID: strconv.FormatInt(r.ChannelID, 10),
			MessageID: strconv.FormatInt(r.MessageID, 10),
			Upvotes:   r.Upvotes,
			Downvotes: r.Downvotes,
			State:     string(r.State),
			CreatedAt: r.CreatedAt.UTC().Format(time.RFC3339),
		}
		if r.PostChannelID != nil {
			exported[i].PostedIn = strconv.FormatInt(*r.PostChannelID, 10)
		}
	}
	return map[string]any{"entries": exported}, nil
}

func (o *Owner) DeleteUser(ctx context.Context, userID uint64) ([]server.CategoryCount, error) {
	n, err := sqlc.New(o.pool).DeleteStarboardEntriesByAuthor(ctx, sqlc.DeleteStarboardEntriesByAuthorParams{
		AuthorID: int64(userID), Now: o.now(),
	})
	if err != nil {
		return nil, err
	}
	return nonZero(server.CategoryCount{Category: "starboard-entries", Count: n}), nil
}

func (o *Owner) CountGuild(ctx context.Context, guildID uint64) ([]server.CategoryCount, error) {
	c, err := sqlc.New(o.pool).CountStarboardGuild(ctx, int64(guildID))
	if err != nil {
		return nil, err
	}
	return guildCategories(c.Settings, c.Emojis, c.Tiers, c.Entries, c.Flags, c.Deletions), nil
}

func guildCategories(settings, emojis, tiers, entryCount, flags, deletions int64) []server.CategoryCount {
	return nonZero(
		server.CategoryCount{Category: "starboard-settings", Count: settings},
		server.CategoryCount{Category: "starboard-emojis", Count: emojis},
		server.CategoryCount{Category: "starboard-tiers", Count: tiers},
		server.CategoryCount{Category: "starboard-entries", Count: entryCount},
		server.CategoryCount{Category: "starboard-message-flags", Count: flags},
		server.CategoryCount{Category: "starboard-post-deletions", Count: deletions},
	)
}

func (o *Owner) DeleteGuild(ctx context.Context, guildID uint64) ([]server.CategoryCount, error) {
	id := int64(guildID)
	var settings, emojis, tiers, entryCount, flags, deletions int64
	err := pgx.BeginFunc(ctx, o.pool, func(tx pgx.Tx) (err error) {
		q := sqlc.New(tx)
		if err = q.LockStarboardConfig(ctx, id); err != nil {
			return fmt.Errorf("lock config: %w", err)
		}
		if settings, err = q.DeleteStarboardGuildSettings(ctx, id); err != nil {
			return fmt.Errorf("delete settings: %w", err)
		}
		if emojis, err = q.DeleteStarboardGuildEmojis(ctx, id); err != nil {
			return fmt.Errorf("delete emojis: %w", err)
		}
		if tiers, err = q.DeleteStarboardGuildTiers(ctx, id); err != nil {
			return fmt.Errorf("delete tiers: %w", err)
		}
		if flags, err = q.DeleteStarboardGuildMessageFlags(ctx, id); err != nil {
			return fmt.Errorf("delete message flags: %w", err)
		}
		if entryCount, err = q.DeleteStarboardGuildEntries(ctx, id); err != nil {
			return fmt.Errorf("delete entries: %w", err)
		}
		// While the bot is in the guild it can still delete these posts, so the rows stay for it.
		if deletions, err = q.DeleteStarboardGuildPostDeletions(ctx, sqlc.DeleteStarboardGuildPostDeletionsParams{GuildID: id, Bot: Bot}); err != nil {
			return fmt.Errorf("delete post deletions: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("delete starboard data: %w", err)
	}
	if settings > 0 {
		if err := o.notifier.Publish(ctx, server.Event{Topic: config.TopicConfig, Bot: Bot, GuildID: guildID}); err != nil {
			return nil, fmt.Errorf("publish removed config: %w", err)
		}
	}
	// A freeze that held an entry lock may have written flags after the first delete; deleting them
	// inside the transaction would lock flags after entries and deadlock with ReportStars.
	late, err := sqlc.New(o.pool).DeleteStarboardGuildMessageFlags(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("delete late message flags: %w", err)
	}
	flags += late
	return guildCategories(settings, emojis, tiers, entryCount, flags, deletions), nil
}

type exportedEntry struct {
	GuildID   string `json:"guild_id"`
	ChannelID string `json:"channel_id"`
	MessageID string `json:"message_id"`
	Upvotes   int32  `json:"upvotes"`
	Downvotes int32  `json:"downvotes"`
	State     string `json:"state"`
	PostedIn  string `json:"posted_in,omitempty"`
	CreatedAt string `json:"created_at"`
}

func nonZero(counts ...server.CategoryCount) []server.CategoryCount {
	var out []server.CategoryCount
	for _, c := range counts {
		if c.Count > 0 {
			out = append(out, c)
		}
	}
	return out
}
