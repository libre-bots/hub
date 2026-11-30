package entries

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/libre-bots/hub/internal/store/sqlc"
)

const staleClaimAge = 24 * time.Hour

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
