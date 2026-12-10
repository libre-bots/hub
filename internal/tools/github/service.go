package github

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/types/known/timestamppb"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	toolsv1 "github.com/libre-bots/hub/gen/librebots/tools/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/store/sqlc"
	"github.com/libre-bots/hub/internal/tools/relay"
)

const (
	// TopicProblems announces a new problem of a guild's connection; publish it after recording one.
	TopicProblems = "tools_github_problems"

	maxEvents       = 50
	maxNames        = 50
	maxPatterns     = 50
	maxIgnoredUsers = 100
	maxPattern      = 255
)

var (
	errConnectionNotFound = errors.New("connection not found")
	errConnectionChanged  = errors.New("connection in another channel")

	webhookToken = regexp.MustCompile(`^[A-Za-z0-9_-]{1,100}$`)
	connectionID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	conclusion   = regexp.MustCompile(`^[a-z_]{1,64}$`)
)

// Options configure the GitHub relay on the hub's side.
type Options struct {
	// PublicURL is the public base URL of the hub's HTTP listener, without a trailing slash.
	PublicURL string
	// Box encrypts the webhook tokens and secrets.
	Box *relay.Box
}

type Service struct {
	toolsv1.UnimplementedGitHubServiceServer

	pool      *pgxpool.Pool
	n         server.Notifier
	now       func() time.Time
	done      <-chan struct{}
	publicURL string
	box       *relay.Box
}

func Register(s *server.Server, r grpc.ServiceRegistrar, o Options) {
	toolsv1.RegisterGitHubServiceServer(r, &Service{
		pool:      s.Pool(),
		n:         s.Notifier(),
		now:       s.Now,
		done:      s.Done(),
		publicURL: o.PublicURL,
		box:       o.Box,
	})
}

func invalid(r hubv1.Reason, msg string) error {
	return server.Error(codes.InvalidArgument, r, msg)
}

func notFound() error {
	return server.Error(codes.NotFound, hubv1.Reason_REASON_CONNECTION_NOT_FOUND, "connection not found")
}

func connectionChanged() error {
	return server.Error(codes.FailedPrecondition, hubv1.Reason_REASON_CONNECTION_CHANGED, "connection in another channel")
}

func (s *Service) requireRegisteredGuild(ctx context.Context, guildID uint64) error {
	registered, err := sqlc.New(s.pool).IsGuildRegistered(ctx, sqlc.IsGuildRegisteredParams{
		Bot: server.MustClient(ctx).Bot, GuildID: int64(guildID),
	})
	if err != nil {
		return server.Internal("check the guild", err)
	}
	if !registered {
		return server.Error(codes.NotFound, hubv1.Reason_REASON_GUILD_NOT_REGISTERED, "guild not registered")
	}
	return nil
}

func validateConnectionRef(guildID uint64, id string) error {
	if err := server.ValidateID(guildID); err != nil {
		return err
	}
	if !connectionID.MatchString(id) {
		return notFound()
	}
	return nil
}

// q must run in a transaction, which holds the lock until it ends.
func lockConnection(ctx context.Context, q *sqlc.Queries, guildID uint64, id string, expectedChannel uint64) (sqlc.ToolsGithubConnection, error) {
	row, err := q.LockGitHubConnection(ctx, sqlc.LockGitHubConnectionParams{GuildID: int64(guildID), ID: id})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return row, errConnectionNotFound
	case err == nil && expectedChannel != 0 && uint64(row.ChannelID) != expectedChannel:
		return row, errConnectionChanged
	}
	return row, err
}

func validateWebhook(w *toolsv1.Webhook) error {
	if w == nil {
		return invalid(hubv1.Reason_REASON_INVALID_WEBHOOK, "webhook missing")
	}
	for _, id := range []uint64{w.ChannelId, w.WebhookId} {
		if err := server.ValidateID(id); err != nil {
			return err
		}
	}
	if !webhookToken.MatchString(w.Token) {
		return invalid(hubv1.Reason_REASON_INVALID_WEBHOOK, "invalid webhook token")
	}
	return nil
}

