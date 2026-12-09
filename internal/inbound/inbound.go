// Package inbound receives GitHub's webhooks for the tools bot and posts them to Discord through a work queue.
package inbound

import (
	"context"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/libre-bots/hub/internal/tools/relay"
)

const (
	// RequestConnections is how many database connections the deliveries share, besides one per worker.
	RequestConnections = 4

	// bodyBudget bounds the memory that payloads being received may take together.
	bodyBudget = 100 << 20

	// maxAdmitted bounds the deliveries in progress, so that a flood waits neither on the database nor on goroutines;
	// small deliveries take milliseconds, so 32 keeps a burst from GitHub flowing.
	maxAdmitted = 32

	defaultDiscordURL = "https://discord.com/api/v10"
	defaultPoll       = time.Second
	requestTimeout    = 15 * time.Second
)

// queueWait is how long a delivery waits for room in the body budget before it is refused.
var queueWait = 10 * time.Second

type Options struct {
	// Pool should allow no more than Workers + RequestConnections connections, so the relay cannot starve the rest of
	// the hub.
	Pool *pgxpool.Pool
	// Box opens the webhook tokens and secrets the hub stored.
	Box *relay.Box
	Now func() time.Time
	// Logger receives ids, never payloads, names or tokens; nil discards.
	Logger *slog.Logger
	// DiscordURL is the base of Discord's API; empty means https://discord.com/api/v10.
	DiscordURL string
	// Client sends to Discord; nil means a client with a 15 second timeout.
	Client *http.Client
	// Workers is the number of goroutines that post to Discord; at least 1.
	Workers int
	// Poll is how often an idle worker looks for messages that became due; 0 means a second.
	Poll time.Duration
	// UserAgent identifies the program to Discord.
	UserAgent string
	// ProblemRecorded is called with the guild of a connection that was just paused; nil ignores it.
	ProblemRecorded func(ctx context.Context, guildID uint64)
}

type Inbound struct {
	o        Options
	wake     chan struct{}
	admitted chan struct{}
	bodies   *budget
	// pausedUntil holds the end of a global rate limit in Unix nanoseconds.
	pausedUntil atomic.Int64
}

func New(o Options) *Inbound {
	if o.DiscordURL == "" {
		o.DiscordURL = defaultDiscordURL
	}
	if o.Client == nil {
		o.Client = &http.Client{Timeout: requestTimeout}
	}
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	o.Logger = o.Logger.With("bot", relay.Bot)
	if o.Poll == 0 {
		o.Poll = defaultPoll
	}
	if o.ProblemRecorded == nil {
		o.ProblemRecorded = func(context.Context, uint64) {}
	}
	o.Workers = max(o.Workers, 1)
	return &Inbound{o: o, wake: make(chan struct{}, 1), admitted: make(chan struct{}, maxAdmitted), bodies: newBudget(bodyBudget)}
}

// Handler serves POST /github/{id} for GitHub and GET /healthz for the container's health check.
func (in *Inbound) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /github/{id}", in.receive)
	mux.HandleFunc("GET /healthz", in.health)
	return mux
}

func (in *Inbound) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := in.o.Pool.Ping(ctx); err != nil {
		http.Error(w, "database unreachable", http.StatusServiceUnavailable)
		return
	}
	_, _ = w.Write([]byte("ok\n"))
}
