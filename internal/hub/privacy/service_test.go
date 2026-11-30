package privacy_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/testkit"
)

func TestPrivacyCallsRejectInvalidIDs(t *testing.T) {
	env := setup(t, &testkit.FakeOwner{})
	c := client(t, env, "alpha")
	ctx := context.Background()

	calls := map[string]func() error{
		"CountUserData": func() error {
			_, err := c.CountUserData(ctx, &hubv1.CountUserDataRequest{})
			return err
		},
		"ExportUserData": func() error {
			_, err := c.ExportUserData(ctx, &hubv1.ExportUserDataRequest{})
			return err
		},
		"DeleteUserData": func() error {
			_, err := c.DeleteUserData(ctx, &hubv1.DeleteUserDataRequest{})
			return err
		},
		"RequestUserDeletion": func() error {
			_, err := c.RequestUserDeletion(ctx, &hubv1.RequestUserDeletionRequest{})
			return err
		},
		"CountGuildData": func() error {
			_, err := c.CountGuildData(ctx, &hubv1.CountGuildDataRequest{})
			return err
		},
		"DeleteGuildData": func() error {
			_, err := c.DeleteGuildData(ctx, &hubv1.DeleteGuildDataRequest{})
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			err := call()
			require.Equal(t, codes.InvalidArgument, status.Code(err))
			require.Equal(t, hubv1.Reason_REASON_INVALID_ID, server.ReasonOf(err))
		})
	}
}
