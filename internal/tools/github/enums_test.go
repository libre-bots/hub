package github

import (
	"testing"

	"github.com/stretchr/testify/require"

	toolsv1 "github.com/libre-bots/hub/gen/librebots/tools/v1"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

func TestEnumTablesCoverEveryValue(t *testing.T) {
	t.Run("ConnectionStatus", func(t *testing.T) {
		requireCovered(t, toolsv1.ConnectionStatus_name, statusFromSQL, sqlc.AllToolsGithubStatusValues())
	})
	t.Run("TargetKind", func(t *testing.T) {
		requireCovered(t, toolsv1.TargetKind_name, targetKindFromSQL, sqlc.AllToolsGithubTargetKindValues())
	})
	t.Run("ProblemKind", func(t *testing.T) {
		requireCovered(t, toolsv1.ProblemKind_name, problemKindFromSQL, sqlc.AllToolsGithubProblemKindValues())
	})
}

func requireCovered[P ~int32, S comparable](t *testing.T, names map[int32]string, fromSQL map[S]P, all []S) {
	t.Helper()
	require.Len(t, fromSQL, len(names)-1)
	require.Len(t, all, len(fromSQL))
	seen := map[P]bool{}
	for _, value := range all {
		proto, ok := fromSQL[value]
		require.True(t, ok, value)
		require.NotZero(t, proto, value)
		require.False(t, seen[proto], value)
		seen[proto] = true
	}
}
