package tools

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

const categoryConnections = "github-connections"

// Owner counts and deletes the tools data of guilds; the tools bot stores nothing about users.
type Owner struct {
	pool *pgxpool.Pool
}

func newOwner(pool *pgxpool.Pool) *Owner {
	return &Owner{pool: pool}
}

func (o *Owner) CountUser(context.Context, uint64) ([]server.CategoryCount, error) { return nil, nil }

func (o *Owner) ExportUser(context.Context, uint64) (any, error) { return nil, nil }

func (o *Owner) DeleteUser(context.Context, uint64) ([]server.CategoryCount, error) { return nil, nil }

func (o *Owner) CountGuild(ctx context.Context, guildID uint64) ([]server.CategoryCount, error) {
	n, err := sqlc.New(o.pool).CountGitHubConnectionsOfGuild(ctx, int64(guildID))
	if err != nil || n == 0 {
		return nil, err
	}
	return []server.CategoryCount{{Category: categoryConnections, Count: n}}, nil
}

// DeleteGuild deletes the guild's connections; their waiting messages, delivery ids and problems go with them.
func (o *Owner) DeleteGuild(ctx context.Context, guildID uint64) ([]server.CategoryCount, error) {
	n, err := sqlc.New(o.pool).DeleteGitHubConnectionsOfGuild(ctx, int64(guildID))
	if err != nil || n == 0 {
		return nil, err
	}
	return []server.CategoryCount{{Category: categoryConnections, Count: n}}, nil
}
