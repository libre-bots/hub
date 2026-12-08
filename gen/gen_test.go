package gen_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	toolsv1 "github.com/libre-bots/hub/gen/librebots/tools/v1"
)

func TestServicesAreGenerated(t *testing.T) {
	require.Equal(t, "librebots.hub.v1.GuildService", hubv1.GuildService_ServiceDesc.ServiceName)
	require.Len(t, hubv1.GuildService_ServiceDesc.Methods, 5)
	require.Len(t, hubv1.GuildService_ServiceDesc.Streams, 1)
	require.Len(t, hubv1.PrivacyService_ServiceDesc.Methods, 7)
	require.Len(t, hubv1.StatsService_ServiceDesc.Methods, 1)
	require.Len(t, hubv1.InfoService_ServiceDesc.Methods, 1)
	require.Equal(t, "REASON_GUILD_NOT_REGISTERED", hubv1.Reason_REASON_GUILD_NOT_REGISTERED.String())
	require.Equal(t, "librebots.tools.v1.GitHubService", toolsv1.GitHubService_ServiceDesc.ServiceName)
	require.Len(t, toolsv1.GitHubService_ServiceDesc.Methods, 6)
	require.Len(t, toolsv1.GitHubService_ServiceDesc.Streams, 1)
}
