package server

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

func TestOpenServiceRunsWithoutClient(t *testing.T) {
	a := newAccess()
	a.open("grpc.health.v1.Health")
	ts := newTokens(map[string]string{"alpha": HashToken("alpha-token")})
	ctx := metadata.NewIncomingContext(t.Context(), metadata.Pairs("authorization", "Bearer alpha-token"))

	called := false
	handler := func(ctx context.Context, _ any) (any, error) {
		called = true
		assert.Panics(t, func() { MustClient(ctx) })
		return nil, nil
	}
	_, err := authUnary(ts, a)(ctx, nil,
		&grpc.UnaryServerInfo{FullMethod: "/grpc.health.v1.Health/Check"}, handler)
	assert.NoError(t, err)
	assert.True(t, called)
}
