package github

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	toolsv1 "github.com/libre-bots/hub/gen/librebots/tools/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/store/sqlc"
	"github.com/libre-bots/hub/internal/tools/relay"
)

var filterFields = []string{"events", "branches", "repositories", "labels", "ignored_users"}

func (s *Service) UpdateConnection(ctx context.Context, req *toolsv1.UpdateConnectionRequest) (*toolsv1.UpdateConnectionResponse, error) {
	if err := validateConnectionRef(req.GuildId, req.ConnectionId); err != nil {
		return nil, err
	}
	paths := req.UpdateMask.GetPaths()
	if len(paths) == 0 {
		return nil, invalid(hubv1.Reason_REASON_INVALID_SETTING, "nothing named")
	}
	setWebhook, fields := false, map[string]bool{}
	for _, p := range paths {
		field, isFilter := strings.CutPrefix(p, "filters.")
		switch {
		case p == "webhook":
			setWebhook = true
		case p == "filters":
			for _, f := range filterFields {
				fields[f] = true
			}
		case isFilter && slices.Contains(filterFields, field):
			fields[field] = true
		default:
			return nil, invalid(hubv1.Reason_REASON_INVALID_SETTING, "unknown path "+p)
		}
	}
	if setWebhook {
		if err := validateWebhook(req.Webhook); err != nil {
			return nil, err
		}
	}
	f := req.Filters
	checks := []struct {
		field string
		check func() error
	}{
		{"events", func() error { return validateEvents(f.GetEvents()) }},
		{"branches", func() error { return validatePatterns(f.GetBranches(), maxPatterns) }},
		{"repositories", func() error { return validatePatterns(f.GetRepositories(), maxPatterns) }},
		{"labels", func() error { return validatePatterns(f.GetLabels(), maxPatterns) }},
		{"ignored_users", func() error { return validatePatterns(f.GetIgnoredUsers(), maxIgnoredUsers) }},
	}
	for _, c := range checks {
		if fields[c.field] {
			if err := c.check(); err != nil {
				return nil, err
			}
		}
	}

	var row sqlc.ToolsGithubConnection
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) (err error) {
		q := sqlc.New(tx)
		row, err = q.LockGitHubConnection(ctx, sqlc.LockGitHubConnectionParams{GuildID: int64(req.GuildId), ID: req.ConnectionId})
		if errors.Is(err, pgx.ErrNoRows) {
			return errConnectionNotFound
		}
		if err != nil {
			return err
		}
		now := s.now()
		if len(fields) > 0 {
			var stored relay.Filters
			if err := json.Unmarshal(row.Filters, &stored); err != nil {
				return err
			}
			given := filtersFrom(req.Filters)
			if fields["events"] {
				stored.Events = given.Events
			}
			if fields["branches"] {
				stored.Branches = given.Branches
			}
			if fields["repositories"] {
				stored.Repositories = given.Repositories
			}
			if fields["labels"] {
				stored.Labels = given.Labels
			}
			if fields["ignored_users"] {
				stored.IgnoredUsers = given.IgnoredUsers
			}
			encoded, err := json.Marshal(stored)
			if err != nil {
				return err
			}
			if row, err = q.SetGitHubConnectionFilters(ctx, sqlc.SetGitHubConnectionFiltersParams{ID: row.ID, Filters: encoded, Now: now}); err != nil {
				return err
			}
		}
		if setWebhook {
			row, err = q.SetGitHubConnectionWebhook(ctx, sqlc.SetGitHubConnectionWebhookParams{
				ID:           row.ID,
				ChannelID:    int64(req.Webhook.ChannelId),
				WebhookID:    int64(req.Webhook.WebhookId),
				WebhookToken: s.box.Seal([]byte(req.Webhook.Token), relay.TokenName(row.ID)),
				Now:          now,
			})
			if err != nil {
				return err
			}
			return q.DeleteGitHubProblemsOfConnection(ctx, row.ID)
		}
		return nil
	})
	if errors.Is(err, errConnectionNotFound) {
		return nil, notFound()
	}
	if err != nil {
		return nil, server.Internal("update connection", err)
	}
	conn, err := s.connectionOf(row)
	if err != nil {
		return nil, server.Internal("read connection", err)
	}
	return &toolsv1.UpdateConnectionResponse{Connection: conn}, nil
}
