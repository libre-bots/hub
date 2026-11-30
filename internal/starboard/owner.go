package starboard

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/libre-bots/hub/internal/notify"
	"github.com/libre-bots/hub/internal/privacy"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

// Owner counts, exports and deletes the starboard data of users and guilds.
type Owner struct {
	pool     *pgxpool.Pool
	notifier notify.Notifier
}

func NewOwner(pool *pgxpool.Pool, n notify.Notifier) *Owner {
	return &Owner{pool: pool, notifier: n}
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

func nonZero(counts ...privacy.CategoryCount) []privacy.CategoryCount {
	var out []privacy.CategoryCount
	for _, c := range counts {
		if c.Count > 0 {
			out = append(out, c)
		}
	}
	return out
}

func (o *Owner) CountUser(ctx context.Context, userID uint64) ([]privacy.CategoryCount, error) {
	n, err := sqlc.New(o.pool).CountStarboardEntriesByAuthor(ctx, int64(userID))
	if err != nil {
		return nil, err
	}
	return nonZero(privacy.CategoryCount{Category: "starboard-entries", Count: n}), nil
}

func (o *Owner) ExportUser(ctx context.Context, userID uint64) (any, error) {
	rows, err := sqlc.New(o.pool).ListStarboardEntriesByAuthor(ctx, int64(userID))
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	entries := make([]exportedEntry, len(rows))
	for i, r := range rows {
		entries[i] = exportedEntry{
			GuildID:   strconv.FormatInt(r.GuildID, 10),
			ChannelID: strconv.FormatInt(r.ChannelID, 10),
			MessageID: strconv.FormatInt(r.MessageID, 10),
			Upvotes:   r.Upvotes,
			Downvotes: r.Downvotes,
			State:     r.State,
			CreatedAt: r.CreatedAt.UTC().Format(time.RFC3339),
		}
		if r.PostChannelID != nil {
			entries[i].PostedIn = strconv.FormatInt(*r.PostChannelID, 10)
		}
	}
	return map[string]any{"entries": entries}, nil
}

func (o *Owner) DeleteUser(ctx context.Context, userID uint64) ([]privacy.CategoryCount, error) {
	n, err := sqlc.New(o.pool).DeleteStarboardEntriesByAuthor(ctx, int64(userID))
	if err != nil {
		return nil, err
	}
	return nonZero(privacy.CategoryCount{Category: "starboard-entries", Count: n}), nil
}

func (o *Owner) CountGuild(ctx context.Context, guildID uint64) ([]privacy.CategoryCount, error) {
	c, err := sqlc.New(o.pool).CountStarboardGuild(ctx, int64(guildID))
	if err != nil {
		return nil, err
	}
	return guildCategories(c.Settings, c.Emojis, c.Tiers, c.Entries, c.Flags), nil
}

func guildCategories(settings, emojis, tiers, entries, flags int64) []privacy.CategoryCount {
	return nonZero(
		privacy.CategoryCount{Category: "starboard-settings", Count: settings},
		privacy.CategoryCount{Category: "starboard-emojis", Count: emojis},
		privacy.CategoryCount{Category: "starboard-tiers", Count: tiers},
		privacy.CategoryCount{Category: "starboard-entries", Count: entries},
		privacy.CategoryCount{Category: "starboard-message-flags", Count: flags},
	)
}

func (o *Owner) DeleteGuild(ctx context.Context, guildID uint64) ([]privacy.CategoryCount, error) {
	id := int64(guildID)
	var settings, emojis, tiers, entries, flags int64
	err := pgx.BeginFunc(ctx, o.pool, func(tx pgx.Tx) (err error) {
		q := sqlc.New(tx)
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
		if entries, err = q.DeleteStarboardGuildEntries(ctx, id); err != nil {
			return fmt.Errorf("delete entries: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("delete starboard data: %w", err)
	}
	if settings > 0 {
		if err := o.notifier.Publish(ctx, notify.Event{Topic: TopicConfig, Bot: Bot, GuildID: guildID}); err != nil {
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
	return guildCategories(settings, emojis, tiers, entries, flags), nil
}