func validateEvents(events []*toolsv1.EventFilter) error {
	if len(events) > maxEvents {
		return invalid(hubv1.Reason_REASON_INVALID_SETTING, "too many events")
	}
	seen := make(map[string]bool, len(events))
	for _, e := range events {
		kind, supported := relay.Events[e.GetEvent()]
		if !supported || seen[e.Event] {
			return invalid(hubv1.Reason_REASON_INVALID_SETTING, "unsupported or repeated event")
		}
		seen[e.Event] = true
		for _, action := range e.Actions {
			if !slices.Contains(kind.Actions, action) {
				return invalid(hubv1.Reason_REASON_INVALID_SETTING, "unsupported action")
			}
		}
		if len(e.Conclusions) > 0 && !kind.Concludes || len(e.Conclusions) > maxNames {
			return invalid(hubv1.Reason_REASON_INVALID_SETTING, "conclusions for an event without them, or too many")
		}
		for _, name := range e.Conclusions {
			if !conclusion.MatchString(name) {
				return invalid(hubv1.Reason_REASON_INVALID_SETTING, "invalid conclusion")
			}
		}
	}
	return nil
}

func validatePatterns(patterns []string, limit int) error {
	if len(patterns) > limit {
		return invalid(hubv1.Reason_REASON_INVALID_SETTING, "too many patterns")
	}
	for _, p := range patterns {
		if p == "" || len(p) > maxPattern || !utf8.ValidString(p) {
			return invalid(hubv1.Reason_REASON_INVALID_SETTING, "invalid pattern")
		}
		for _, r := range p {
			if unicode.IsControl(r) {
				return invalid(hubv1.Reason_REASON_INVALID_SETTING, "invalid pattern")
			}
		}
	}
	return nil
}

func filtersFrom(f *toolsv1.Filters) relay.Filters {
	out := relay.Filters{
		Branches:     f.GetBranches(),
		Repositories: f.GetRepositories(),
		Labels:       f.GetLabels(),
		IgnoredUsers: f.GetIgnoredUsers(),
	}
	for _, e := range f.GetEvents() {
		out.Events = append(out.Events, relay.EventFilter{Event: e.Event, Actions: e.Actions, Conclusions: e.Conclusions})
	}
	return out
}

func filtersOf(f relay.Filters) *toolsv1.Filters {
	out := &toolsv1.Filters{
		Branches:     f.Branches,
		Repositories: f.Repositories,
		Labels:       f.Labels,
		IgnoredUsers: f.IgnoredUsers,
	}
	for _, e := range f.Events {
		out.Events = append(out.Events, &toolsv1.EventFilter{Event: e.Event, Actions: e.Actions, Conclusions: e.Conclusions})
	}
	return out
}

func (s *Service) connectionOf(r sqlc.ToolsGithubConnection) (*toolsv1.Connection, error) {
	var filters relay.Filters
	if err := json.Unmarshal(r.Filters, &filters); err != nil {
		return nil, err
	}
	c := &toolsv1.Connection{
		Id:        r.ID,
		GuildId:   uint64(r.GuildID),
		ChannelId: uint64(r.ChannelID),
		WebhookId: uint64(r.WebhookID),
		Url:       s.publicURL + "/github/" + r.ID,
		Status:    statusFromSQL[r.Status],
		Filters:   filtersOf(filters),
		CreatedAt: timestamppb.New(r.CreatedAt),
	}
	if r.TargetKind != nil && r.Target != nil {
		c.TargetKind = targetKindFromSQL[*r.TargetKind]
		c.Target = *r.Target
	}
	if r.PauseReason != nil {
		c.PauseReason = problemKindFromSQL[*r.PauseReason]
	}
	if r.LastDeliveryAt != nil {
		c.LastDeliveryAt = timestamppb.New(*r.LastDeliveryAt)
	}
	return c, nil
}

func newSecret() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func newConnectionID() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
