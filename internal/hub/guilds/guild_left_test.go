package guilds_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	"github.com/libre-bots/hub/internal/testkit"
)

func TestGuildLeftIsIdempotent(t *testing.T) {
	env := testkit.New(t)
	c := client(t, env, "alpha")
	join(t, c, gid(2), "de", 1)
	first := env.Clock.Now()
	_, err := c.GuildLeft(context.Background(), &hubv1.GuildLeftRequest{GuildId: gid(2)})
	require.NoError(t, err)
	env.Clock.Advance(time.Hour)
	_, err = c.GuildLeft(context.Background(), &hubv1.GuildLeftRequest{GuildId: gid(2)})
	require.NoError(t, err)

	r := loadRow(t, env, "alpha", gid(2))
	require.NotNil(t, r.leftAt)
	require.Equal(t, first, *r.leftAt)

	_, err = c.GuildLeft(context.Background(), &hubv1.GuildLeftRequest{GuildId: gid(9)})
	require.NoError(t, err)
	require.Equal(t, 1, countRows(t, env))
}
