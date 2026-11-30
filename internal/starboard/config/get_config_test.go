package config_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
)

func TestGetConfigOfAnUnknownGuildIsEmpty(t *testing.T) {
	c, _ := setup(t)
	resp, err := c.GetConfig(context.Background(), &starboardv1.GetConfigRequest{GuildId: gid(1)})
	require.NoError(t, err)
	require.Nil(t, resp.Config)
}
