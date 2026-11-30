package gen_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
)

func TestServicesAreGenerated(t *testing.T) {
	require.Equal(t, "librebots.hub.v1.GuildService", hubv1.GuildService_ServiceDesc.ServiceName)
	require.Len(t, hubv1.GuildService_ServiceDesc.Methods, 5)
	require.Len(t, hubv1.GuildService_ServiceDesc.Streams, 1)
	require.Len(t, hubv1.PrivacyService_ServiceDesc.Methods, 7)
	require.Len(t, hubv1.StatsService_ServiceDesc.Methods, 1)
	require.Len(t, hubv1.InfoService_ServiceDesc.Methods, 1)
	require.Equal(t, "REASON_GUILD_NOT_REGISTERED", hubv1.Reason_REASON_GUILD_NOT_REGISTERED.String())
}

func TestStarboardDescriptor(t *testing.T) {
	file := starboardv1.File_librebots_starboard_v1_starboard_proto
	require.Equal(t, "librebots.starboard.v1", string(file.Package()))
	require.Equal(t, 12, file.Services().ByName("StarboardService").Methods().Len())
	require.EqualValues(t, 5, starboardv1.Action_ACTION_MOVE)
}
