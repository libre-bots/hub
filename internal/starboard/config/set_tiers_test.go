package config_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
)

func TestTiersAreValidatedAndLimited(t *testing.T) {
	c, _ := setup(t)
	set := func(tiers ...*starboardv1.Tier) (*starboardv1.SetTiersResponse, error) {
		return c.SetTiers(context.Background(), &starboardv1.SetTiersRequest{GuildId: gid(1), Tiers: tiers})
	}
	color := func(v uint32) *uint32 { return &v }

	many := make([]*starboardv1.Tier, 11)
	for i := range many {
		many[i] = &starboardv1.Tier{Threshold: uint32(i + 1), Color: color(1)}
	}
	_, err := set(many...)
	requireReason(t, err, hubv1.Reason_REASON_LIMIT_REACHED)

	_, err = set(&starboardv1.Tier{Threshold: 0, Color: color(1)})
	requireReason(t, err, hubv1.Reason_REASON_INVALID_THRESHOLD)
	_, err = set(&starboardv1.Tier{Threshold: 5, Color: color(1)}, &starboardv1.Tier{Threshold: 5, Color: color(2)})
	requireReason(t, err, hubv1.Reason_REASON_INVALID_THRESHOLD)
	_, err = set(&starboardv1.Tier{Threshold: 5, Color: color(0x1000000)})
	requireReason(t, err, hubv1.Reason_REASON_INVALID_SETTING)
	_, err = set(&starboardv1.Tier{Threshold: 5})
	requireReason(t, err, hubv1.Reason_REASON_INVALID_SETTING)
	_, err = set(&starboardv1.Tier{Threshold: 5, Emoji: unicode(" ")})
	requireReason(t, err, hubv1.Reason_REASON_INVALID_EMOJI)
	_, err = set(&starboardv1.Tier{Threshold: 5, Emoji: custom(0)})
	requireReason(t, err, hubv1.Reason_REASON_INVALID_ID)

	resp, err := set(
		&starboardv1.Tier{Threshold: 10, Emoji: unicode("x")},
		&starboardv1.Tier{Threshold: 3, Color: color(0xFFFFFF)},
		&starboardv1.Tier{Threshold: 8, Emoji: unicode("w"), Color: color(0x00FF00)},
		&starboardv1.Tier{Threshold: 6, Emoji: custom(4)},
	)
	require.NoError(t, err)
	require.Len(t, resp.Config.Tiers, 4)
	require.EqualValues(t, 3, resp.Config.Tiers[0].Threshold)
	require.EqualValues(t, 0xFFFFFF, *resp.Config.Tiers[0].Color)
	require.Nil(t, resp.Config.Tiers[0].Emoji)
	require.EqualValues(t, 6, resp.Config.Tiers[1].Threshold)
	require.True(t, proto.Equal(custom(4), resp.Config.Tiers[1].Emoji))
	require.EqualValues(t, 8, resp.Config.Tiers[2].Threshold)
	require.True(t, proto.Equal(unicode("w"), resp.Config.Tiers[2].Emoji))
	require.EqualValues(t, 0x00FF00, *resp.Config.Tiers[2].Color)
	require.EqualValues(t, 10, resp.Config.Tiers[3].Threshold)
	require.Nil(t, resp.Config.Tiers[3].Color)
}

func TestSetTiersOnAFreshGuildCreatesTheDefaults(t *testing.T) {
	c, _ := setup(t)
	tiers := []*starboardv1.Tier{{Threshold: 4, Emoji: unicode("y")}}
	resp, err := c.SetTiers(context.Background(), &starboardv1.SetTiersRequest{GuildId: gid(3), Tiers: tiers})
	require.NoError(t, err)
	want := defaultConfig(gid(3))
	want.Tiers = tiers
	require.True(t, proto.Equal(want, resp.Config), resp.Config)
}
