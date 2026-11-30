package privacy_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	"github.com/libre-bots/hub/internal/testkit"
)

func TestMain(m *testing.M) {
	testkit.Main(m)
}

func gid(n uint64) uint64 { return n << 22 }

func setup(t *testing.T, owner *testkit.FakeOwner) *testkit.Env {
	t.Helper()
	return testkit.New(t, testkit.WithBot("alpha", owner, func(grpc.ServiceRegistrar) {}))
}

func client(t *testing.T, env *testkit.Env, bot string) hubv1.PrivacyServiceClient {
	t.Helper()
	return hubv1.NewPrivacyServiceClient(env.Conn(t, bot))
}

func pending(t *testing.T, c hubv1.PrivacyServiceClient) []*hubv1.PendingUserDeletion {
	t.Helper()
	resp, err := c.ListPendingUserDeletions(context.Background(), &hubv1.ListPendingUserDeletionsRequest{})
	require.NoError(t, err)
	return resp.Deletions
}
