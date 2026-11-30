package server

import (
	"context"
	"log/slog"
	"maps"
	"net"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/reflection"
)

type Options struct {
	Pool       *pgxpool.Pool
	Bots       map[string]string
	Reflection bool
	TLS        credentials.TransportCredentials // nil: plaintext
	Now        func() time.Time
	Notifier   Notifier     // nil: in-process
	Logger     *slog.Logger // nil: discard
	Version    string       // empty: "dev"
}

type Server struct {
	opts   Options
	grpc   *grpc.Server
	access *access
	owners *Owners
	health *health.Server
	done   chan struct{}
	once   sync.Once
}

// KeepaliveParams returns the keepalive settings the server is built with.
func KeepaliveParams() (keepalive.ServerParameters, keepalive.EnforcementPolicy) {
	return keepalive.ServerParameters{
		Time:    30 * time.Second,
		Timeout: 10 * time.Second,
	}, keepalive.EnforcementPolicy{
		MinTime:             10 * time.Second,
		PermitWithoutStream: true,
	}
}

func New(o Options) *Server {
	acc := newAccess()
	ts := newTokens(o.Bots)
	if o.Now == nil {
		panic("server: Options.Now is required")
	}
	if o.Notifier == nil {
		o.Notifier = NewLocalNotifier(256)
	}
	if o.Version == "" {
		o.Version = "dev"
	}
	logger := o.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	kp, ep := KeepaliveParams()
	grpcOpts := []grpc.ServerOption{
		grpc.ChainUnaryInterceptor(authUnary(ts, acc), recoveryUnary(logger), loggingUnary(logger)),
		grpc.ChainStreamInterceptor(authStream(ts, acc), recoveryStream(logger), loggingStream(logger)),
		grpc.KeepaliveParams(kp),
		grpc.KeepaliveEnforcementPolicy(ep),
	}
	if o.TLS != nil {
		grpcOpts = append(grpcOpts, grpc.Creds(o.TLS))
	}
	s := &Server{
		opts:   o,
		grpc:   grpc.NewServer(grpcOpts...),
		access: acc,
		owners: newOwners(),
		health: health.NewServer(),
		done:   make(chan struct{}),
	}
	healthpb.RegisterHealthServer(s.grpc, s.health)
	acc.open(healthpb.Health_ServiceDesc.ServiceName)
	if o.Reflection {
		reflection.Register(s.grpc)
		acc.open("grpc.reflection.v1.ServerReflection", "grpc.reflection.v1alpha.ServerReflection")
	}
	return s
}

// RegisterBot registers a bot's own services together with its DataOwner. Call it before Serve.
func (s *Server) RegisterBot(name string, owner DataOwner, register func(grpc.ServiceRegistrar)) {
	s.owners.Set(name, owner)
	register(&botRegistrar{server: s.grpc, access: s.access, bot: name})
}

// RegisterService registers a service that every bot with a valid token may call. Call it before Serve.
func (s *Server) RegisterService(desc *grpc.ServiceDesc, impl any) {
	s.grpc.RegisterService(desc, impl)
}

func (s *Server) Owners() *Owners { return s.owners }

func (s *Server) Pool() *pgxpool.Pool { return s.opts.Pool }

func (s *Server) Notifier() Notifier { return s.opts.Notifier }

func (s *Server) Now() time.Time { return s.opts.Now() }

// Bots returns the configured bot names, sorted.
func (s *Server) Bots() []string { return slices.Sorted(maps.Keys(s.opts.Bots)) }

func (s *Server) Version() string { return s.opts.Version }

// Serve marks the server healthy and blocks until it stops.
func (s *Server) Serve(lis net.Listener) error {
	s.health.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
	return s.grpc.Serve(lis)
}

// Done is closed when Shutdown begins.
func (s *Server) Done() <-chan struct{} { return s.done }

// Shutdown stops gracefully; ctx bounds only the graceful phase, and it returns once every handler has returned.
func (s *Server) Shutdown(ctx context.Context) {
	s.once.Do(func() { close(s.done) })
	s.health.Shutdown()
	stopped := make(chan struct{})
	go func() {
		s.grpc.GracefulStop()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-ctx.Done():
		s.grpc.Stop()
		<-stopped
	}
}

type botRegistrar struct {
	server *grpc.Server
	access *access
	bot    string
}

func (r *botRegistrar) RegisterService(desc *grpc.ServiceDesc, impl any) {
	r.access.own(desc.ServiceName, r.bot)
	r.server.RegisterService(desc, impl)
}
