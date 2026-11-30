package privacy_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	"github.com/libre-bots/hub/internal/testkit"
)

func TestExportEnvelope(t *testing.T) {
	owner := &testkit.FakeOwner{Exports: map[uint64]any{7: map[string]any{"entries": []any{"x"}}}}
	env := setup(t, owner)
	ctx := context.Background()

	resp, err := client(t, env, "alpha").ExportUserData(ctx, &hubv1.ExportUserDataRequest{UserId: 7})
	require.NoError(t, err)
	var got map[string]any
	require.NoError(t, json.Unmarshal([]byte(resp.Json), &got))
	require.Equal(t, "alpha", got["bot"])
	require.Equal(t, "7", got["user_id"])
	require.Equal(t, env.Clock.Now().UTC().Format(time.RFC3339), got["exported_at"])
	require.Equal(t, map[string]any{"entries": []any{"x"}}, got["data"])

	resp, err = client(t, env, "beta").ExportUserData(ctx, &hubv1.ExportUserDataRequest{UserId: 7})
	require.NoError(t, err)
	got = nil
	require.NoError(t, json.Unmarshal([]byte(resp.Json), &got))
	require.Equal(t, "beta", got["bot"])
	require.Equal(t, map[string]any{}, got["data"])
}
