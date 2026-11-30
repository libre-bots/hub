package entries

import (
	"testing"

	"github.com/stretchr/testify/require"

	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

func TestEnumTablesCoverEveryValue(t *testing.T) {
	t.Run("EntryState", func(t *testing.T) {
		requireCovered(t, starboardv1.EntryState_name, entryStateToSQL, entryStateFromSQL, sqlc.AllStarboardEntryStateValues())
	})
}

func requireCovered[P ~int32, S comparable](t *testing.T, names map[int32]string, toSQL map[P]S, fromSQL map[S]P, all []S) {
	t.Helper()
	for number, name := range names {
		if number == 0 {
			continue
		}
		require.Contains(t, toSQL, P(number), name)
	}
	require.Len(t, toSQL, len(names)-1)
	require.Len(t, fromSQL, len(toSQL))
	require.Len(t, all, len(toSQL))
	for _, value := range all {
		proto, ok := fromSQL[value]
		require.True(t, ok, value)
		require.Equal(t, value, toSQL[proto])
	}
}
